package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	waTypes "go.mau.fi/whatsmeow/types"
)

// GetThreadParticipants returns known participants for a thread, sorted with admins first.
func (m *Manager) GetThreadParticipants(threadID int64) ([]ParticipantView, error) {
	if threadID <= 0 {
		return nil, fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.loggedIn {
		return nil, ErrNotLoggedIn
	}
	if _, ok := m.threads[threadID]; !ok {
		return nil, ErrThreadNotFound
	}
	seen := make(map[int64]bool)
	var ids []int64
	addID := func(id int64) {
		if id <= 0 || seen[id] {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}
	for _, pid := range m.threadParticipants[threadID] {
		addID(pid)
	}
	for _, msg := range m.messages[threadID] {
		if msg != nil && msg.SenderID > 0 {
			addID(msg.SenderID)
		}
	}
	if m.userID > 0 {
		addID(m.userID)
	}

	admins := m.threadAdmins[threadID]
	nicks := m.threadNicknames[threadID]
	reads := m.threadReadMs[threadID]

	out := make([]ParticipantView, 0, len(ids))
	for _, id := range ids {
		name := strings.TrimSpace(m.contacts[id])
		if name == "" && id == m.userID {
			name = strings.TrimSpace(m.userName)
		}
		if name == "" {
			for _, msg := range m.messages[threadID] {
				if msg != nil && msg.SenderID == id && strings.TrimSpace(msg.SenderName) != "" {
					name = msg.SenderName
					break
				}
			}
		}
		if name == "" {
			name = strconv.FormatInt(id, 10)
		}
		av := ""
		if id == m.userID {
			av = m.userAvatarPath
		} else if th := m.threads[id]; th != nil {
			av = th.AvatarPath
		}
		out = append(out, ParticipantView{
			ID:         id,
			Name:       name,
			Nickname:   nicks[id],
			AvatarPath: av,
			IsAdmin:    admins[id],
			ReadMs:     reads[id],
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsAdmin != out[j].IsAdmin {
			return out[i].IsAdmin
		}
		if out[i].ID == m.userID {
			return false
		}
		if out[j].ID == m.userID {
			return true
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// RenameThread renames a group thread.
func (m *Manager) RenameThread(ctx context.Context, threadID int64, name string) error {
	clean := strings.TrimSpace(name)
	if threadID <= 0 || clean == "" {
		return fmt.Errorf("%w: thread_id and name are required", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	cli := m.cli
	connected := m.connected
	th.Name = clean
	cp := *th
	m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()

	if connected && cli != nil {
		resp, err := cli.ExecuteTasks(ctx, &socket.RenameThreadTask{
			ThreadKey:  threadID,
			ThreadName: clean,
			SyncGroup:  1,
		})
		if err != nil {
			return fmt.Errorf("rename thread: %w", err)
		}
		if resp != nil {
			m.mu.Lock()
			m.ingestTableLocked(resp, false)
			m.mu.Unlock()
		}
	}
	return nil
}

// SetThreadImage uploads a local image and sets it as the group thread picture.
func (m *Manager) SetThreadImage(ctx context.Context, threadID int64, filePath string) error {
	if threadID <= 0 || strings.TrimSpace(filePath) == "" {
		return fmt.Errorf("%w: thread_id and path are required", ErrBadInput)
	}
	blockedDir := ""
	if m.store != nil {
		blockedDir = m.store.Dir()
	}
	if isBlockedOutgoingPath(filePath, blockedDir) {
		return fmt.Errorf("%w: access to internal path is denied", ErrBadInput)
	}
	media, err := readOutgoingMedia(filePath)
	if err != nil {
		return err
	}
	if !media.isImage {
		return fmt.Errorf("%w: group photo must be an image", ErrBadInput)
	}

	m.mu.RLock()
	if !m.loggedIn || m.cli == nil {
		m.mu.RUnlock()
		return ErrNotLoggedIn
	}
	if _, ok := m.threads[threadID]; !ok {
		m.mu.RUnlock()
		return ErrThreadNotFound
	}
	cli := m.cli
	nativeSession := m.nativeSession
	m.mu.RUnlock()

	if err := cli.WaitUntilCanSendMessages(ctx, connectWaitTimeout); err != nil {
		return fmt.Errorf("%w: %v", ErrNotConnected, err)
	}
	var fbid int64
	if nativeSession != nil && nativeSession.AccessToken != "" {
		fbid, err = cli.GetHTTP().SendRUploadRequest(ctx, nativeSession, &httpclient.RUploadMedia{
			Filename:  media.fileName,
			MimeType:  media.mimeType,
			MediaData: media.data,
		})
		if err != nil {
			return fmt.Errorf("rupload group image: %w", err)
		}
	} else {
		resp, upErr := cli.GetHTTP().SendMercuryUploadRequest(ctx, threadID, &httpclient.MercuryUploadMedia{
			Filename:  media.fileName,
			MimeType:  media.mimeType,
			MediaData: media.data,
		})
		if upErr != nil {
			return fmt.Errorf("mercury upload group image: %w", upErr)
		}
		if resp != nil && resp.Payload.RealMetadata != nil {
			fbid = resp.Payload.RealMetadata.GetFbId()
		}
	}
	if fbid == 0 {
		return fmt.Errorf("group image upload succeeded without attachment fbid")
	}
	resp, err := cli.ExecuteTasks(ctx, &socket.SetThreadImageTask{
		ThreadKey: threadID,
		ImageID:   fbid,
		SyncGroup: 1,
	})
	if err != nil {
		return fmt.Errorf("set thread image: %w", err)
	}

	var localAvatar string
	if pngBytes, cErr := buildCircleAvatarPNG(media.data); cErr == nil {
		if saved, sErr := saveMediaBytes(m.mediaDir(), fmt.Sprintf("grp-set-%d-%d", threadID, time.Now().UnixMilli()), "image/png", pngBytes); sErr == nil {
			localAvatar = saved
		}
	}

	m.mu.Lock()
	if resp != nil {
		m.ingestTableLocked(resp, false)
	}
	if th := m.threads[threadID]; th != nil && localAvatar != "" {
		m.threadCustomPic[threadID] = true
		th.AvatarPath = localAvatar
		cp := *th
		m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	}
	m.mu.Unlock()
	m.schedulePersistCacheSnapshot()
	return nil
}

// AddParticipants adds one or more contacts to a group thread.
func (m *Manager) AddParticipants(ctx context.Context, threadID int64, contactIDs []int64) error {
	if threadID <= 0 {
		return fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	clean := make([]int64, 0, len(contactIDs))
	seen := make(map[int64]bool)
	for _, id := range contactIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return fmt.Errorf("%w: at least one participant is required", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	if _, ok := m.threads[threadID]; !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	for _, id := range clean {
		m.addThreadParticipantLocked(threadID, id)
	}
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	if connected && cli != nil {
		resp, err := cli.ExecuteTasks(ctx, &socket.AddParticipantsTask{
			ThreadKey:  threadID,
			ContactIDs: clean,
			SyncGroup:  1,
		})
		if err != nil {
			return fmt.Errorf("add participants: %w", err)
		}
		if resp != nil {
			m.mu.Lock()
			m.ingestTableLocked(resp, false)
			m.mu.Unlock()
		}
	}
	return nil
}

// RemoveParticipant removes a participant from a group thread (or leaves the group when contactID <= 0 or equals self).
func (m *Manager) RemoveParticipant(ctx context.Context, threadID int64, contactID int64) error {
	if threadID <= 0 {
		return fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	if _, ok := m.threads[threadID]; !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	targetID := contactID
	if targetID <= 0 {
		targetID = m.userID
	}
	if targetID <= 0 {
		m.mu.Unlock()
		return fmt.Errorf("%w: invalid contact id", ErrBadInput)
	}
	isSelf := targetID == m.userID
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	if connected && cli != nil {
		resp, err := cli.ExecuteTasks(ctx, &socket.RemoveParticipantTask{
			ThreadID:  threadID,
			ContactID: targetID,
		})
		if err != nil {
			return fmt.Errorf("remove participant: %w", err)
		}
		if resp != nil {
			m.mu.Lock()
			m.ingestTableLocked(resp, false)
			m.mu.Unlock()
		}
	}

	m.mu.Lock()
	if isSelf {
		m.removeThreadLocalLocked(threadID)
	} else {
		cur := m.threadParticipants[threadID]
		filtered := make([]int64, 0, len(cur))
		for _, id := range cur {
			if id != targetID {
				filtered = append(filtered, id)
			}
		}
		m.threadParticipants[threadID] = filtered
		if m.threadAdmins[threadID] != nil {
			delete(m.threadAdmins[threadID], targetID)
		}
	}
	m.mu.Unlock()
	m.schedulePersistCacheSnapshot()
	return nil
}

// UpdateAdmin grants or revokes admin status for a group participant.
func (m *Manager) UpdateAdmin(ctx context.Context, threadID int64, contactID int64, isAdmin bool) error {
	if threadID <= 0 || contactID <= 0 {
		return fmt.Errorf("%w: thread_id and contact_id are required", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	if _, ok := m.threads[threadID]; !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	if m.threadAdmins[threadID] == nil {
		m.threadAdmins[threadID] = make(map[int64]bool)
	}
	m.threadAdmins[threadID][contactID] = isAdmin
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	if connected && cli != nil {
		adminVal := 0
		if isAdmin {
			adminVal = 1
		}
		resp, err := cli.ExecuteTasks(ctx, &socket.UpdateAdminTask{
			ThreadKey: threadID,
			ContactID: contactID,
			IsAdmin:   adminVal,
		})
		if err != nil {
			return fmt.Errorf("update admin: %w", err)
		}
		if resp != nil {
			m.mu.Lock()
			m.ingestTableLocked(resp, false)
			m.mu.Unlock()
		}
	}
	return nil
}

// MuteThread mutes or unmutes notifications for a thread and syncs to Meta.
// expireMs: 0 = unmute, -1 = mute indefinitely, > 0 = Unix ms timestamp when mute expires.
func (m *Manager) MuteThread(ctx context.Context, threadID int64, expireMs int64) error {
	if threadID <= 0 {
		return fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	th.MuteExpireMs = expireMs
	cp := *th
	m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()

	if connected && cli != nil {
		if _, err := cli.ExecuteTasks(ctx, &socket.MuteThreadTask{
			ThreadKey:        threadID,
			MailboxType:      0,
			MuteExpireTimeMS: expireMs,
			SyncGroup:        1,
		}); err != nil {
			return fmt.Errorf("mute thread: %w", err)
		}
	}
	return nil
}

// AcceptMessageRequest accepts a pending message request and moves it to Inbox.
func (m *Manager) AcceptMessageRequest(ctx context.Context, threadID int64) error {
	if threadID <= 0 {
		return fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	th.Folder = "inbox"
	cp := *th
	m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	cli := m.cli
	connected := m.connected
	isEncrypted := th.Encrypted
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()

	if !isEncrypted && connected && cli != nil {
		resp, err := cli.ExecuteTasks(ctx, &socket.AcceptMessageRequestTask{
			ThreadKey: threadID,
			SyncGroup: 1,
		})
		if err != nil {
			return fmt.Errorf("accept message request: %w", err)
		}
		if resp != nil {
			m.mu.Lock()
			m.ingestTableLocked(resp, false)
			m.mu.Unlock()
		}
	}
	return nil
}

func (m *Manager) removeThreadLocalLocked(threadID int64) {
	delete(m.threads, threadID)
	delete(m.messages, threadID)
	delete(m.msgSeen, threadID)
	delete(m.ranges, threadID)
	delete(m.threadParticipants, threadID)
	delete(m.threadAdmins, threadID)
	delete(m.threadNicknames, threadID)
	delete(m.threadReadMs, threadID)
	delete(m.threadDeliveredMs, threadID)
	delete(m.threadAvatarURL, threadID)
	delete(m.threadCustomPic, threadID)
	m.pushEventLocked(Event{Type: "thread_deleted", ThreadID: threadID})
}

// DeleteThread deletes a conversation locally and on Meta.
func (m *Manager) DeleteThread(ctx context.Context, threadID int64) error {
	if threadID <= 0 {
		return fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	cli := m.cli
	connected := m.connected
	isEncrypted := th.Encrypted
	m.removeThreadLocalLocked(threadID)
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()

	if !isEncrypted && connected && cli != nil {
		if _, err := cli.ExecuteTasks(ctx, &socket.DeleteThreadTask{
			ThreadKey:  threadID,
			RemoveType: 0,
			SyncGroup:  1,
		}); err != nil {
			return fmt.Errorf("delete thread: %w", err)
		}
	}
	return nil
}

// DeleteMessageForMe removes a message only for the current user.
func (m *Manager) DeleteMessageForMe(ctx context.Context, threadID int64, messageID string) error {
	messageID = strings.TrimSpace(messageID)
	if threadID <= 0 || messageID == "" {
		return fmt.Errorf("%w: thread_id and message_id are required", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	msgs := m.messages[threadID]
	filtered := make([]*Message, 0, len(msgs))
	removed := false
	for _, msg := range msgs {
		if msg != nil && msg.ID == messageID {
			removed = true
			continue
		}
		filtered = append(filtered, msg)
	}
	if !removed {
		m.mu.Unlock()
		return fmt.Errorf("%w: message not found", ErrBadInput)
	}
	m.messages[threadID] = filtered
	if seen := m.msgSeen[threadID]; seen != nil {
		delete(seen, messageID)
	}
	th.Snippet = m.latestMessageSnippetLocked(threadID)
	thCp := *th
	m.pushEventLocked(Event{
		Type:     "message_deleted",
		ThreadID: threadID,
		Message:  &Message{ID: messageID, ThreadID: threadID},
	})
	m.pushEventLocked(Event{Type: "thread_update", ThreadID: threadID, Thread: &thCp})
	cli := m.cli
	connected := m.connected
	isEncrypted := th.Encrypted
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()

	if !isEncrypted && connected && cli != nil {
		if _, err := cli.ExecuteTasks(ctx, &socket.DeleteMessageMeOnlyTask{
			ThreadKey: threadID,
			MessageId: messageID,
		}); err != nil {
			return fmt.Errorf("delete message for me: %w", err)
		}
	}
	return nil
}

// SetUserBlockStatus blocks or unblocks a Messenger user.
func (m *Manager) SetUserBlockStatus(ctx context.Context, userID int64, block bool) error {
	if userID <= 0 {
		return fmt.Errorf("%w: invalid user id", ErrBadInput)
	}
	m.mu.RLock()
	if !m.loggedIn {
		m.mu.RUnlock()
		return ErrNotLoggedIn
	}
	cli := m.cli
	connected := m.connected
	m.mu.RUnlock()

	if !connected || cli == nil {
		return ErrNotConnected
	}
	action := 0
	if block {
		action = 1
	}
	resp, err := cli.ExecuteTasks(ctx, &socket.SetUserBlockStatusTask{
		BlockeeID:       userID,
		RequestID:       strconv.FormatInt(time.Now().UnixMilli(), 10),
		UserBlockAction: action,
	})
	if err != nil {
		return fmt.Errorf("set block status: %w", err)
	}
	if resp != nil {
		m.mu.Lock()
		m.ingestTableLocked(resp, false)
		m.mu.Unlock()
	}
	return nil
}

// reportPresenceIfVisible reports LightSpeed foreground/background app state (throttled to 45s).
func (m *Manager) reportPresenceIfVisible() {
	m.presenceReportMu.Lock()
	defer m.presenceReportMu.Unlock()
	m.mu.Lock()
	if !m.connected || m.cli == nil {
		m.mu.Unlock()
		return
	}
	if !m.lastPresenceReportAt.IsZero() && time.Since(m.lastPresenceReportAt) < 45*time.Second {
		m.mu.Unlock()
		return
	}
	m.lastPresenceReportAt = time.Now()
	visible := m.presenceVisible
	m.mu.Unlock()
	if err := m.reportLightSpeedPresence(context.Background(), visible); err != nil {
		m.mu.Lock()
		m.lastPresenceReportAt = time.Time{}
		m.mu.Unlock()
	}
}

// reportLightSpeedPresence sends socket.ReportAppStateTask on ls_presence_report_app_state.
func (m *Manager) reportLightSpeedPresence(ctx context.Context, foreground bool) error {
	m.mu.RLock()
	cli := m.cli
	gen := m.sessionGen
	connected := m.connected
	m.mu.RUnlock()
	if cli == nil || !connected {
		return nil
	}
	appState := table.BACKGROUND
	if foreground {
		appState = table.FOREGROUND
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	resp, err := cli.ExecuteTasks(reqCtx, &socket.ReportAppStateTask{
		AppState:  appState,
		RequestID: strconv.FormatInt(time.Now().UnixMilli(), 10),
	})
	if err != nil {
		m.logger.Warn().Err(err).Bool("foreground", foreground).Msg("LightSpeed ReportAppStateTask failed")
		return err
	}
	pRows := 0
	tRows := 0
	if resp != nil {
		pRows = len(resp.LSDeleteThenInsertContactPresence)
		tRows = len(resp.LSTruncatePresenceDatabase)
		m.mu.Lock()
		if m.cli != cli || m.sessionGen != gen || !m.loggedIn {
			m.mu.Unlock()
			return ErrNotConnected
		}
		m.ingestTableLocked(resp, false)
		m.mu.Unlock()
	}
	m.logger.Info().Bool("foreground", foreground).Int("presence_rows", pRows).Int("truncated", tRows).Msg("LightSpeed ReportAppStateTask sent")
	return nil
}

// SetActiveStatus updates whether the user's online/typing presence is shared.
func (m *Manager) SetActiveStatus(ctx context.Context, visible bool) error {
	m.presenceReportMu.Lock()
	defer m.presenceReportMu.Unlock()
	m.mu.Lock()
	m.presenceVisible = visible
	m.lastPresenceReportAt = time.Now()
	e2ee := m.e2eeCli
	e2eeReady := m.e2eeConnected
	m.mu.Unlock()

	if e2ee != nil && e2eeReady && e2ee.IsConnected() {
		pres := waTypes.PresenceAvailable
		if !visible {
			pres = waTypes.PresenceUnavailable
		}
		if err := e2ee.SendPresence(ctx, pres); err != nil {
			m.logger.Warn().Err(err).Bool("visible", visible).Msg("Send E2EE presence update failed")
		}
	}
	if err := m.reportLightSpeedPresence(ctx, visible); err != nil {
		m.mu.Lock()
		if m.presenceVisible == visible {
			m.lastPresenceReportAt = time.Time{}
		}
		m.mu.Unlock()
	}
	m.sendPresenceReportingAmendment(ctx, visible)
	return nil
}

// ActiveStatusVisible returns whether active status presence sharing is enabled.
func (m *Manager) ActiveStatusVisible() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.presenceVisible
}

type setNicknameTask struct {
	ThreadKey int64  `json:"thread_key"`
	ContactID int64  `json:"contact_id"`
	Nickname  string `json:"nickname"`
}

func (t *setNicknameTask) GetLabel() string      { return "44" }
func (t *setNicknameTask) Create() (any, string) { return t, "nickname" }

type setQuickEmojiTask struct {
	ThreadKey   int64  `json:"thread_key"`
	CustomEmoji string `json:"custom_emoji"`
}

func (t *setQuickEmojiTask) GetLabel() string      { return "43" }
func (t *setQuickEmojiTask) Create() (any, string) { return t, "hot_like" }

type setPinnedMessageTask struct {
	ThreadKey int64  `json:"thread_key"`
	MessageID string `json:"message_id"`
	SetPinned int    `json:"set_pinned"`
}

func (t *setPinnedMessageTask) GetLabel() string { return "430" }
func (t *setPinnedMessageTask) Create() (any, string) {
	return t, fmt.Sprintf("pin_msg_%d", t.ThreadKey)
}

type setDisappearingTask struct {
	ThreadKey           int64 `json:"thread_key"`
	ExpirationInSeconds int64 `json:"expiration_in_seconds"`
}

func (t *setDisappearingTask) GetLabel() string      { return "199" }
func (t *setDisappearingTask) Create() (any, string) { return t, "disappearing_mode" }

type markUnreadTask struct {
	ThreadID            int64 `json:"thread_id"`
	LastReadWatermarkTs int64 `json:"last_read_watermark_ts"`
	SyncGroup           int64 `json:"sync_group"`
}

func (t *markUnreadTask) GetLabel() string      { return "21" }
func (t *markUnreadTask) Create() (any, string) { return t, strconv.FormatInt(t.ThreadID, 10) }

// SetNickname updates a participant's nickname in threadID locally and syncs to Meta.
func (m *Manager) SetNickname(ctx context.Context, threadID, contactID int64, nickname string) error {
	if threadID <= 0 || contactID <= 0 {
		return fmt.Errorf("%w: thread_id and contact_id are required", ErrBadInput)
	}
	clean := strings.TrimSpace(nickname)
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	if m.threadNicknames[threadID] == nil {
		m.threadNicknames[threadID] = make(map[int64]string)
	}
	if clean == "" {
		delete(m.threadNicknames[threadID], contactID)
	} else {
		m.threadNicknames[threadID][contactID] = clean
	}
	if th != nil {
		th.PeerNickname = m.resolvePeerNicknameLocked(th)
		cp := *th
		m.pushEventLocked(Event{Type: "thread_update", ThreadID: threadID, Thread: &cp})
	}
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()
	if connected && cli != nil {
		resp, err := cli.ExecuteTasks(ctx, &setNicknameTask{
			ThreadKey: threadID,
			ContactID: contactID,
			Nickname:  clean,
		})
		if err != nil {
			return fmt.Errorf("set nickname: %w", err)
		}
		if resp != nil {
			m.ingestTaskTable(resp)
		}
	}
	return nil
}

// SetQuickEmoji updates the thread's quick reaction emoji locally and syncs to Meta.
func (m *Manager) SetQuickEmoji(ctx context.Context, threadID int64, emoji string) error {
	clean := strings.TrimSpace(emoji)
	if threadID <= 0 || clean == "" {
		return fmt.Errorf("%w: thread_id and emoji are required", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	th.CustomEmoji = clean
	cp := *th
	m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()
	if connected && cli != nil {
		resp, err := cli.ExecuteTasks(ctx, &setQuickEmojiTask{
			ThreadKey:   threadID,
			CustomEmoji: clean,
		})
		if err != nil {
			return fmt.Errorf("set quick emoji: %w", err)
		}
		if resp != nil {
			m.ingestTaskTable(resp)
		}
	}
	return nil
}

// SetPinnedMessage pins or unpins a message in threadID locally and syncs to Meta.
func (m *Manager) SetPinnedMessage(ctx context.Context, threadID int64, messageID string, pinned bool) error {
	cleanID := strings.TrimSpace(messageID)
	if threadID <= 0 || (pinned && cleanID == "") {
		return fmt.Errorf("%w: invalid thread or message id", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	if pinned {
		th.PinnedMessageID = cleanID
		th.PinnedMessageText = ""
		th.PinnedMessageSender = ""
		for _, msg := range m.messages[threadID] {
			if msg != nil && msg.ID == cleanID {
				th.PinnedMessageText = messageSnippet(msg)
				th.PinnedMessageSender = msg.SenderName
				break
			}
		}
	} else {
		if cleanID == "" {
			cleanID = th.PinnedMessageID
		}
		th.PinnedMessageID = ""
		th.PinnedMessageText = ""
		th.PinnedMessageSender = ""
	}
	cp := *th
	m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()
	if connected && cli != nil && cleanID != "" {
		flag := 0
		if pinned {
			flag = 1
		}
		resp, err := cli.ExecuteTasks(ctx, &setPinnedMessageTask{
			ThreadKey: threadID,
			MessageID: cleanID,
			SetPinned: flag,
		})
		if err != nil {
			return fmt.Errorf("set pinned message: %w", err)
		}
		if resp != nil {
			m.ingestTaskTable(resp)
		}
	}
	return nil
}

// SetDisappearing sets the disappearing message TTL (in seconds; 0 disables) and syncs to Meta.
func (m *Manager) SetDisappearing(ctx context.Context, threadID int64, ttlSeconds int64) error {
	if threadID <= 0 || ttlSeconds < 0 {
		return fmt.Errorf("%w: invalid thread_id or ttl", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	th.DisappearingTtl = ttlSeconds
	cp := *th
	m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()
	if connected && cli != nil {
		resp, err := cli.ExecuteTasks(ctx, &setDisappearingTask{
			ThreadKey:           threadID,
			ExpirationInSeconds: ttlSeconds,
		})
		if err != nil {
			return fmt.Errorf("set disappearing: %w", err)
		}
		if resp != nil {
			m.ingestTaskTable(resp)
		}
	}
	return nil
}

// MarkUnread marks a conversation as unread locally and syncs watermark to Meta.
func (m *Manager) MarkUnread(ctx context.Context, threadID int64) error {
	if threadID <= 0 {
		return fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	if th.UnreadCount <= 0 {
		th.UnreadCount = 1
	}
	watermark := th.LastActivityMs
	for _, msg := range m.messages[threadID] {
		if msg != nil && msg.TimestampMs > watermark {
			watermark = msg.TimestampMs
		}
	}
	if watermark > 0 {
		watermark--
	}
	cp := *th
	m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	cli := m.cli
	connected := m.connected
	isEncrypted := th.Encrypted
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()
	if !isEncrypted && connected && cli != nil && watermark >= 0 {
		if _, err := cli.ExecuteTasks(ctx, &markUnreadTask{
			ThreadID:            threadID,
			LastReadWatermarkTs: watermark,
			SyncGroup:           1,
		}); err != nil {
			return fmt.Errorf("mark unread: %w", err)
		}
	}
	return nil
}

// RestrictThread restricts or unrestricts a conversation (mutes notifications and moves to archived/inbox).
func (m *Manager) RestrictThread(ctx context.Context, threadID int64, restrict bool) error {
	if threadID <= 0 {
		return fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	var muteExpire int64
	if restrict {
		muteExpire = -1
		th.Folder = "archived"
	} else {
		muteExpire = 0
		th.Folder = "inbox"
	}
	th.MuteExpireMs = muteExpire
	cp := *th
	m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()
	if connected && cli != nil {
		if _, err := cli.ExecuteTasks(ctx, &socket.MuteThreadTask{
			ThreadKey:        threadID,
			MuteExpireTimeMS: muteExpire,
			SyncGroup:        1,
		}); err != nil {
			return fmt.Errorf("restrict thread: %w", err)
		}
	}
	return nil
}

// SetReadReceipts enables or disables sending remote read receipts in MarkRead.
func (m *Manager) SetReadReceipts(enabled bool) {
	m.mu.Lock()
	m.sendReadReceipts = enabled
	m.mu.Unlock()
}

// ReadReceiptsEnabled returns whether remote read receipts are sent on MarkRead.
func (m *Manager) ReadReceiptsEnabled() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.sendReadReceipts
}

// RefreshThreadInfo fetches extended thread metadata (invite link, description, members) via Lightspeed.
func (m *Manager) RefreshThreadInfo(ctx context.Context, threadID int64) (*Thread, error) {
	if threadID <= 0 {
		return nil, fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	m.mu.RLock()
	if !m.loggedIn {
		m.mu.RUnlock()
		return nil, ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok || th == nil {
		m.mu.RUnlock()
		return nil, ErrThreadNotFound
	}
	isEnc := th.Encrypted
	tt := th.ThreadType
	parentKey := th.ParentThreadKey
	cli := m.cli
	connected := m.connected
	cp := *th
	m.mu.RUnlock()

	if isEnc || !connected || cli == nil {
		return &cp, nil
	}
	resp, err := cli.ExecuteTasks(ctx, &socket.FetchAdditionalThreadData{ThreadKey: threadID})
	if err != nil {
		return nil, fmt.Errorf("refresh thread info: %w", err)
	}
	if resp != nil {
		m.mu.Lock()
		m.ingestTableLocked(resp, false)
		if updated, ok := m.threads[threadID]; ok && updated != nil {
			cp = *updated
		}
		m.mu.Unlock()
		m.schedulePersistCacheSnapshot()
	}
	isCommunity := (tt >= int64(table.COMMUNITY_FOLDER) && tt <= int64(table.COMMUNITY_SUB_THREAD)) || parentKey > 0
	if isCommunity {
		commID := parentKey
		if commID <= 0 {
			commID = threadID
		}
		if memResp, memErr := cli.ExecuteTasks(ctx, &socket.FetchCommunityMemberList{
			CommunityID: commID,
			Roles:       []int{0},
			Source:      7,
			ThreadKey:   threadID,
			ThreadRoles: []int{},
			RequestID:   time.Now().UnixMilli(),
		}); memErr == nil && memResp != nil {
			m.mu.Lock()
			m.ingestTableLocked(memResp, false)
			if updated, ok := m.threads[threadID]; ok && updated != nil {
				cp = *updated
			}
			m.mu.Unlock()
		}
	}
	return &cp, nil
}

func dirStatsRecursive(dir string) (int64, int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	var totalBytes int64
	var fileCount int
	for _, entry := range entries {
		if entry.IsDir() {
			subBytes, subCount := dirStatsRecursive(filepath.Join(dir, entry.Name()))
			totalBytes += subBytes
			fileCount += subCount
			continue
		}
		info, statErr := entry.Info()
		if statErr != nil {
			continue
		}
		totalBytes += info.Size()
		fileCount++
	}
	return totalBytes, fileCount
}

const cacheStatsTTL = 60 * time.Second

// PrewarmCacheStats populates the cached media directory size in the background
// so opening Settings on BB10 does not stall on walking thousands of eMMC files.
func (m *Manager) PrewarmCacheStats() {
	dir := m.mediaDir()
	if dir == "" {
		return
	}
	m.cacheStatsMu.Lock()
	if m.cacheStatsRefreshing || (m.cacheStatsDir == dir && !m.cacheStatsAt.IsZero() && time.Since(m.cacheStatsAt) < cacheStatsTTL) {
		m.cacheStatsMu.Unlock()
		return
	}
	m.cacheStatsRefreshing = true
	m.cacheStatsMu.Unlock()

	totalBytes, fileCount := dirStatsRecursive(dir)
	m.cacheStatsMu.Lock()
	m.cacheStatsDir = dir
	m.cacheStatsBytes = totalBytes
	m.cacheStatsCount = fileCount
	m.cacheStatsAt = time.Now()
	m.cacheStatsRefreshing = false
	m.cacheStatsMu.Unlock()
}

// CacheStats returns the total bytes and file count inside the downloaded media cache directory.
func (m *Manager) CacheStats() (int64, int) {
	dir := m.mediaDir()
	if dir == "" {
		return 0, 0
	}
	m.cacheStatsMu.Lock()
	if m.cacheStatsDir == dir && !m.cacheStatsAt.IsZero() {
		b, c := m.cacheStatsBytes, m.cacheStatsCount
		stale := time.Since(m.cacheStatsAt) >= cacheStatsTTL
		needRefresh := stale && !m.cacheStatsRefreshing
		if needRefresh {
			m.cacheStatsRefreshing = true
		}
		m.cacheStatsMu.Unlock()
		if needRefresh {
			go func(d string) {
				tb, fc := dirStatsRecursive(d)
				m.cacheStatsMu.Lock()
				if m.cacheStatsDir == d || m.cacheStatsDir == "" {
					m.cacheStatsDir = d
					m.cacheStatsBytes = tb
					m.cacheStatsCount = fc
					m.cacheStatsAt = time.Now()
				}
				m.cacheStatsRefreshing = false
				m.cacheStatsMu.Unlock()
			}(dir)
		}
		return b, c
	}
	m.cacheStatsMu.Unlock()

	totalBytes, fileCount := dirStatsRecursive(dir)
	m.cacheStatsMu.Lock()
	m.cacheStatsDir = dir
	m.cacheStatsBytes = totalBytes
	m.cacheStatsCount = fileCount
	m.cacheStatsAt = time.Now()
	m.cacheStatsMu.Unlock()
	return totalBytes, fileCount
}

// ClearMediaCache deletes downloaded media/avatar cache files and returns freed bytes and file count.
func (m *Manager) ClearMediaCache() (int64, int, error) {
	dir := m.mediaDir()
	if dir == "" {
		return 0, 0, nil
	}
	bytesBefore, countBefore := m.CacheStats()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			m.cacheStatsMu.Lock()
			m.cacheStatsDir = dir
			m.cacheStatsBytes = 0
			m.cacheStatsCount = 0
			m.cacheStatsAt = time.Now()
			m.cacheStatsMu.Unlock()
			return 0, 0, nil
		}
		return 0, 0, err
	}
	for _, entry := range entries {
		_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
	}
	m.cacheStatsMu.Lock()
	m.cacheStatsDir = dir
	m.cacheStatsBytes = 0
	m.cacheStatsCount = 0
	m.cacheStatsAt = time.Now()
	m.cacheStatsMu.Unlock()
	m.resetStoriesCache()
	m.mu.Lock()
	savedThreadURLs := make(map[int64]string, len(m.threadAvatarURL))
	for tid, u := range m.threadAvatarURL {
		if u != "" {
			savedThreadURLs[tid] = u
		}
	}
	savedSelfURL := m.userAvatarURL
	var savedSelfFallback []string
	if m.userID > 0 {
		savedSelfFallback = append(savedSelfFallback, m.contactAvatars[m.userID]...)
	}
	for _, th := range m.threads {
		if th != nil {
			th.AvatarPath = ""
		}
	}
	m.threadAvatarURL = make(map[int64]string)
	m.avatarLookupsTried = make(map[int64]bool)
	for _, list := range m.messages {
		for _, msg := range list {
			if msg != nil {
				msg.ImagePath = ""
				msg.FilePath = ""
				msg.LinkImagePath = ""
			}
		}
	}
	m.userAvatarPath = ""
	if savedSelfURL != "" {
		m.queueSelfAvatarLocked([]string{savedSelfURL})
	} else if len(savedSelfFallback) > 0 {
		m.queueSelfAvatarLocked(savedSelfFallback)
	}
	for tid, u := range savedThreadURLs {
		if th := m.threads[tid]; th != nil {
			m.threadAvatarURL[tid] = u
			m.queueThreadAvatarLocked(th, []string{u})
		}
	}
	for tid, th := range m.threads {
		if th != nil && (th.ThreadType == 0 || table.ThreadType(th.ThreadType).IsOneToOne()) && m.threadAvatarURL[tid] == "" {
			if urls := m.contactAvatars[tid]; len(urls) > 0 {
				m.queueThreadAvatarLocked(th, urls)
			}
		}
	}
	m.pushEventLocked(Event{Type: "state"})
	m.permanentMediaFailed = nil
	m.mu.Unlock()
	m.resetLinkPreviews()
	m.schedulePersistCacheSnapshot()
	go m.backfillMissingAvatars(false)
	return bytesBefore, countBefore, nil
}
