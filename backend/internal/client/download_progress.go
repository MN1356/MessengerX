package client

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"time"
)

type downloadKey struct{}
type downloadJob struct {
	manager          *Manager
	generation       uint64
	tid              int64
	id               string
	expectedSize     int64
	lightspeedTarget string
}

func (m *Manager) downloadContext(ctx context.Context, gen uint64, tid int64, id string) context.Context {
	return context.WithValue(ctx, downloadKey{}, &downloadJob{manager: m, generation: gen, tid: tid, id: id})
}

func (m *Manager) lightspeedDownloadContext(ctx context.Context, gen uint64, tid int64, id, target string, expectedSize int64) context.Context {
	return context.WithValue(ctx, downloadKey{}, &downloadJob{
		manager: m, generation: gen, tid: tid, id: id, lightspeedTarget: target, expectedSize: expectedSize,
	})
}

// Snapshot alongside /events so opening a chat mid-transfer needs no event replay.
func (m *Manager) MediaDownloads() map[string]map[string]int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var result map[string]map[string]int
	for body, pct := range m.downloads {
		if result == nil {
			result = make(map[string]map[string]int)
		}
		tid := strconv.FormatInt(body.job.tid, 10)
		if result[tid] == nil {
			result[tid] = make(map[string]int)
		}
		// A duplicate in-flight request must not make the visible value
		// alternate based on Go map iteration order.
		if prev, ok := result[tid][body.job.id]; !ok || pct > prev {
			result[tid][body.job.id] = pct
		}
	}
	return result
}

type progressBody struct {
	closed bool // protected by manager.mu
	io.ReadCloser
	job             *downloadJob
	total, received int64
	lastPct         int
}

func trackDownload(ctx context.Context, resp *http.Response) {
	job, _ := ctx.Value(downloadKey{}).(*downloadJob)
	if job == nil || resp.StatusCode != http.StatusOK {
		return
	}
	total := resp.ContentLength
	if total < 0 && job.expectedSize > 0 {
		total = job.expectedSize
	}
	b := &progressBody{ReadCloser: resp.Body, job: job, total: total}
	if SyncTraceEnabled() && job.lightspeedTarget == "file" {
		job.manager.logger.Info().Str("ref", syncRef(job.id)).
			Int64("http_bytes", resp.ContentLength).Int64("attachment_bytes", job.expectedSize).
			Int64("total_bytes", total).Msg("[SYNC_TRACE] LS file download started")
	}
	resp.Body = b
	if b.total > 0 {
		b.publish(0)
	} else {
		b.publish(-1)
	}
}

func (b *progressBody) publish(pct int) {
	m := b.job.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sessionGen != b.job.generation || !m.loggedIn || b.closed {
		return
	}
	if m.downloads == nil {
		m.downloads = make(map[*progressBody]int)
	}
	if SyncTraceEnabled() && b.job.lightspeedTarget == "file" {
		previous, active := m.downloads[b]
		if !active || pct/25 > previous/25 || (pct == 99 && previous < 99) {
			m.logger.Info().Str("ref", syncRef(b.job.id)).Int("percent", pct).
				Msg("[SYNC_TRACE] LS file download progress")
		}
	}
	m.downloads[b] = pct
	b.lastPct = pct
	m.wakeDownloadsLocked()
}

// Coalesce bursts without losing the last change when a transfer stalls
// or another transfer finishes inside the throttle interval.
func (m *Manager) wakeDownloadsLocked() {
	if m.downloadWakePending {
		return
	}
	delay := 300*time.Millisecond - time.Since(m.lastDownloadWake)
	if delay <= 0 {
		m.lastDownloadWake = time.Now()
		m.pushEventLocked(Event{Type: "media_progress"})
		return
	}
	gen := m.sessionGen
	m.downloadWakePending = true
	time.AfterFunc(delay, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.sessionGen != gen {
			return
		}
		m.downloadWakePending = false
		m.lastDownloadWake = time.Now()
		m.pushEventLocked(Event{Type: "media_progress"})
	})
}

func (b *progressBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.received += int64(n)
	if b.total > 0 {
		pct := int(float64(b.received) * 100 / float64(b.total))
		if pct > 99 {
			pct = 99
		}
		if pct > b.lastPct {
			b.publish(pct)
		}
	}
	return n, err
}

func (b *progressBody) Close() error {
	m := b.job.manager
	m.mu.Lock()
	b.closed = true
	if _, ok := m.downloads[b]; ok {
		delete(m.downloads, b)
		m.wakeDownloadsLocked()
	}
	m.mu.Unlock()
	return b.ReadCloser.Close()
}

type progressTransport struct{ http.RoundTripper }

func (t progressTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(req)
	if err == nil {
		trackDownload(req.Context(), resp)
	}
	return resp, err
}

// Match whatsmeow's default media transport, observing only tagged downloads.
func progressHTTPClient() *http.Client {
	return &http.Client{Transport: progressTransport{http.DefaultTransport.(*http.Transport).Clone()}}
}
