package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

const (
	defaultGitHubReleasesLatestURL = "https://api.github.com/repos/MN1356/MessengerX/releases/latest"
	bb10SharedDownloadsDir         = "/accounts/1000/shared/downloads"
)

// UpdateInfo describes the latest GitHub release and local download status.
type UpdateInfo struct {
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version"`
	TagName        string `json:"tag_name"`
	HasUpdate      bool   `json:"has_update"`
	Changelog      string `json:"changelog,omitempty"`
	ChangelogHTML  string `json:"changelog_html,omitempty"`
	AssetName      string `json:"asset_name,omitempty"`
	AssetSize      int64  `json:"asset_size,omitempty"`
	DownloadURL    string `json:"download_url,omitempty"`
	ReleaseURL     string `json:"release_url,omitempty"`
	DownloadedPath string `json:"downloaded_path,omitempty"`
	CheckedAt      int64  `json:"checked_at"`
}

// UpdateProgressEvent carries live .bar download status over /events.
type UpdateProgressEvent struct {
	State          string `json:"state"`
	Version        string `json:"version,omitempty"`
	Percent        int    `json:"percent"`
	BytesDone      int64  `json:"bytes_done"`
	BytesTotal     int64  `json:"bytes_total"`
	DownloadedPath string `json:"downloaded_path,omitempty"`
	Error          string `json:"error,omitempty"`
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type githubReleaseResp struct {
	TagName string               `json:"tag_name"`
	Name    string               `json:"name"`
	Body    string               `json:"body"`
	HTMLURL string               `json:"html_url"`
	Assets  []githubReleaseAsset `json:"assets"`
}

var changelogMarkdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(
		html.WithXHTML(),
		renderer.WithNodeRenderers(util.Prioritized(changelogImageRenderer{}, 100)),
	),
)

type changelogImageRenderer struct{}

func (changelogImageRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	// Show alt text in the settings label without loading inline images.
	reg.Register(ast.KindImage, func(util.BufWriter, []byte, ast.Node, bool) (ast.WalkStatus, error) {
		return ast.WalkContinue, nil
	})
}

func renderChangelog(markdown string) string {
	var rendered strings.Builder
	if err := changelogMarkdown.Convert([]byte(markdown), &rendered); err != nil {
		return ""
	}
	return strings.TrimSpace(rendered.String())
}

// CompareSemver compares major.minor.patch of current vs latest.
// Returns -1 when current < latest, 0 when equal, 1 when current > latest.
func CompareSemver(current, latest string) int {
	a := parseSemver3(current)
	b := parseSemver3(latest)
	for i := 0; i < 3; i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}

func parseSemver3(raw string) [3]int {
	var out [3]int
	s := strings.TrimSpace(raw)
	s = strings.TrimLeft(s, "vV")
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		n, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err == nil && n >= 0 {
			out[i] = n
		}
	}
	return out
}

func sanitizeTagForFilename(tag string) string {
	s := strings.TrimSpace(tag)
	if s == "" {
		return "latest"
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	res := b.String()
	if res == "" {
		return "latest"
	}
	return res
}

func pickReleaseBARAsset(assets []githubReleaseAsset) (githubReleaseAsset, bool) {
	for _, a := range assets {
		if strings.EqualFold(a.Name, "MessengerX-release.bar") && a.BrowserDownloadURL != "" {
			return a, true
		}
	}
	for _, a := range assets {
		lower := strings.ToLower(a.Name)
		if strings.HasSuffix(lower, ".bar") && !strings.Contains(lower, "dev") && !strings.Contains(lower, "legacy") && a.BrowserDownloadURL != "" {
			return a, true
		}
	}
	return githubReleaseAsset{}, false
}

func (m *Manager) resolveUpdateDownloadDir() string {
	if m.updateDownloadDir != "" {
		return m.updateDownloadDir
	}
	if st, err := os.Stat("/accounts/1000/shared"); err == nil && st.IsDir() {
		return bb10SharedDownloadsDir
	}
	if m.store != nil {
		return filepath.Join(m.store.Dir(), "downloads")
	}
	return os.TempDir()
}

func (m *Manager) targetBARPath(tagName string) string {
	name := fmt.Sprintf("MessengerX-%s.bar", sanitizeTagForFilename(tagName))
	return filepath.Join(m.resolveUpdateDownloadDir(), name)
}

func existingBARPath(path string, expectedSize int64) string {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() <= 0 {
		return ""
	}
	if expectedSize > 0 && st.Size() != expectedSize {
		return ""
	}
	return path
}

// CheckUpdate queries GitHub Releases latest and compares against currentVersion.
func (m *Manager) CheckUpdate(ctx context.Context, currentVersion string, force bool) (*UpdateInfo, error) {
	cur := strings.TrimSpace(currentVersion)

	m.updateMu.Lock()
	etag := m.updateETag
	baseURL := m.updateBaseURL
	cached := m.updateCache
	m.updateMu.Unlock()

	if baseURL == "" {
		baseURL = defaultGitHubReleasesLatestURL
	}

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, baseURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MessengerX-BB10")
	req.Header.Set("Accept", "application/vnd.github+json")
	if !force && etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	httpClient := &http.Client{Timeout: 15 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("check update: %w", err)
	}
	defer resp.Body.Close()

	nowUnix := time.Now().Unix()
	if resp.StatusCode == http.StatusNotModified && cached != nil {
		cp := *cached
		cp.CurrentVersion = cur
		cp.HasUpdate = CompareSemver(cur, cp.LatestVersion) < 0
		cp.CheckedAt = nowUnix
		cp.DownloadedPath = existingBARPath(m.targetBARPath(cp.TagName), cp.AssetSize)
		m.updateMu.Lock()
		m.updateCache = &cp
		m.updateMu.Unlock()
		res := cp
		return &res, nil
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil, fmt.Errorf("read release info: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github api HTTP %d", resp.StatusCode)
	}

	var rel githubReleaseResp
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, fmt.Errorf("decode release json: %w", err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return nil, errors.New("github release missing tag_name")
	}

	latestVer := strings.TrimLeft(strings.TrimSpace(rel.TagName), "vV")
	asset, _ := pickReleaseBARAsset(rel.Assets)
	destPath := m.targetBARPath(rel.TagName)
	changelog := strings.TrimSpace(rel.Body)

	info := &UpdateInfo{
		CurrentVersion: cur,
		LatestVersion:  latestVer,
		TagName:        strings.TrimSpace(rel.TagName),
		HasUpdate:      CompareSemver(cur, latestVer) < 0,
		Changelog:      changelog,
		ChangelogHTML:  renderChangelog(changelog),
		AssetName:      asset.Name,
		AssetSize:      asset.Size,
		DownloadURL:    asset.BrowserDownloadURL,
		ReleaseURL:     rel.HTMLURL,
		DownloadedPath: existingBARPath(destPath, asset.Size),
		CheckedAt:      nowUnix,
	}

	newETag := strings.TrimSpace(resp.Header.Get("ETag"))
	m.updateMu.Lock()
	if newETag != "" {
		m.updateETag = newETag
	}
	cp := *info
	m.updateCache = &cp
	m.updateMu.Unlock()

	return info, nil
}

func (m *Manager) isAllowedDownloadURL(rawURL string) bool {
	if strings.HasPrefix(rawURL, "https://") {
		return true
	}
	if m.updateBaseURL != "" && (strings.HasPrefix(rawURL, "http://127.0.0.1") || strings.HasPrefix(rawURL, "http://localhost")) {
		return true
	}
	return false
}

func (m *Manager) emitUpdateEvent(ev UpdateProgressEvent) {
	cp := ev
	m.mu.Lock()
	m.pushEventLocked(Event{Type: "update", Update: &cp})
	m.mu.Unlock()
}

// DownloadUpdate downloads the latest release .bar file asynchronously and emits "update" progress events.
func (m *Manager) DownloadUpdate(ctx context.Context, currentVersion string) (*UpdateInfo, error) {
	m.updateMu.Lock()
	cached := m.updateCache
	alreadyDownloading := m.updateDownloading
	m.updateMu.Unlock()

	if cached == nil || cached.DownloadURL == "" {
		var err error
		cached, err = m.CheckUpdate(ctx, currentVersion, false)
		if err != nil {
			return nil, err
		}
	}
	if cached.DownloadURL == "" {
		return nil, fmt.Errorf("%w: no release .bar asset found", ErrBadInput)
	}
	if !m.isAllowedDownloadURL(cached.DownloadURL) {
		return nil, fmt.Errorf("%w: invalid download URL", ErrBadInput)
	}
	if alreadyDownloading {
		cp := *cached
		return &cp, nil
	}

	destPath := m.targetBARPath(cached.TagName)
	if existing := existingBARPath(destPath, cached.AssetSize); existing != "" {
		cp := *cached
		cp.DownloadedPath = existing
		m.emitUpdateEvent(UpdateProgressEvent{
			State:          "done",
			Version:        cp.LatestVersion,
			Percent:        100,
			BytesDone:      cp.AssetSize,
			BytesTotal:     cp.AssetSize,
			DownloadedPath: existing,
		})
		return &cp, nil
	}

	m.updateMu.Lock()
	if m.updateDownloading {
		cp := *m.updateCache
		m.updateMu.Unlock()
		return &cp, nil
	}
	m.updateDownloading = true
	infoCopy := *cached
	m.updateMu.Unlock()

	go m.runUpdateDownload(infoCopy, destPath)
	return &infoCopy, nil
}

func (m *Manager) runUpdateDownload(info UpdateInfo, destPath string) {
	defer func() {
		m.updateMu.Lock()
		m.updateDownloading = false
		m.updateMu.Unlock()
	}()

	emitErr := func(msg string) {
		m.logger.Warn().Str("error", msg).Str("version", info.LatestVersion).Msg("Update download failed")
		m.emitUpdateEvent(UpdateProgressEvent{
			State:      "error",
			Version:    info.LatestVersion,
			BytesTotal: info.AssetSize,
			Error:      msg,
		})
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		emitErr(fmt.Sprintf("mkdir downloads: %v", err))
		return
	}

	m.emitUpdateEvent(UpdateProgressEvent{
		State:      "downloading",
		Version:    info.LatestVersion,
		Percent:    0,
		BytesTotal: info.AssetSize,
	})

	dlCtx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, info.DownloadURL, nil)
	if err != nil {
		emitErr(err.Error())
		return
	}
	req.Header.Set("User-Agent", "MessengerX-BB10")

	httpClient := &http.Client{Timeout: 10 * time.Minute}
	resp, err := httpClient.Do(req)
	if err != nil {
		emitErr(err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		emitErr(fmt.Sprintf("download HTTP %d", resp.StatusCode))
		return
	}

	total := info.AssetSize
	if total <= 0 && resp.ContentLength > 0 {
		total = resp.ContentLength
	}

	tmpPath := destPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		emitErr(err.Error())
		return
	}

	buf := make([]byte, 32*1024)
	var written int64
	lastPct := 0
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				_ = f.Close()
				_ = os.Remove(tmpPath)
				emitErr(wErr.Error())
				return
			}
			written += int64(n)
			if total > 0 {
				pct := int((written * 100) / total)
				if pct > 99 {
					pct = 99
				}
				if pct >= lastPct+5 {
					lastPct = pct
					m.emitUpdateEvent(UpdateProgressEvent{
						State:      "downloading",
						Version:    info.LatestVersion,
						Percent:    pct,
						BytesDone:  written,
						BytesTotal: total,
					})
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			_ = os.Remove(tmpPath)
			emitErr(readErr.Error())
			return
		}
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		emitErr(err.Error())
		return
	}

	if written == 0 || (info.AssetSize > 0 && written != info.AssetSize) {
		_ = os.Remove(tmpPath)
		emitErr(fmt.Sprintf("incomplete file: got %d bytes, expected %d", written, info.AssetSize))
		return
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		emitErr(err.Error())
		return
	}

	m.updateMu.Lock()
	if m.updateCache != nil && m.updateCache.TagName == info.TagName {
		m.updateCache.DownloadedPath = destPath
	}
	m.updateMu.Unlock()

	m.logger.Info().Str("path", destPath).Int64("bytes", written).Msg("Update BAR downloaded")
	m.emitUpdateEvent(UpdateProgressEvent{
		State:          "done",
		Version:        info.LatestVersion,
		Percent:        100,
		BytesDone:      written,
		BytesTotal:     written,
		DownloadedPath: destPath,
	})
}
