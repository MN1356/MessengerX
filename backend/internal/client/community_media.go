package client

import (
	"context"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
)

func missingCommunityMedia(msg *Message) bool {
	return msg != nil && msg.ID != "" && msg.TimestampMs > 0 && msg.Kind == "" && msg.FileName == "" && msg.FilePath == "" && msg.ImagePath == "" && msg.LinkURL == "" && msg.LinkTitle == "" && msg.LinkImagePath == "" && msg.PollID == 0 && (strings.TrimSpace(msg.Text) == "" || msg.Text == "[image]" || msg.Text == "[attachment]")
}

// Anchor just after the missing row: FetchMessages excludes its reference.
func communityRepairAnchor(list []*Message, since int64) (missing, anchor *Message) {
	for i := len(list) - 1; i >= 0; i-- {
		msg := list[i]
		if msg == nil {
			continue
		}
		if msg.TimestampMs < since {
			break
		}
		if missingCommunityMedia(msg) {
			return msg, anchor
		}
		if msg.ID != "" && msg.TimestampMs > 0 {
			anchor = msg
		}
	}
	return nil, nil
}

// Repair one gap per refresh. On connect only consider the newest recent gap;
// opening a chat can repair older rows without resetting its history cursor.
func (m *Manager) repairCommunityMedia(tid int64) {
	m.mu.Lock()
	if !m.loggedIn || !m.connected || m.cli == nil {
		m.mu.Unlock()
		return
	}
	var missing, anchor *Message
	var since int64
	if tid == 0 {
		since = time.Now().Add(-48 * time.Hour).UnixMilli()
	}
	for id, th := range m.threads {
		if (tid != 0 && id != tid) || th == nil || th.Encrypted || th.ThreadType != int64(table.COMMUNITY_GROUP) || m.historyFetch[id] != nil {
			continue
		}
		row, next := communityRepairAnchor(m.messages[id], since)
		if row != nil && (missing == nil || row.TimestampMs > missing.TimestampMs) {
			missing, anchor = row, next
		}
	}
	if missing == nil || time.Since(m.lastCommunityRepair[missing.ThreadID]) < time.Minute {
		m.mu.Unlock()
		return
	}
	tid = missing.ThreadID
	if m.lastCommunityRepair == nil {
		m.lastCommunityRepair = make(map[int64]time.Time)
	}
	m.lastCommunityRepair[tid] = time.Now()
	cli, gen, id := m.cli, m.sessionGen, missing.ID
	task := &socket.FetchMessagesTask{ThreadKey: tid, Direction: 0, ReferenceTimestampMs: missing.TimestampMs + 1, SyncGroup: 1}
	if anchor != nil {
		task.ReferenceTimestampMs = anchor.TimestampMs
		task.ReferenceMessageId = anchor.ID
	}
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), fetchMessagesWait)
	defer cancel()
	task.Cursor = cli.GetCursor(1)
	if SyncTraceEnabled() {
		m.logger.Info().Str("ref", syncRef(id)).Bool("anchor", anchor != nil).Msg("[SYNC_TRACE] community repair start")
	}
	tbl, err := cli.ExecuteTasks(ctx, task)
	if err != nil || tbl == nil {
		if SyncTraceEnabled() {
			m.logger.Warn().Str("ref", syncRef(id)).Type("error_type", err).Msg("[SYNC_TRACE] community repair unavailable")
		}
		return
	}
	m.mu.Lock()
	if !m.loggedIn || m.cli != cli || m.sessionGen != gen {
		m.mu.Unlock()
		return
	}
	matched := m.applyCommunityRepairLocked(tid, id, tbl)
	m.mu.Unlock()
	if SyncTraceEnabled() {
		m.logger.Info().Str("ref", syncRef(id)).Bool("matched", matched).Int("upserts", len(tbl.LSUpsertMessage)).Int("inserts", len(tbl.LSInsertMessage)).Int("replace", len(tbl.LSDeleteThenInsertMessage)).Msg("[SYNC_TRACE] community repair response")
	}
	if matched {
		m.schedulePersistCacheSnapshot()
	}
}

func (m *Manager) applyCommunityRepairLocked(tid int64, id string, tbl *table.LSTable) bool {
	if _, ok := m.msgSeen[tid][id]; !ok {
		return false
	}
	var target *Message
	for _, row := range m.messages[tid] {
		if row.ID == id {
			target = row
			break
		}
	}
	if !missingCommunityMedia(target) {
		return false
	}
	pages, rows := tbl.WrapMessages()
	if page := pages[tid]; page != nil {
		rows = append(rows, page.Messages...)
	}
	found := false
	for _, wm := range rows {
		if wm == nil || wm.LSInsertMessage == nil || wm.ThreadKey != tid || wm.MessageId != id {
			continue
		}
		if SyncTraceEnabled() {
			ev := m.logger.Info().Str("ref", syncRef(id)).Int("text_len", len(wm.Text)).Int("blobs", len(wm.BlobAttachments)).Int("attachments", len(wm.Attachments)).Int("xmas", len(wm.XMAAttachments))
			for _, a := range wm.BlobAttachments {
				ev.Int("description_len", len(a.DescriptionText)).Bool("preview", a.PreviewUrl != "").Int64("attachment_type", int64(a.AttachmentType))
				break
			}
			for _, a := range wm.XMAAttachments {
				ev.Int("caption_len", len(a.CaptionBodyText)).Int("body_len", len(a.BodyText))
				break
			}
			ev.Msg("[SYNC_TRACE] community repair fields")
		}
		m.ingestWrappedMessageLocked(wm, false)
		found = true
	}
	return found
}

func communityPhotoCaption(wm *table.WrappedMessage) string {
	for _, x := range wm.XMAAttachments {
		if x == nil || x.LSInsertXmaAttachment == nil {
			continue
		}
		if x.CaptionBodyText != "" {
			return strings.TrimSpace(x.CaptionBodyText)
		}
		if x.AttachmentType == table.AttachmentTypeImage && x.ActionUrl == "" {
			if v := firstNonEmpty(x.BodyText, x.DescriptionText); v != "" {
				return v
			}
		}
	}
	for _, a := range wm.Attachments {
		if a.AttachmentType == table.AttachmentTypeImage || strings.HasPrefix(a.AttachmentMimeType, "image/") {
			if v := firstNonEmpty(a.BodyText, a.DescriptionText); v != "" {
				return v
			}
		}
	}
	for _, b := range wm.BlobAttachments {
		if b.AttachmentType == table.AttachmentTypeImage || strings.HasPrefix(b.AttachmentMimeType, "image/") {
			if v := strings.TrimSpace(b.DescriptionText); v != "" {
				return v
			}
		}
	}
	return ""
}
