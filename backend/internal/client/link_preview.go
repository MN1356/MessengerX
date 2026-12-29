package client

import (
	"context"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	linkPreviewTimeout      = 6 * time.Second
	linkPreviewMaxHTMLBytes = 128 << 10 // 128 KiB
	linkPreviewMaxImgBytes  = 1536 << 10 // 1.5 MiB
	linkPreviewMaxRedirects = 5
	linkPreviewConcurrency  = 3
	linkPreviewBatchLimit   = 20
	linkPreviewMaxCache     = 256
)

type linkPreviewData struct {
	Title     string
	Desc      string
	ImagePath string
	Failed    bool
}

type linkPreviewTarget struct {
	threadID   int64
	msgID      string
	rawURL     string
	sessionGen uint64
}

var (
	metaTagRe       = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	metaAttrRe      = regexp.MustCompile("(?is)([a-zA-Z0-9:_-]+)\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)'|([^\\s\"'=<>`]+))")
	htmlTitleRe     = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	_, cgnatNet, _  = net.ParseCIDR("100.64.0.0/10")
)

func isBlockedPreviewIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if cgnatNet != nil && cgnatNet.Contains(ip) {
		return true
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

var linkPreviewHTTPClient = &http.Client{
	Timeout: linkPreviewTimeout,
	Transport: &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			var safeIP net.IP
			for _, ipAddr := range ips {
				if ip4 := ipAddr.IP.To4(); ip4 != nil && !isBlockedPreviewIP(ip4) {
					safeIP = ip4
					break
				}
			}
			if safeIP == nil {
				for _, ipAddr := range ips {
					if !isBlockedPreviewIP(ipAddr.IP) {
						safeIP = ipAddr.IP
						break
					}
				}
			}
			if safeIP == nil {
				return nil, net.InvalidAddrError("blocked IP address")
			}
			dialer := &net.Dialer{Timeout: 5 * time.Second}
			if safeIP.To4() != nil {
				return dialer.DialContext(ctx, "tcp4", net.JoinHostPort(safeIP.String(), port))
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
		},
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= linkPreviewMaxRedirects {
			return http.ErrUseLastResponse
		}
		scheme := strings.ToLower(req.URL.Scheme)
		if scheme != "http" && scheme != "https" {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

func cleanMetaText(s string, maxRunes int) string {
	s = strings.TrimSpace(html.UnescapeString(s))
	if s == "" {
		return ""
	}
	fields := strings.Fields(s)
	joined := strings.Join(fields, " ")
	runes := []rune(joined)
	if len(runes) > maxRunes {
		return strings.TrimSpace(string(runes[:maxRunes])) + "..."
	}
	return joined
}

func parseHTMLMeta(htmlBody []byte, baseURL *url.URL) (title, desc, imageURL string) {
	if len(htmlBody) == 0 {
		return "", "", ""
	}
	bodyStr := string(htmlBody)
	var ogTitle, twTitle, htmlTitle string
	var ogDesc, twDesc, metaDesc string
	var ogImage, ogImageSecure, twImage string

	for _, tag := range metaTagRe.FindAllString(bodyStr, -1) {
		var key, content string
		for _, m := range metaAttrRe.FindAllStringSubmatch(tag, -1) {
			attrName := strings.ToLower(strings.TrimSpace(m[1]))
			val := m[2]
			if val == "" {
				val = m[3]
			}
			if val == "" {
				val = m[4]
			}
			switch attrName {
			case "property", "name":
				if key == "" {
					key = strings.ToLower(strings.TrimSpace(val))
				}
			case "content":
				if content == "" {
					content = val
				}
			}
		}
		if key == "" || strings.TrimSpace(content) == "" {
			continue
		}
		switch key {
		case "og:title":
			if ogTitle == "" {
				ogTitle = cleanMetaText(content, 160)
			}
		case "twitter:title":
			if twTitle == "" {
				twTitle = cleanMetaText(content, 160)
			}
		case "og:description":
			if ogDesc == "" {
				ogDesc = cleanMetaText(content, 240)
			}
		case "twitter:description":
			if twDesc == "" {
				twDesc = cleanMetaText(content, 240)
			}
		case "description":
			if metaDesc == "" {
				metaDesc = cleanMetaText(content, 240)
			}
		case "og:image":
			if ogImage == "" {
				ogImage = strings.TrimSpace(html.UnescapeString(content))
			}
		case "og:image:secure_url":
			if ogImageSecure == "" {
				ogImageSecure = strings.TrimSpace(html.UnescapeString(content))
			}
		case "twitter:image", "twitter:image:src":
			if twImage == "" {
				twImage = strings.TrimSpace(html.UnescapeString(content))
			}
		}
	}

	if m := htmlTitleRe.FindStringSubmatch(bodyStr); len(m) > 1 {
		htmlTitle = cleanMetaText(m[1], 160)
	}

	title = ogTitle
	if title == "" {
		title = twTitle
	}
	if title == "" {
		title = htmlTitle
	}

	desc = ogDesc
	if desc == "" {
		desc = twDesc
	}
	if desc == "" {
		desc = metaDesc
	}

	rawImg := ogImage
	if rawImg == "" {
		rawImg = ogImageSecure
	}
	if rawImg == "" {
		rawImg = twImage
	}
	if rawImg != "" {
		if parsedImg, err := url.Parse(rawImg); err == nil {
			if baseURL != nil {
				parsedImg = baseURL.ResolveReference(parsedImg)
			}
			scheme := strings.ToLower(parsedImg.Scheme)
			if scheme == "http" || scheme == "https" {
				imageURL = parsedImg.String()
			}
		}
	}
	return title, desc, imageURL
}

func (m *Manager) initLinkPreviewLocked() {
	if m.linkPreviewCache == nil {
		m.linkPreviewCache = make(map[string]*linkPreviewData)
	}
	if m.linkPreviewInFlight == nil {
		m.linkPreviewInFlight = make(map[string]bool)
	}
	if m.linkPreviewWaiters == nil {
		m.linkPreviewWaiters = make(map[string][]linkPreviewTarget)
	}
	if m.linkPreviewSem == nil {
		m.linkPreviewSem = make(chan struct{}, linkPreviewConcurrency)
	}
}

func (m *Manager) resetLinkPreviews() {
	m.linkPreviewMu.Lock()
	m.linkPreviewCache = make(map[string]*linkPreviewData)
	m.linkPreviewInFlight = make(map[string]bool)
	m.linkPreviewWaiters = make(map[string][]linkPreviewTarget)
	m.linkPreviewMu.Unlock()
}

func (m *Manager) applyLinkPreview(targets []linkPreviewTarget, data *linkPreviewData) {
	if data == nil || data.Failed || len(targets) == 0 {
		return
	}
	if data.Title == "" && data.Desc == "" && data.ImagePath == "" {
		return
	}
	anyChanged := false
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return
	}
	curGen := m.sessionGen
	for _, t := range targets {
		if t.sessionGen != 0 && t.sessionGen != curGen {
			continue
		}
		for _, existing := range m.messages[t.threadID] {
			if existing.ID != t.msgID {
				continue
			}
			if existing.Kind == "unsent" {
				break
			}
			changed := false
			if existing.LinkTitle == "" && data.Title != "" {
				existing.LinkTitle = data.Title
				changed = true
			}
			if existing.LinkDesc == "" && data.Desc != "" {
				existing.LinkDesc = data.Desc
				changed = true
			}
			if existing.LinkImagePath == "" && data.ImagePath != "" {
				existing.LinkImagePath = data.ImagePath
				changed = true
			}
			if changed {
				anyChanged = true
				m.refreshThreadSnippetFromMsgLocked(existing, true)
				cp := cloneMessage(existing)
				m.pushEventLocked(Event{Type: "message", ThreadID: t.threadID, Message: &cp})
			}
			break
		}
	}
	m.mu.Unlock()
	if anyChanged {
		m.schedulePersistCacheSnapshot()
	}
}

func linkPreviewUserAgent(rawURL string) string {
	const defaultUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36"
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return defaultUA
	}
	host := strings.ToLower(parsed.Hostname())
	for _, domain := range []string{"facebook.com", "fb.watch", "fb.com", "instagram.com", "threads.net"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return "facebookexternalhit/1.1"
		}
	}
	return defaultUA
}

func (m *Manager) fetchAndCacheLinkPreview(rawURL string) *linkPreviewData {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return &linkPreviewData{Failed: true}
	}
	req.Header.Set("User-Agent", linkPreviewUserAgent(rawURL))
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "vi,en;q=0.9")

	resp, err := linkPreviewHTTPClient.Do(req)
	if err != nil {
		return &linkPreviewData{Failed: true}
	}
	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, linkPreviewMaxHTMLBytes))
	finalURL := resp.Request.URL
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || readErr != nil {
		return &linkPreviewData{Failed: true}
	}
	if ct != "" && !strings.Contains(ct, "text/html") && !strings.Contains(ct, "application/xhtml") {
		return &linkPreviewData{Failed: true}
	}

	title, desc, imgURL := parseHTMLMeta(bodyBytes, finalURL)
	var imgPath string
	if imgURL != "" {
		dir := m.mediaDir()
		cacheKey := "linkprev-" + rawURL
		imgPath = findCachedMedia(dir, cacheKey)
		if imgPath == "" && dir != "" {
			imgReq, imgReqErr := http.NewRequestWithContext(ctx, http.MethodGet, imgURL, nil)
			if imgReqErr == nil {
				imgReq.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
				imgReq.Header.Set("Accept", "image/*,*/*;q=0.8")
				if imgResp, imgErr := linkPreviewHTTPClient.Do(imgReq); imgErr == nil {
					imgCT := strings.ToLower(imgResp.Header.Get("Content-Type"))
					imgData, imgReadErr := io.ReadAll(io.LimitReader(imgResp.Body, linkPreviewMaxImgBytes+1))
					_ = imgResp.Body.Close()
					if imgResp.StatusCode == http.StatusOK && imgReadErr == nil && len(imgData) > 0 && len(imgData) <= linkPreviewMaxImgBytes {
						if imgCT == "" || strings.HasPrefix(imgCT, "image/") {
							if saved, saveErr := saveMediaBytes(dir, cacheKey, imgCT, imgData); saveErr == nil {
								imgPath = saved
							}
						}
					}
				}
			}
		}
	}

	failed := title == "" && desc == "" && imgPath == ""
	return &linkPreviewData{
		Title:     title,
		Desc:      desc,
		ImagePath: imgPath,
		Failed:    failed,
	}
}

func (m *Manager) scheduleLinkPreview(threadID int64, msgID, rawURL string) {
	rawURL = strings.TrimSpace(rawURL)
	if threadID <= 0 || msgID == "" || rawURL == "" {
		return
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return
	}
	scheme := strings.ToLower(parsed.Scheme)
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return
	}
	cacheURL := parsed.String()
	m.mu.RLock()
	loggedIn := m.loggedIn
	gen := m.sessionGen
	m.mu.RUnlock()
	if !loggedIn {
		return
	}
	target := linkPreviewTarget{threadID: threadID, msgID: msgID, rawURL: rawURL, sessionGen: gen}

	m.linkPreviewMu.Lock()
	m.initLinkPreviewLocked()
	if cached, ok := m.linkPreviewCache[cacheURL]; ok {
		m.linkPreviewMu.Unlock()
		if !cached.Failed {
			m.applyLinkPreview([]linkPreviewTarget{target}, cached)
		}
		return
	}
	m.linkPreviewWaiters[cacheURL] = append(m.linkPreviewWaiters[cacheURL], target)
	if m.linkPreviewInFlight[cacheURL] {
		m.linkPreviewMu.Unlock()
		return
	}
	m.linkPreviewInFlight[cacheURL] = true
	sem := m.linkPreviewSem
	m.linkPreviewMu.Unlock()

	go func() {
		sem <- struct{}{}
		data := m.fetchAndCacheLinkPreview(cacheURL)
		<-sem

		m.mu.RLock()
		stillSameSession := m.loggedIn && m.sessionGen == gen
		m.mu.RUnlock()

		m.linkPreviewMu.Lock()
		if stillSameSession {
			if len(m.linkPreviewCache) >= linkPreviewMaxCache {
				m.linkPreviewCache = make(map[string]*linkPreviewData)
			}
			m.linkPreviewCache[cacheURL] = data
		}
		delete(m.linkPreviewInFlight, cacheURL)
		waiters := m.linkPreviewWaiters[cacheURL]
		delete(m.linkPreviewWaiters, cacheURL)
		m.linkPreviewMu.Unlock()

		if stillSameSession {
			m.applyLinkPreview(waiters, data)
		}
	}()
}

func (m *Manager) enrichThreadLinkPreviews(threadID int64) {
	var pending []linkPreviewTarget
	m.mu.RLock()
	list := m.messages[threadID]
	for i := len(list) - 1; i >= 0 && len(pending) < linkPreviewBatchLimit; i-- {
		msg := list[i]
		if msg == nil || msg.Kind == "unsent" || msg.LinkURL == "" {
			continue
		}
		if msg.LinkTitle == "" || msg.LinkDesc == "" || msg.LinkImagePath == "" {
			pending = append(pending, linkPreviewTarget{
				threadID: threadID,
				msgID:    msg.ID,
				rawURL:   msg.LinkURL,
			})
		}
	}
	m.mu.RUnlock()

	for _, t := range pending {
		m.scheduleLinkPreview(t.threadID, t.msgID, t.rawURL)
	}
}
