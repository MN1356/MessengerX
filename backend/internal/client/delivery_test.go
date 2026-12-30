package client

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/messagix"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

func TestEventsSinceRestartResync(t *testing.T) {
	mgr := newTestManager(t)
	mgr.mu.Lock()
	mgr.pushEventLocked(Event{Type: "thread_update", ThreadID: 1})
	mgr.pushEventLocked(Event{Type: "thread_update", ThreadID: 2})
	cur := mgr.seq
	mgr.mu.Unlock()

	evts, gotCur, ok := mgr.eventsSince(cur + 100)
	if !ok {
		t.Fatalf("expected ok=true when sinceSeq > cur")
	}
	if gotCur != cur {
		t.Fatalf("expected cur=%d, got %d", cur, gotCur)
	}
	if len(evts) != 3 {
		t.Fatalf("expected resync + 2 buffered events, got %d", len(evts))
	}
	if evts[0].Type != "resync" {
		t.Fatalf("expected first event type 'resync', got %q", evts[0].Type)
	}
	if evts[1].ThreadID != 1 || evts[2].ThreadID != 2 {
		t.Fatalf("unexpected buffered events: %+v", evts[1:])
	}
}

func TestEventsSinceOverflowResync(t *testing.T) {
	mgr := newTestManager(t)
	mgr.mu.Lock()
	for i := 0; i < maxBufferedEvents+10; i++ {
		mgr.pushEventLocked(Event{Type: "thread_update", ThreadID: int64(i + 1)})
	}
	cur := mgr.seq
	mgr.mu.Unlock()

	evts, gotCur, ok := mgr.eventsSince(2)
	if !ok {
		t.Fatalf("expected ok=true on overflow")
	}
	if gotCur != cur {
		t.Fatalf("expected cur=%d, got %d", cur, gotCur)
	}
	if len(evts) != maxBufferedEvents+1 {
		t.Fatalf("expected resync + %d events, got %d", maxBufferedEvents, len(evts))
	}
	if evts[0].Type != "resync" {
		t.Fatalf("expected leading resync event, got %q", evts[0].Type)
	}
	if evts[0].Seq != evts[1].Seq-1 {
		t.Fatalf("expected resync seq %d, got %d", evts[1].Seq-1, evts[0].Seq)
	}
}

func TestSyncChatRecoversRowsAfterEventBurst(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 991
	const count = maxBufferedEvents + 31
	m.mu.Lock()
	m.threads[tid] = &Thread{ID: tid, ThreadType: int64(table.GROUP_THREAD)}
	m.contacts[42] = "Group member"
	m.pushEventLocked(Event{Type: "status"})
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("msg-%04d", i)
		row := &table.LSInsertMessage{ThreadKey: tid, MessageId: id, TimestampMs: int64(1000 + i), SenderId: 42, Text: "fixture"}
		m.ingestTableDeliveryLocked(&table.LSTable{LSInsertMessage: []*table.LSInsertMessage{row}}, false, true)
		// Every tenth frame is replayed right after delivery.
		if i%10 == 0 {
			m.ingestTableDeliveryLocked(&table.LSTable{LSInsertMessage: []*table.LSInsertMessage{row}}, false, true)
		}
	}
	m.mu.Unlock()

	_, events := m.WaitEvents(t.Context(), 1, 0)
	if len(events) != maxBufferedEvents+1 || events[0].Type != "resync" {
		t.Fatal("slow poll did not receive a resync notice")
	}
	notified := make(map[string]bool)
	for _, event := range events[1:] {
		if event.Type == "message" && event.Notify {
			id := event.Message.ID
			if notified[id] {
				t.Fatalf("duplicate notification for %s", id)
			}
			notified[id] = true
		}
	}
	rows, _, err := m.Messages(t.Context(), tid)
	if err != nil || len(rows) != count {
		t.Fatalf("chat refetch returned %d of %d messages, error=%v", len(rows), count, err)
	}
	for i, row := range rows {
		if id := fmt.Sprintf("msg-%04d", i); row.ID != id {
			t.Fatalf("message %d: got %s, want %s", i, row.ID, id)
		}
	}
}

func TestOlderLightspeedHistoryCannotUndoEdit(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 991
	const id = "edited-id"
	m.mu.Lock()
	defer m.mu.Unlock()
	m.contacts[42] = "Peer"
	row := func(text string, edits int64) *table.LSTable {
		return &table.LSTable{LSUpsertMessage: []*table.LSUpsertMessage{{
			ThreadKey: tid, MessageId: id, TimestampMs: 1000, SenderId: 42, Text: text, EditCount: edits,
		}}}
	}
	m.ingestTableLocked(row("original", 0), true)
	m.ingestTableDeliveryLocked(&table.LSTable{LSEditMessage: []*table.LSEditMessage{
		{MessageID: id, Text: "second edit", EditCount: 2},
		{MessageID: id, Text: "first edit", EditCount: 1},
	}}, false, true)
	m.ingestTableLocked(row("original", 0), false)
	m.ingestTableLocked(row("first edit", 1), false)
	if len(m.messages[tid]) != 1 || m.messages[tid][0].Text != "second edit" {
		t.Fatal("history or out-of-order edit replaced the latest revision")
	}
	m.ingestTableLocked(row("new archive revision", 3), false)
	if m.messages[tid][0].Text != "new archive revision" {
		t.Fatal("a newer archive revision should replace the cached edit")
	}
	for _, event := range m.events {
		if event.Notify {
			t.Fatal("edits or history unexpectedly emitted a notification")
		}
	}
}

func TestOlderE2EEArchiveCannotUndoLiveEdit(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 992
	const id = "edited-e2ee"
	m.mu.Lock()
	defer m.mu.Unlock()
	original := Message{ThreadID: tid, ID: id, TimestampMs: 1000, Text: "original", SenderID: 42}
	m.upsertMessageLocked(&original, false)
	m.applyMessageEditLocked(tid, id, "new edit", 0, 3000, true)
	m.applyMessageEditLocked(tid, id, "late older edit", 0, 2000, true)
	m.upsertMessageLocked(&Message{ThreadID: tid, ID: id, TimestampMs: 1000, Text: "original"}, true)
	if m.messages[tid][0].Text != "new edit" {
		t.Fatal("older E2EE data undid the live edit")
	}
}

func TestDetachedLightspeedClientCannotSyncIntoNewSession(t *testing.T) {
	m := newTestManager(t)
	oldClient := &messagix.Client{}
	currentClient := messagix.NewClient(&cookies.Cookies{Platform: types.Facebook}, zerolog.Nop(), &messagix.Config{})
	t.Cleanup(func() {
		m.persistTimerMu.Lock()
		if m.persistTimer != nil {
			m.persistTimer.Stop()
		}
		m.persistTimerMu.Unlock()
	})
	m.mu.Lock()
	m.cli = currentClient
	m.connected = true
	m.contacts[42] = "Peer"
	m.mu.Unlock()
	row := func(id string) *table.LSTable {
		return &table.LSTable{LSInsertMessage: []*table.LSInsertMessage{{
			ThreadKey: 991, MessageId: id, TimestampMs: 1000, SenderId: 42, Text: "message",
		}}}
	}
	m.handleEvent(t.Context(), oldClient, row("stale"))
	m.handleEvent(t.Context(), oldClient, &messagix.PermanentErrorEvent{Err: httpclient.ErrCheckpointRequired})
	m.handleEvent(t.Context(), currentClient, row("current"))
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.connected || m.authBlocked || m.cli != currentClient || len(m.messages[991]) != 1 ||
		m.messages[991][0].ID != "current" {
		t.Fatal("late callback affected the new account's chat or connection")
	}
}

func TestUndecryptablePlaceholderAndRecovery(t *testing.T) {
	mgr := newTestManager(t)
	const fbKey int64 = 555
	const waKey int64 = 777
	mgr.mu.Lock()
	mgr.waThreadMap[fbKey] = waKey
	mgr.mu.Unlock()

	ts := time.Unix(1700000100, 0)
	undecEvt := &events.UndecryptableMessage{
		Info: waTypes.MessageInfo{
			MessageSource: waTypes.MessageSource{
				Chat:   waTypes.JID{User: "555", Server: waTypes.MessengerServer},
				Sender: waTypes.JID{User: "201", Server: waTypes.MessengerServer},
			},
			ID:        "mid-recover-1",
			Timestamp: ts,
		},
		IsUnavailable: true,
	}
	mgr.handleUndecryptableWAMessage(undecEvt)

	msgs := mgr.copyMessages(waKey)
	if len(msgs) != 1 {
		t.Fatalf("expected 1 placeholder message under mapped key %d, got %d", waKey, len(msgs))
	}
	if msgs[0].Text != "[Message could not be decrypted]" {
		t.Fatalf("unexpected placeholder text: %q", msgs[0].Text)
	}

	// Recover with real text message.
	mgr.mu.Lock()
	mgr.upsertMessageLocked(&Message{
		ID:          "mid-recover-1",
		ThreadID:    waKey,
		SenderID:    201,
		SenderName:  "Alice",
		Text:        "Recovered hello",
		TimestampMs: ts.UnixMilli(),
	}, true)
	mgr.mu.Unlock()

	msgs = mgr.copyMessages(waKey)
	if len(msgs) != 1 || msgs[0].Text != "Recovered hello" {
		t.Fatalf("expected placeholder replaced by recovered text, got %+v", msgs)
	}

	// Subsequent undecryptable event for the same ID must NOT overwrite decrypted message.
	mgr.handleUndecryptableWAMessage(undecEvt)
	msgs = mgr.copyMessages(waKey)
	if len(msgs) != 1 || msgs[0].Text != "Recovered hello" {
		t.Fatalf("expected decrypted message preserved, got %+v", msgs)
	}

	// Also verify media replacement clears undecryptable placeholder text.
	undecEvt2 := &events.UndecryptableMessage{
		Info: waTypes.MessageInfo{
			MessageSource: waTypes.MessageSource{
				Chat:   waTypes.JID{User: "777", Server: waTypes.MessengerServer},
				Sender: waTypes.JID{User: "201", Server: waTypes.MessengerServer},
			},
			ID:        "mid-recover-2",
			Timestamp: ts.Add(time.Second),
		},
	}
	mgr.handleUndecryptableWAMessage(undecEvt2)
	mgr.mu.Lock()
	mgr.upsertMessageLocked(&Message{
		ID:          "mid-recover-2",
		ThreadID:    waKey,
		SenderID:    201,
		SenderName:  "Alice",
		ImagePath:   "/tmp/recovered.jpg",
		TimestampMs: ts.Add(time.Second).UnixMilli(),
	}, true)
	mgr.mu.Unlock()

	msgs = mgr.copyMessages(waKey)
	if len(msgs) != 2 || msgs[1].ImagePath != "/tmp/recovered.jpg" || msgs[1].Text != "" {
		t.Fatalf("expected media recovery to replace placeholder text, got %+v", msgs)
	}
}

func TestMigrateThreadKeyDedupAndSort(t *testing.T) {
	mgr := newTestManager(t)
	mgr.mu.Lock()
	mgr.upsertMessageLocked(&Message{ID: "m1", ThreadID: 111, Text: "old", TimestampMs: 1000}, false)
	mgr.upsertMessageLocked(&Message{ID: "m2", ThreadID: 111, Text: "dup-from-fb", TimestampMs: 2000}, false)
	mgr.upsertMessageLocked(&Message{ID: "m3", ThreadID: 222, Text: "middle", TimestampMs: 1500}, false)
	mgr.upsertMessageLocked(&Message{ID: "m2", ThreadID: 222, Text: "dup-kept-wa", TimestampMs: 2000}, false)

	mgr.migrateThreadKeyLocked(111, 222)
	waMsgs := mgr.messages[222]
	_, hasFB := mgr.messages[111]
	_, hasFBSeen := mgr.msgSeen[111]
	_, m1Seen := mgr.msgSeen[222]["m1"]
	_, m2Seen := mgr.msgSeen[222]["m2"]
	_, m3Seen := mgr.msgSeen[222]["m3"]
	mgr.mu.Unlock()

	if hasFB || hasFBSeen {
		t.Fatalf("expected fbKey messages and msgSeen removed after migration")
	}
	if !m1Seen || !m2Seen || !m3Seen {
		t.Fatalf("expected all migrated IDs in waKey msgSeen")
	}
	if len(waMsgs) != 3 {
		t.Fatalf("expected 3 deduplicated messages, got %d", len(waMsgs))
	}
	if waMsgs[0].ID != "m1" || waMsgs[1].ID != "m3" || waMsgs[2].ID != "m2" {
		t.Fatalf("expected sorted order [m1 m3 m2], got [%s %s %s]", waMsgs[0].ID, waMsgs[1].ID, waMsgs[2].ID)
	}
	if waMsgs[2].Text != "dup-kept-wa" {
		t.Fatalf("expected existing waKey message kept on duplicate, got %q", waMsgs[2].Text)
	}
}

func TestBumpMessageValidation(t *testing.T) {
	mgr := newTestManager(t)
	if err := mgr.BumpMessage(context.Background(), 0, "m1"); !errors.Is(err, ErrBadInput) {
		t.Fatalf("expected ErrBadInput for zero threadID, got %v", err)
	}
	if err := mgr.BumpMessage(context.Background(), 123, ""); !errors.Is(err, ErrBadInput) {
		t.Fatalf("expected ErrBadInput for empty messageID, got %v", err)
	}
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.threads[123] = &Thread{ID: 123, Encrypted: false}
	mgr.mu.Unlock()
	if err := mgr.BumpMessage(context.Background(), 123, "m1"); !errors.Is(err, ErrBadInput) {
		t.Fatalf("expected ErrBadInput for non-E2EE thread, got %v", err)
	}
}

func TestFreshUndecryptableWAMessageNotifiesOnce(t *testing.T) {
	mgr := newTestManager(t)
	const waKey int64 = 888
	nowSec := time.Now().Truncate(time.Second)

	mgr.handleUndecryptableWAMessage(&events.UndecryptableMessage{
		Info: waTypes.MessageInfo{
			MessageSource: waTypes.MessageSource{
				Chat:   waTypes.JID{User: "888", Server: waTypes.MessengerServer},
				Sender: waTypes.JID{User: "201", Server: waTypes.MessengerServer},
			},
			ID:        "mid-fresh-undec",
			Timestamp: nowSec,
		},
	})
	// Self-sent undecryptable must never notify.
	mgr.handleUndecryptableWAMessage(&events.UndecryptableMessage{
		Info: waTypes.MessageInfo{
			MessageSource: waTypes.MessageSource{
				Chat:     waTypes.JID{User: "888", Server: waTypes.MessengerServer},
				Sender:   waTypes.JID{User: "1", Server: waTypes.MessengerServer},
				IsFromMe: true,
			},
			ID:        "mid-self-undec",
			Timestamp: nowSec.Add(time.Second),
		},
	})

	mgr.mu.RLock()
	defer mgr.mu.RUnlock()
	notifs := 0
	for _, ev := range mgr.events {
		if ev.Type == "message" && ev.Notify {
			if ev.Message == nil || ev.Message.ID != "mid-fresh-undec" {
				t.Fatalf("unexpected undecryptable notification: %+v", ev.Message)
			}
			notifs++
		}
	}
	if notifs != 1 {
		t.Fatalf("got %d notifications, want 1", notifs)
	}
	if th := mgr.threads[waKey]; th == nil || th.UnreadCount != 1 {
		t.Fatalf("expected unread_count=1 for fresh undecryptable message, got %+v", th)
	}
}
