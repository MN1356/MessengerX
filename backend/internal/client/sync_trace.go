package client

import (
	"context"
	"hash/maphash"
	"strconv"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix"
)

func SyncTraceEnabled() bool { return messagix.TesterSyncTrace == "enabled" }

// Correlate stages only during this process, without adding account or message IDs.
var traceSeed = maphash.MakeSeed()

func syncRef(id string) string {
	if id == "" {
		return "-"
	}
	return strconv.FormatUint(maphash.String(traceSeed, id), 16)
}

func (m *Manager) RunSyncTrace(ctx context.Context) {
	if !SyncTraceEnabled() {
		return
	}
	m.logger.Info().Int("cache_limit", maxMessagesPerChat).Int("history_limit", maxHistoryMessagesPerChat).Msg("[SYNC_TRACE] tester enabled")
	tick := time.NewTicker(5 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			m.mu.RLock()
			wa := m.e2eeCli
			m.waMediaMu.Lock()
			queued := len(m.waJournalPaths)
			queues := len(m.waMediaQueues)
			m.waMediaMu.Unlock()
			ev := m.logger.Info().Uint64("session", m.sessionGen).Bool("logged_in", m.loggedIn).Bool("ls_connected", m.connected).
				Bool("wa_connected", m.e2eeConnected).Bool("presence_stream", m.presenceStream != nil).
				Uint64("seq", m.seq).Int("threads", len(m.threads)).Int("journal_pending", queued).Int("media_queues", queues).
				Int("awaiting_commit", len(m.waJournalDone)).Int("downloads", len(m.downloads))
			m.mu.RUnlock()
			ev.Bool("wa_socket", wa != nil && wa.IsConnected()).Bool("wa_authenticated", wa != nil && wa.IsLoggedIn()).Msg("[SYNC_TRACE] heartbeat")
		}
	}
}

func (m *Manager) traceHistory(source string, tid int64) func([]Message, bool, error) {
	ref := syncRef(strconv.FormatInt(tid, 10))
	start := time.Now()
	m.logger.Info().Str("source", source).Str("chat_ref", ref).Msg("[SYNC_TRACE] history start")
	return func(rows []Message, more bool, err error) {
		m.logger.Info().Str("source", source).Str("chat_ref", ref).Int("rows", len(rows)).Bool("more", more).Bool("ok", err == nil).Type("error_type", err).Int64("elapsed_ms", time.Since(start).Milliseconds()).Msg("[SYNC_TRACE] history end")
	}
}
