package client

import (
	"testing"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/table"
)

func TestLightspeedDelayedGroupNotifications(t *testing.T) {
	const tid = int64(6123)
	now := time.Now().UnixMilli()
	delayed := now - (103 * time.Second).Milliseconds()
	tests := []struct {
		name        string
		push        bool
		initial     bool
		olderRange  bool
		browse      bool
		selfRead    bool
		priorRead   bool
		mixedRange  bool
		targetOlder bool
		sameTime    bool
		empty       bool
		prefill     string
		evicted     bool
		insert      bool
		want        int
	}{
		{name: "unread count has not arrived", push: true, want: 1},
		{name: "direct history response"},
		{name: "startup snapshot", push: true, initial: true},
		{name: "older range delivered over socket", push: true, olderRange: true},
		{name: "active history browse", push: true, browse: true},
		{name: "read on another device", push: true, selfRead: true},
		{name: "read on another device in previous frame", push: true, priorRead: true},
		{name: "history and fresh delivery in the same frame", push: true, mixedRange: true, want: 1},
		{name: "older than cached tail", push: true, targetOlder: true, want: 1},
		{name: "distinct ID at same timestamp", push: true, sameTime: true, want: 1},
		{name: "no cached rows yet", push: true, empty: true, want: 1},
		{name: "forward sync before push", push: true, prefill: "catchup", want: 1},
		{name: "history before push", push: true, prefill: "history"},
		{name: "replayed insert older than evicted cache boundary", push: true, targetOlder: true, insert: true, evicted: true},
		{name: "history response containing insert", insert: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestManager(t)
			m.mu.Lock()
			defer m.mu.Unlock()
			m.threads[tid] = &Thread{ID: tid, ThreadType: int64(table.GROUP_THREAD), LastActivityMs: now}
			m.contacts[42] = "Group member"
			previous := delayed - 1
			if tt.targetOlder {
				previous = delayed + 1
			}
			if tt.sameTime {
				previous = delayed
			}
			if !tt.empty {
				m.upsertMessageLocked(&Message{ID: "previous", ThreadID: tid, TimestampMs: previous, Text: "previous"}, false)
			}
			if tt.evicted {
				m.threads[tid].EvictedMessageThroughMs = delayed
			}
			if tt.browse {
				m.historyFetch = map[int64]*historyPage{
					tid: {before: now, items: make(map[string]Message)},
				}
			}
			frame := &table.LSTable{
				LSUpsertMessage: []*table.LSUpsertMessage{{ThreadKey: tid, MessageId: "delayed", SenderId: 42, TimestampMs: delayed, Text: "new group message"}},
				LSInsertNewMessageRange: []*table.LSInsertNewMessageRange{
					{ThreadKey: tid, MinTimestampMs: delayed, MaxTimestampMs: delayed, HasMoreAfter: tt.olderRange},
				},
				LSUpdateReadReceipt: []*table.LSUpdateReadReceipt{
					{ThreadKey: tid, ContactId: 42, ReadWatermarkTimestampMs: now},
				},
			}
			if tt.insert {
				frame.LSInsertMessage = []*table.LSInsertMessage{frame.LSUpsertMessage[0].ToInsert()}
				frame.LSUpsertMessage = nil
			}
			if tt.selfRead {
				frame.LSMarkThreadReadV2 = []*table.LSMarkThreadReadV2{{ThreadKey: tid, LastReadWatermarkTimestampMs: delayed}}
			}
			if tt.priorRead {
				m.ingestTableLocked(&table.LSTable{
					LSUpdateReadReceipt: []*table.LSUpdateReadReceipt{{ThreadKey: tid, ContactId: m.userID, ReadWatermarkTimestampMs: delayed}},
				}, false)
			}
			if tt.mixedRange {
				older := delayed - 50
				frame.LSInsertMessage = []*table.LSInsertMessage{{ThreadKey: tid, MessageId: "older", SenderId: 42, TimestampMs: older, Text: "old history"}}
				frame.LSInsertNewMessageRange = append(frame.LSInsertNewMessageRange,
					&table.LSInsertNewMessageRange{ThreadKey: tid, MinTimestampMs: older, MaxTimestampMs: older, HasMoreAfter: true})
			}
			if tt.prefill != "" {
				m.ingestLightspeedTableLocked(frame, false, false, tt.prefill == "catchup")
				for _, event := range m.events {
					if event.Notify {
						t.Fatal("sync without push emitted a notification")
					}
				}
			}
			m.ingestTableDeliveryLocked(frame, tt.initial, tt.push)
			m.ingestTableDeliveryLocked(frame, tt.initial, tt.push)
			got := 0
			for _, event := range m.events {
				if event.Type == "message" && event.Notify {
					if event.Message == nil || event.Message.ID != "delayed" {
						t.Fatal("notification for the wrong message")
					}
					got++
				}
			}
			if got != tt.want {
				t.Fatalf("got %d notifications after receiving the frame twice, want %d", got, tt.want)
			}
			if _, saved := m.msgSeen[tid]["delayed"]; !saved {
				t.Fatal("message was not saved to the thread")
			}
		})
	}
}

func TestClaimMessageNotificationOnlyOnceAcrossConsumers(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 6123
	msg := &Message{ID: "new", ThreadID: tid, TimestampMs: 100}
	m.mu.Lock()
	m.pushEventLocked(Event{Type: "message", ThreadID: tid, Message: msg})
	m.pushEventLocked(Event{Type: "message", ThreadID: tid, Message: msg, Notify: true})
	m.mu.Unlock()
	seq, events := m.WaitEvents(t.Context(), 0, time.Second)
	if len(events) != 2 || seq != 2 {
		t.Fatalf("unexpected first poll: seq=%d len=%d", seq, len(events))
	}
	if m.ClaimMessageNotification(events[0].Seq, tid, msg.ID) || m.ClaimMessageNotification(seq, tid, "other") {
		t.Fatal("history or a mismatched message could be claimed")
	}
	claimed := make(chan bool, 2)
	for i := 0; i < 2; i++ {
		go func() { claimed <- m.ClaimMessageNotification(seq, tid, msg.ID) }()
	}
	if first, second := <-claimed, <-claimed; first == second {
		t.Fatal("only one consumer should get the notification")
	}
}
