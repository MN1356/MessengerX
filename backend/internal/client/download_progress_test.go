package client

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/whatsmeow"
)

func TestMediaProgressSnapshot(t *testing.T) {
	m := newTestManager(t)
	ctx := m.downloadContext(context.Background(), m.sessionGen, 1234, "file")
	for _, size := range []int64{100, -1} {
		resp := &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(make([]byte, 100))), ContentLength: size}
		trackDownload(ctx, resp)
		b := resp.Body.(*progressBody)
		if _, err := io.ReadFull(b, make([]byte, 42)); err != nil {
			t.Fatal(err)
		}
		want := 42
		if size < 0 {
			want = -1
		}
		if got := m.MediaDownloads()["1234"]["file"]; got != want {
			t.Fatalf("got %d, want %d", got, want)
		}
		if _, err := io.ReadAll(b); err != nil {
			t.Fatal(err)
		}
		if size > 0 && m.MediaDownloads()["1234"]["file"] != 99 {
			t.Fatal("must not claim completion before closing")
		}
		b.Close()
		if len(m.MediaDownloads()) != 0 {
			t.Fatal("stale progress after close")
		}
	}
}

func TestParallelDownloadWakeAndSessionReset(t *testing.T) {
	m := newTestManager(t)
	start := func(id string) *progressBody {
		resp := &http.Response{Body: io.NopCloser(bytes.NewReader(make([]byte, 100))), StatusCode: 200, ContentLength: 100}
		trackDownload(m.downloadContext(context.Background(), m.sessionGen, 1234, id), resp)
		return resp.Body.(*progressBody)
	}
	a := start("a")
	defer a.Close()
	seq, _ := m.WaitEvents(context.Background(), 0, time.Second)
	b := start("b")
	defer b.Close()
	if _, err := io.ReadFull(b, make([]byte, 45)); err != nil {
		t.Fatal(err)
	}
	a.Close()
	_, evts := m.WaitEvents(context.Background(), seq, 2*time.Second)
	if len(evts) == 0 || evts[0].Type != "media_progress" {
		t.Fatal("no trailing wake")
	}
	got := m.MediaDownloads()["1234"]
	if len(got) != 1 || got["b"] != 45 {
		t.Fatalf("wrong snapshot %v", got)
	}
	gen := m.sessionGen
	m.disconnectCurrent()
	if _, err := io.ReadAll(b); err != nil {
		t.Fatal(err)
	}
	if len(m.MediaDownloads()) != 0 {
		t.Fatal("old download entered new session")
	}
	if _, err := m.waitForE2EE(context.Background(), gen, time.Second); err != ErrNotLoggedIn {
		t.Fatalf("stale retry: %v", err)
	}
	m.reconnectE2EEForSession(gen)
	if m.e2eeStatus == "reconnecting" {
		t.Fatal("stale reconnect")
	}
}

func TestDownloadInterruptedHTTP(t *testing.T) {
	for _, wrapped := range []bool{false, true} {
		name := "plain"
		if wrapped {
			name = "e2ee-media-transport"
		}
		t.Run(name, func(t *testing.T) {
			m := newTestManager(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", "100")
				w.Write(make([]byte, 37))
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(m.downloadContext(context.Background(), m.sessionGen, 42, "f"), 4*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				if !wrapped {
					_, _, err := m.fetchHTTPBytes(ctx, srv.URL, "*/*", 200)
					done <- err
					return
				}
				req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
				resp, err := progressHTTPClient().Do(req)
				if err == nil {
					_, err = io.ReadAll(resp.Body)
					resp.Body.Close()
				}
				done <- err
			}()
			deadline := time.Now().Add(2 * time.Second)
			for m.MediaDownloads()["42"]["f"] != 37 {
				if time.Now().After(deadline) {
					t.Fatal("did not observe 37 percent")
				}
				time.Sleep(5 * time.Millisecond)
			}
			cancel()
			if err := <-done; err == nil {
				t.Fatal("truncated response accepted")
			}
			if len(m.MediaDownloads()) != 0 {
				t.Fatal("cancelled download still visible")
			}
		})
	}
}

func TestLightspeedFileDownloadProgress(t *testing.T) {
	const tid = 42
	const mid = "ls-document"
	const firstChunk = 37
	content := append([]byte("%PDF-1.4\n"), bytes.Repeat([]byte(" "), 91)...)
	for _, tc := range []struct {
		name     string
		header   bool
		metadata int64
		want     int
	}{
		{name: "HTTP length takes precedence", header: true, metadata: 200, want: 37},
		{name: "chunked response uses Lightspeed size", metadata: 100, want: 37},
		{name: "unknown size is indeterminate", want: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestManager(t)
			release := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/pdf")
				if tc.header {
					w.Header().Set("Content-Length", "100")
				}
				_, _ = w.Write(content[:firstChunk])
				w.(http.Flusher).Flush()
				select {
				case <-release:
					_, _ = w.Write(content[firstChunk:])
				case <-r.Context().Done():
				}
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			released := false
			defer func() {
				if !released {
					close(release)
				}
			}()

			m.mu.Lock()
			m.ingestWrappedMessageLocked(&table.WrappedMessage{
				LSInsertMessage: &table.LSInsertMessage{ThreadKey: tid, MessageId: mid, SenderId: 11, TimestampMs: 1000},
				BlobAttachments: []*table.LSInsertBlobAttachment{{
					Filename: "document.pdf", Filesize: tc.metadata,
					PlayableUrl: srv.URL, PlayableUrlMimeType: "application/pdf",
					AttachmentType: table.AttachmentTypeFile,
				}},
			}, true)
			m.mu.Unlock()

			var seq uint64
			for {
				if got, ok := m.MediaDownloads()["42"][mid]; ok && got == tc.want {
					break
				}
				if ctx.Err() != nil {
					t.Fatalf("did not observe progress %d: %v", tc.want, m.MediaDownloads())
				}
				seq, _ = m.WaitEvents(ctx, seq, time.Second)
			}

			close(release)
			released = true
			for {
				rows := m.copyMessages(tid)
				if len(rows) == 1 && rows[0].FilePath != "" {
					if got, err := os.ReadFile(rows[0].FilePath); err != nil || !bytes.Equal(got, content) {
						t.Fatalf("incorrect file on disk: %v", err)
					}
					if len(m.MediaDownloads()) != 0 {
						t.Fatal("progress remained after file was saved")
					}
					break
				}
				if ctx.Err() != nil {
					t.Fatal("download did not update the message")
				}
				seq, _ = m.WaitEvents(ctx, seq, time.Second)
			}
		})
	}
}

func TestLightspeedFileStreamsBeforeCompletion(t *testing.T) {
	m := newTestManager(t)
	const key = "ls-large"
	const total = 9 << 20
	const halfway = 2 << 20
	chunk := bytes.Repeat([]byte{'x'}, 32<<10)
	complete := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		write := func(total int) bool {
			for i := 0; i < total; i += len(chunk) {
				if _, err := w.Write(chunk); err != nil {
					return false
				}
			}
			return true
		}
		if !write(halfway) {
			return
		}
		w.(http.Flusher).Flush()
		select {
		case <-complete:
			write(total - halfway)
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan string, 1)
	go func() {
		done <- m.downloadHTTPFile(ctx, srv.URL, "large.bin", "", key)
	}()
	for {
		paths, err := filepath.Glob(filepath.Join(m.mediaDir(), "*.tmp"))
		if err != nil {
			t.Fatal(err)
		}
		if len(paths) == 1 {
			if info, err := os.Stat(paths[0]); err == nil && info.Size() >= halfway {
				break
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("file was not streamed to disk while the response remained open")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if path := findCachedFile(m.mediaDir(), key); path != "" {
		t.Fatal("partial file became visible in the attachment cache")
	}
	close(complete)
	path := <-done
	if info, err := os.Stat(path); err != nil || info.Size() != total {
		t.Fatalf("streamed attachment was not committed correctly: %v", err)
	}
}

func TestTruncatedLightspeedFileDoesNotLeavePartialCacheEntry(t *testing.T) {
	m := newTestManager(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "4096")
		_, _ = w.Write(bytes.Repeat([]byte{'x'}, 1024))
	}))
	defer srv.Close()
	if got := m.downloadHTTPFile(t.Context(), srv.URL, "truncated.bin", "", "partial"); got != "" {
		t.Fatal("accepted an incomplete attachment")
	}
	entries, err := os.ReadDir(m.mediaDir())
	if err != nil || len(entries) != 0 {
		t.Fatalf("truncated response left a cache entry or temporary file: %v %v", entries, err)
	}
}

func TestE2EEFilePublishesOnlyAfterDownloadVerification(t *testing.T) {
	const key = "encrypted-document"
	const chunkSize = 32 << 10
	const fileSize = 9 << 20
	chunk := bytes.Repeat([]byte{'x'}, chunkSize)
	for _, verifyErr := range []error{nil, whatsmeow.ErrInvalidMediaHMAC} {
		name := "verified"
		if verifyErr != nil {
			name = "rejected"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path, err := saveE2EEFileToDisk(dir, key, "document.bin", "", func(file *os.File) error {
				for i := 0; i < fileSize; i += chunkSize {
					if _, err := file.Write(chunk); err != nil {
						return err
					}
				}
				if found := findCachedFile(dir, key); found != "" {
					t.Fatal("attachment is visible before verification finishes")
				}
				return verifyErr
			})
			if verifyErr != nil {
				entries, readErr := os.ReadDir(dir)
				if !errors.Is(err, verifyErr) || readErr != nil || len(entries) != 0 {
					t.Fatalf("rejected attachment remained on disk: %v, %v, %v", err, readErr, entries)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil || info.Size() != fileSize || findCachedFile(dir, key) != path {
				t.Fatalf("incorrect cached attachment: %v", err)
			}
		})
	}
}
