package client

import (
	"context"
	"errors"
	"testing"
	"time"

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
