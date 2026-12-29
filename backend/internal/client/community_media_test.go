package client

import (
	"os"
	"path/filepath"
	"testing"

	"go.mau.fi/mautrix-meta/pkg/messagix/table"
)

func TestCommunityMediaRepair(t *testing.T) {
	const tid = 1234
	m := newTestManager(t)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.threads[tid] = &Thread{ID: tid, ThreadType: int64(table.COMMUNITY_GROUP), UnreadCount: 4}
	m.contacts[42] = "Sender"
	old := &Message{ThreadID: tid, ID: "blank", TimestampMs: 1000, SenderID: 42}
	next := &Message{ThreadID: tid, ID: "next", TimestampMs: 2000, SenderID: 42, Text: "next"}
	m.upsertMessageLocked(old, false)
	m.upsertMessageLocked(next, false)
	if gap, ref := communityRepairAnchor(m.messages[tid], 0); gap != old || ref != next {
		t.Fatal("expected newer reference")
	}
	if gap, _ := communityRepairAnchor(m.messages[tid], 1100); gap != nil {
		t.Fatal("too old")
	}
	if err := os.MkdirAll(m.mediaDir(), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.mediaDir(), mediaFileBase("fb-img-blank")+".jpg")
	if err := os.WriteFile(path, []byte{255, 216, 255}, 0600); err != nil {
		t.Fatal(err)
	}
	tbl := &table.LSTable{
		LSUpsertMessage:        []*table.LSUpsertMessage{{ThreadKey: tid, MessageId: "blank", TimestampMs: 1000, SenderId: 42}, {ThreadKey: tid, MessageId: "unrelated", TimestampMs: 999, SenderId: 42, Text: "unrelated"}},
		LSInsertBlobAttachment: []*table.LSInsertBlobAttachment{{ThreadKey: tid, MessageId: "blank", AttachmentType: table.AttachmentTypeImage, PreviewUrlLarge: "https://example.invalid/image.jpg", DescriptionText: "caption"}},
	}
	if !m.applyCommunityRepairLocked(tid, old.ID, tbl) || old.Text != "caption" || old.ImagePath != path {
		t.Fatalf("row not restored: %+v", old)
	}
	if len(m.messages[tid]) != 2 || m.threads[tid].UnreadCount != 4 || m.applyCommunityRepairLocked(tid, old.ID, tbl) {
		t.Fatal("repair was not idempotent")
	}
	for _, e := range m.events {
		if e.Notify {
			t.Fatal("historical row notified")
		}
	}
	old.Kind = "unsent"
	old.ImagePath = ""
	old.Text = ""
	if m.applyCommunityRepairLocked(tid, old.ID, tbl) {
		t.Fatal("restored unsent")
	}
}
func TestCommunityCaptionPriority(t *testing.T) {
	m := newTestManager(t)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.threads[1234] = &Thread{ID: 1234, ThreadType: int64(table.COMMUNITY_GROUP)}
	wm := &table.WrappedMessage{LSInsertMessage: &table.LSInsertMessage{ThreadKey: 1234, MessageId: "caption", Text: "original", TimestampMs: 100}, XMAAttachments: []*table.WrappedXMA{{LSInsertXmaAttachment: &table.LSInsertXmaAttachment{CaptionBodyText: "fallback"}}}}
	m.ingestWrappedMessageLocked(wm, true)
	if m.messages[1234][0].Text != "original" {
		t.Fatal("overrode original text")
	}
	wm.Text = ""
	wm.MessageId = "other"
	m.ingestWrappedMessageLocked(wm, true)
	if m.messages[1234][1].Text != "fallback" {
		t.Fatal("missing xma caption")
	}
}
