package client

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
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

	go m.persistCacheSnapshot()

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
	go m.persistCacheSnapshot()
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
	go m.persistCacheSnapshot()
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

	go m.persistCacheSnapshot()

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

	go m.persistCacheSnapshot()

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

	go m.persistCacheSnapshot()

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

	go m.persistCacheSnapshot()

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

// SetActiveStatus updates whether the user's online/typing presence is shared.
func (m *Manager) SetActiveStatus(ctx context.Context, visible bool) error {
	m.mu.Lock()
	m.presenceVisible = visible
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
	return nil
}

// ActiveStatusVisible returns whether active status presence sharing is enabled.
func (m *Manager) ActiveStatusVisible() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.presenceVisible
}

// CacheStats returns the total bytes and file count inside the downloaded media cache directory.
func (m *Manager) CacheStats() (int64, int) {
	dir := m.mediaDir()
	if dir == "" {
		return 0, 0
	}
	var totalBytes int64
	var fileCount int
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr == nil {
			totalBytes += info.Size()
			fileCount++
		}
		return nil
	})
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
			return 0, 0, nil
		}
		return 0, 0, err
	}
	for _, entry := range entries {
		_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
	}
	m.mu.Lock()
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
	m.mu.Unlock()
	go m.persistCacheSnapshot()
	return bytesBefore, countBefore, nil
}
