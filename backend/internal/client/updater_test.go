package client

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"messenger-bb10/backend/internal/logbuf"
	"messenger-bb10/backend/internal/store"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		cur  string
		lat  string
		want int
	}{
		{"0.1.2.218", "v0.1.3", -1},
		{"0.1.2.218", "v0.1.2", 0},
		{"0.1.3", "v0.1.2", 1},
		{"0.1.10", "v0.1.2", 1},
		{"0.1.2", "v0.1.10", -1},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.cur, tc.lat); got != tc.want {
			t.Fatalf("CompareSemver(%q, %q) = %d, want %d", tc.cur, tc.lat, got, tc.want)
		}
	}
}

func TestCheckAndDownloadUpdate(t *testing.T) {
	mockBAR := []byte("MOCK-BB10-BAR-ARCHIVE-PAYLOAD-1234567890")
	const changelog = "### What's new\n\n- **Bug fixes** for `chat`\n- [Details](https://example.com/notes)\n\n" +
		"![Screenshot](https://example.com/screenshot.png) and <b>literal input</b>."
	var apiHits int
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			apiHits++
			if r.Header.Get("If-None-Match") == `"rel-etag-1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"rel-etag-1"`)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(githubReleaseResp{
				TagName: "v0.1.3",
				Body:    changelog,
				HTMLURL: srv.URL + "/releases/tag/v0.1.3",
				Assets: []githubReleaseAsset{
					{
						Name:               "MessengerX-dev.bar",
						Size:               99,
						BrowserDownloadURL: srv.URL + "/assets/dev.bar",
					},
					{
						Name:               "MessengerX-release.bar",
						Size:               int64(len(mockBAR)),
						BrowserDownloadURL: srv.URL + "/assets/release.bar",
					},
				},
			})
		case "/assets/release.bar":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(mockBAR)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	tmpDir := t.TempDir()
	st := store.New(filepath.Join(tmpDir, "state"))
	dlDir := filepath.Join(tmpDir, "downloads")
	m := NewManager(st, zerolog.Nop(), logbuf.New(64))
	m.updateBaseURL = srv.URL + "/releases/latest"
	m.updateDownloadDir = dlDir

	ctx := context.Background()
	info, err := m.CheckUpdate(ctx, "0.1.2.218", false)
	if err != nil {
		t.Fatalf("CheckUpdate: %v", err)
	}
	if !info.HasUpdate || info.LatestVersion != "0.1.3" || info.AssetName != "MessengerX-release.bar" {
		t.Fatalf("unexpected UpdateInfo: %+v", info)
	}
	if info.Changelog != changelog {
		t.Fatalf("raw changelog changed: %q", info.Changelog)
	}
	for _, expected := range []string{
		"<h3>What's new</h3>", "<ul>", "<li><strong>Bug fixes</strong> for <code>chat</code></li>",
		`<a href="https://example.com/notes">Details</a>`, "Screenshot and",
	} {
		if !strings.Contains(info.ChangelogHTML, expected) {
			t.Errorf("changelog HTML missing %q: %q", expected, info.ChangelogHTML)
		}
	}
	if strings.Contains(info.ChangelogHTML, "<img") || strings.Contains(info.ChangelogHTML, "<b>") {
		t.Errorf("changelog HTML contains inline images or raw markup: %q", info.ChangelogHTML)
	}

	// Second non-forced check should hit 304 Not Modified and reuse cache.
	info304, err := m.CheckUpdate(ctx, "0.1.2.218", false)
	if err != nil {
		t.Fatalf("CheckUpdate 304: %v", err)
	}
	if apiHits != 2 || !info304.HasUpdate || info304.LatestVersion != "0.1.3" ||
		info304.ChangelogHTML != info.ChangelogHTML {
		t.Fatalf("unexpected 304 result (hits=%d): %+v", apiHits, info304)
	}

	_, err = m.DownloadUpdate(ctx, "0.1.2.218")
	if err != nil {
		t.Fatalf("DownloadUpdate: %v", err)
	}

	var doneEv *UpdateProgressEvent
	deadline := time.Now().Add(3 * time.Second)
	var since uint64
	for time.Now().Before(deadline) && doneEv == nil {
		nextSeq, evts := m.WaitEvents(ctx, since, 200*time.Millisecond)
		since = nextSeq
		for _, ev := range evts {
			if ev.Type == "update" && ev.Update != nil && ev.Update.State == "done" {
				doneEv = ev.Update
				break
			}
		}
	}
	if doneEv == nil {
		t.Fatalf("did not receive update done event")
	}

	gotBytes, err := os.ReadFile(doneEv.DownloadedPath)
	if err != nil {
		t.Fatalf("read downloaded BAR: %v", err)
	}
	if !bytes.Equal(gotBytes, mockBAR) {
		t.Fatalf("downloaded bytes mismatch: got %q, want %q", gotBytes, mockBAR)
	}
}
