package client

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waArmadilloApplication"
	"go.mau.fi/whatsmeow/proto/waConsumerApplication"
	"go.mau.fi/whatsmeow/proto/waMsgApplication"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// Acknowledged FB messages must survive a daemon restart even if media decoding
// is still queued. Keep payloads in the private, account-specific spool until
// a cache snapshot containing their results has been durably written.
type waJournalRecord struct {
	Info        waTypes.MessageInfo `json:"info"`
	Kind        string              `json:"kind"`
	Payload     []byte              `json:"payload"`
	Application []byte              `json:"application,omitempty"`
}

func (m *Manager) waJournalDir(uid int64) string {
	return filepath.Join(m.store.Dir(), "wa-pending", strconv.FormatInt(uid, 10))
}

func encodeWAJournal(evt *events.FBMessage) ([]byte, error) {
	rec := waJournalRecord{Info: evt.Info}
	var msg proto.Message
	switch v := evt.Message.(type) {
	case *waConsumerApplication.ConsumerApplication:
		rec.Kind, msg = "consumer", v
	case *waArmadilloApplication.Armadillo:
		rec.Kind, msg = "armadillo", v
	default:
		rec.Kind, msg = "application", evt.FBApplication
	}
	if msg == nil {
		return nil, fmt.Errorf("unsupported FB message payload")
	}
	var err error
	rec.Payload, err = proto.Marshal(msg)
	if err != nil {
		return nil, err
	}
	if evt.FBApplication != nil && rec.Kind != "application" {
		rec.Application, err = proto.Marshal(evt.FBApplication)
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(rec)
}

func decodeWAJournal(raw []byte) (*events.FBMessage, error) {
	var rec waJournalRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, err
	}
	evt := &events.FBMessage{Info: rec.Info}
	switch rec.Kind {
	case "consumer":
		msg := &waConsumerApplication.ConsumerApplication{}
		if err := proto.Unmarshal(rec.Payload, msg); err != nil {
			return nil, err
		}
		evt.Message = msg
	case "armadillo":
		msg := &waArmadilloApplication.Armadillo{}
		if err := proto.Unmarshal(rec.Payload, msg); err != nil {
			return nil, err
		}
		evt.Message = msg
	case "application":
		app := &waMsgApplication.MessageApplication{}
		if err := proto.Unmarshal(rec.Payload, app); err != nil {
			return nil, err
		}
		decoded, err := whatsmeow.DecodeFBApplication(app)
		if err != nil {
			return nil, err
		}
		decoded.Info = rec.Info
		return &decoded, nil
	default:
		return nil, fmt.Errorf("unknown journal payload kind")
	}
	if len(rec.Application) > 0 {
		evt.FBApplication = &waMsgApplication.MessageApplication{}
		if err := proto.Unmarshal(rec.Application, evt.FBApplication); err != nil {
			return nil, err
		}
	}
	return evt, nil
}

// Keep account paths and message contents out of diagnostics.
func (m *Manager) logJournalFailure(stage string, err error) {
	if pe, ok := err.(*os.PathError); ok {
		err = pe.Err
	}
	if le, ok := err.(*os.LinkError); ok {
		err = le.Err
	}
	m.logger.Warn().Str("stage", stage).Err(err).Msg("E2EE journal failure")
}

// Disk I/O runs under waJournalMu (not m.mu) so unrelated reads/writes never
// stall on fsync while logout/account deletion remains serialized with spool writes.
func (m *Manager) acceptWAJournal(evt *events.FBMessage, source *whatsmeow.Client) bool {
	raw, err := encodeWAJournal(evt)
	if err != nil {
		m.logger.Warn().Err(err).Msg("Cannot encode pending E2EE event")
		return false
	}

	m.waJournalMu.Lock()
	defer m.waJournalMu.Unlock()

	m.mu.RLock()
	if !m.loggedIn || m.userID <= 0 || m.e2eeCli != source {
		m.mu.RUnlock()
		m.logger.Warn().Msg("E2EE journal rejected stale session")
		return false
	}
	uid, gen := m.userID, m.sessionGen
	dir := m.waJournalDir(uid)
	if SyncTraceEnabled() {
		m.logger.Info().Str("ref", syncRef(evt.Info.ID)).Type("payload_type", evt.Message).
			Bool("group", evt.Info.IsGroup || evt.Info.Chat.Server == waTypes.GroupServer).Bool("self", evt.Info.IsFromMe).
			Uint64("session", gen).Msg("[SYNC_TRACE] WA received before ACK")
	}
	m.mu.RUnlock()

	if err = os.MkdirAll(dir, 0700); err != nil {
		m.logJournalFailure("mkdir", err)
		return false
	}
	f, err := os.CreateTemp(dir, fmt.Sprintf("%020d-*.tmp", time.Now().UnixNano()))
	if err != nil {
		m.logJournalFailure("create", err)
		return false
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	stage := "write"
	if _, err = f.Write(raw); err == nil {
		stage = "sync"
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		stage = "close"
		err = closeErr
	}
	if err != nil {
		m.logJournalFailure(stage, err)
		return false
	}
	path := strings.TrimSuffix(tmp, ".tmp") + ".json"
	if err = os.Rename(tmp, path); err != nil {
		m.logJournalFailure("rename", err)
		return false
	}
	if d, openErr := os.Open(dir); openErr == nil {
		_ = d.Sync() // some QNX filesystems do not support directory fsync
		_ = d.Close()
	}

	m.mu.RLock()
	if !m.loggedIn || m.userID != uid || m.sessionGen != gen || m.e2eeCli != source {
		m.mu.RUnlock()
		_ = os.Remove(path)
		m.logger.Warn().Msg("E2EE journal rejected stale session after write")
		return false
	}
	m.logger.Info().Bool("group", evt.Info.IsGroup || evt.Info.Chat.Server == waTypes.GroupServer).Msg("[MSG_TRACE] E2EE journal accepted")
	m.enqueueJournalLocked(evt.Info, path)
	m.mu.RUnlock()
	return true
}

// Call with m.mu held. Queue only metadata, NOT decrypted attachment payloads.
func (m *Manager) enqueueJournalLocked(info waTypes.MessageInfo, path string) {
	m.waMediaMu.Lock()
	if m.waJournalPaths == nil {
		m.waJournalPaths = make(map[*events.FBMessage]string)
	}
	if m.waJournalQueued == nil {
		m.waJournalQueued = make(map[string]struct{})
	}
	if _, queued := m.waJournalQueued[path]; queued {
		m.waMediaMu.Unlock()
		return
	}
	if _, completed := m.waJournalDone[path]; completed {
		m.waMediaMu.Unlock()
		return
	}
	tid, _ := strconv.ParseInt(info.Chat.User, 10, 64)
	evt := &events.FBMessage{Info: info}
	wasEmpty := len(m.waMediaQueues[tid]) == 0
	m.waJournalPaths[evt] = path
	m.waJournalQueued[path] = struct{}{}
	m.waMediaQueues[tid] = append(m.waMediaQueues[tid], evt)
	if SyncTraceEnabled() {
		m.logger.Info().Str("ref", syncRef(info.ID)).Int("depth", len(m.waMediaQueues[tid])).
			Bool("start_worker", wasEmpty).Uint64("generation", m.waMediaGen).Msg("[SYNC_TRACE] journal queued")
	}
	gen := m.waMediaGen
	m.waMediaMu.Unlock()
	if wasEmpty {
		go m.drainWAMediaQueue(tid, gen)
	}
}

func (m *Manager) replayWAJournal(source *whatsmeow.Client) {
	m.waJournalMu.Lock()
	defer m.waJournalMu.Unlock()

	m.mu.RLock()
	if !m.loggedIn || m.userID <= 0 || m.e2eeCli != source {
		m.mu.RUnlock()
		return
	}
	uid, gen := m.userID, m.sessionGen
	dir := m.waJournalDir(uid)
	m.mu.RUnlock()

	entries, err := os.ReadDir(dir) // sorted oldest first by timestamp prefix
	if err != nil {
		if !os.IsNotExist(err) {
			m.logJournalFailure("replay_list", err)
		}
		return
	}
	if SyncTraceEnabled() {
		m.logger.Info().Int("entries", len(entries)).Uint64("session", gen).Msg("[SYNC_TRACE] journal replay scan")
	}
	type replayItem struct {
		info waTypes.MessageInfo
		path string
	}
	var items []replayItem
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			m.logJournalFailure("replay_read", err)
			continue
		}
		var rec waJournalRecord
		if err = json.Unmarshal(raw, &rec); err != nil {
			m.logger.Warn().Msg("Unreadable pending E2EE record retained for recovery")
			continue
		}
		items = append(items, replayItem{info: rec.Info, path: path})
	}
	if len(items) == 0 {
		return
	}
	m.mu.RLock()
	if !m.loggedIn || m.userID != uid || m.sessionGen != gen || m.e2eeCli != source {
		m.mu.RUnlock()
		return
	}
	for _, item := range items {
		m.enqueueJournalLocked(item.info, item.path)
	}
	m.mu.RUnlock()
}

func (m *Manager) retryWAJournalAfterReconnect(gen uint64, uid int64, old *whatsmeow.Client) {
	m.mu.RLock()
	source := m.e2eeCli
	retry := m.sessionGen == gen && m.userID == uid && m.loggedIn && m.e2eeConnected && source != nil && source != old
	m.mu.RUnlock()
	if retry {
		m.replayWAJournal(source)
	}
}
