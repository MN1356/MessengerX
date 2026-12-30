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

func TestLightspeedLiveResyncNotifiesNewGroupMessage(t *testing.T) {
	const tid = int64(1977661248979519)
	now := time.Now().UnixMilli()
	prevTS := now - (30 * time.Minute).Milliseconds()
	newTS := now - (15 * time.Second).Milliseconds()
	oldTS := now - (2 * time.Hour).Milliseconds()

	t.Run("notifies once for unseen unread group message newer than tail", func(t *testing.T) {
		m := newTestManager(t)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.threads[tid] = &Thread{ID: tid, ThreadType: int64(table.GROUP_THREAD), LastActivityMs: prevTS, SelfReadWatermarkMs: prevTS}
		m.contacts[1001736330] = "Group member"
		m.upsertMessageLocked(&Message{ID: "prev-msg", ThreadID: tid, TimestampMs: prevTS, Text: "older"}, false)

		resyncFrame := &table.LSTable{
			LSDeleteThenInsertThread: []*table.LSDeleteThenInsertThread{{
				ThreadKey:                    tid,
				ThreadType:                   table.GROUP_THREAD,
				LastActivityTimestampMs:      newTS,
				LastReadWatermarkTimestampMs: prevTS,
			}},
			LSUpsertMessage: []*table.LSUpsertMessage{{
				ThreadKey:   tid,
				MessageId:   "missed-group-msg",
				SenderId:    1001736330,
				TimestampMs: newTS,
				Text:        "hello group",
			}},
		}
		m.ingestLightspeedTableWithModeLocked(resyncFrame, false, false, false, true)
		// Replaying resync or opening the thread later must not duplicate notifications.
		m.ingestLightspeedTableWithModeLocked(resyncFrame, false, false, false, true)
		m.ingestTableDeliveryLocked(resyncFrame, false, true)

		notifs := 0
		for _, ev := range m.events {
			if ev.Type == "message" && ev.Notify {
				if ev.Message == nil || ev.Message.ID != "missed-group-msg" {
					t.Fatalf("unexpected notification message: %+v", ev.Message)
				}
				notifs++
			}
		}
		if notifs != 1 {
			t.Fatalf("got %d notifications, want 1", notifs)
		}
	})

	t.Run("suppresses self, already read, and stale uncached rows", func(t *testing.T) {
		m := newTestManager(t)
		m.mu.Lock()
		defer m.mu.Unlock()
		const readTID = int64(2001)
		const selfTID = int64(2002)
		const staleTID = int64(2003)
		const freshUncachedTID = int64(2004)
		m.threads[readTID] = &Thread{ID: readTID, ThreadType: int64(table.GROUP_THREAD), LastActivityMs: prevTS}
		m.upsertMessageLocked(&Message{ID: "r0", ThreadID: readTID, TimestampMs: prevTS}, false)
		m.threads[selfTID] = &Thread{ID: selfTID, ThreadType: int64(table.GROUP_THREAD), LastActivityMs: prevTS}
		m.upsertMessageLocked(&Message{ID: "s0", ThreadID: selfTID, TimestampMs: prevTS}, false)
		m.threads[staleTID] = &Thread{ID: staleTID, ThreadType: int64(table.GROUP_THREAD), LastActivityMs: oldTS}
		m.threads[freshUncachedTID] = &Thread{ID: freshUncachedTID, ThreadType: int64(table.GROUP_THREAD), LastActivityMs: newTS}

		frame := &table.LSTable{
			LSDeleteThenInsertThread: []*table.LSDeleteThenInsertThread{{
				ThreadKey:                    readTID,
				ThreadType:                   table.GROUP_THREAD,
				LastActivityTimestampMs:      newTS,
				LastReadWatermarkTimestampMs: newTS,
			}},
			LSUpsertMessage: []*table.LSUpsertMessage{
				{ThreadKey: readTID, MessageId: "already-read", SenderId: 42, TimestampMs: newTS, Text: "read elsewhere"},
				{ThreadKey: selfTID, MessageId: "from-self", SenderId: m.userID, TimestampMs: newTS, Text: "my own msg"},
				{ThreadKey: staleTID, MessageId: "stale-uncached", SenderId: 42, TimestampMs: oldTS, Text: "old"},
				{ThreadKey: freshUncachedTID, MessageId: "fresh-uncached", SenderId: 42, TimestampMs: newTS, Text: "brand new"},
			},
		}
		m.ingestLightspeedTableWithModeLocked(frame, false, false, false, true)
		var notified []string
		for _, ev := range m.events {
			if ev.Type == "message" && ev.Notify && ev.Message != nil {
				notified = append(notified, ev.Message.ID)
			}
		}
		if len(notified) != 1 || notified[0] != "fresh-uncached" {
			t.Fatalf("got notified=%v, want [fresh-uncached]", notified)
		}
	})
}

func TestLightspeedCursorResumeAnd1to1UpsertNotify(t *testing.T) {
	now := time.Now().UnixMilli()
	prevTS := now - (5 * time.Minute).Milliseconds()
	msg1TS := now - (20 * time.Second).Milliseconds()
	msg2TS := now - (10 * time.Second).Milliseconds()
	staleTS := now - (2 * time.Hour).Milliseconds()

	t.Run("cursorResume notifies once for 1to1 and group without duplicate on push replay", func(t *testing.T) {
		m := newTestManager(t)
		m.mu.Lock()
		defer m.mu.Unlock()
		const groupTID = int64(7001)
		const dmTID = int64(7002)
		const staleTID = int64(7003)
		m.threads[groupTID] = &Thread{ID: groupTID, ThreadType: int64(table.GROUP_THREAD), LastActivityMs: prevTS, SelfReadWatermarkMs: prevTS}
		m.upsertMessageLocked(&Message{ID: "g0", ThreadID: groupTID, TimestampMs: prevTS}, false)
		m.threads[dmTID] = &Thread{ID: dmTID, ThreadType: int64(table.ONE_TO_ONE), LastActivityMs: prevTS, SelfReadWatermarkMs: prevTS}
		m.upsertMessageLocked(&Message{ID: "d0", ThreadID: dmTID, TimestampMs: prevTS}, false)
		m.threads[staleTID] = &Thread{ID: staleTID, ThreadType: int64(table.ONE_TO_ONE), LastActivityMs: staleTS - 1000}
		m.upsertMessageLocked(&Message{ID: "s0", ThreadID: staleTID, TimestampMs: staleTS - 1000}, false)

		frame := &table.LSTable{
			LSUpsertMessage: []*table.LSUpsertMessage{
				{ThreadKey: groupTID, MessageId: "g1", SenderId: 42, TimestampMs: msg1TS, Text: "group during outage"},
				{ThreadKey: dmTID, MessageId: "d1", SenderId: 43, TimestampMs: msg2TS, Text: "dm during outage"},
				{ThreadKey: staleTID, MessageId: "s1", SenderId: 44, TimestampMs: staleTS, Text: "stale old msg"},
			},
		}
		// Socket reconnect cursor-resume passes catchup=true and liveResync=true.
		m.ingestLightspeedTableWithModeLocked(frame, false, false, true, true)
		// A subsequent live push replay must NOT fire a duplicate notification.
		m.ingestTableDeliveryLocked(frame, false, true)

		got := make(map[string]int)
		for _, ev := range m.events {
			if ev.Type == "message" && ev.Notify && ev.Message != nil {
				got[ev.Message.ID]++
			}
		}
		if got["g1"] != 1 || got["d1"] != 1 || got["s1"] != 0 || len(got) != 2 {
			t.Fatalf("got notifications=%v, want g1:1 d1:1 only", got)
		}
	})

	t.Run("1to1 LSUpsertMessage notifies brand-new thread and multi-message burst without UnreadCount", func(t *testing.T) {
		m := newTestManager(t)
		m.mu.Lock()
		defer m.mu.Unlock()
		const existingTID = int64(7101)
		const newTID = int64(7102)
		m.threads[existingTID] = &Thread{ID: existingTID, ThreadType: int64(table.ONE_TO_ONE), LastActivityMs: msg2TS, SelfReadWatermarkMs: prevTS, UnreadCount: 0}
		m.upsertMessageLocked(&Message{ID: "e0", ThreadID: existingTID, TimestampMs: prevTS}, false)

		frame := &table.LSTable{
			LSUpsertMessage: []*table.LSUpsertMessage{
				{ThreadKey: existingTID, MessageId: "burst-1", SenderId: 42, TimestampMs: msg1TS, Text: "first"},
				{ThreadKey: existingTID, MessageId: "burst-2", SenderId: 42, TimestampMs: msg2TS, Text: "second"},
				{ThreadKey: newTID, MessageId: "brand-new", SenderId: 45, TimestampMs: msg2TS, Text: "hello"},
			},
		}
		m.ingestTableDeliveryLocked(frame, false, true)

		got := make(map[string]int)
		for _, ev := range m.events {
			if ev.Type == "message" && ev.Notify && ev.Message != nil {
				got[ev.Message.ID]++
			}
		}
		if got["burst-1"] != 1 || got["burst-2"] != 1 || got["brand-new"] != 1 || len(got) != 3 {
			t.Fatalf("got notifications=%v, want burst-1:1 burst-2:1 brand-new:1", got)
		}
	})
}

func TestE2EESameSecondWatermarkDoesNotDropNotification(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 7201
	baseSec := int64(1700000000000)

	if messageReadByWatermark(baseSec, baseSec+850, true) {
		t.Fatal("same-second WA E2EE message should not be suppressed by sub-second LS watermark")
	}
	if !messageReadByWatermark(baseSec-1000, baseSec+850, true) {
		t.Fatal("earlier-second WA E2EE message must still be suppressed")
	}
	if !messageReadByWatermark(baseSec, baseSec, true) {
		t.Fatal("exact-second MarkRead watermark must still suppress")
	}
	if !messageReadByWatermark(baseSec, baseSec+850, false) {
		t.Fatal("non-E2EE millisecond timestamp must use exact <= comparison")
	}

	m.mu.Lock()
	m.threads[tid] = &Thread{ID: tid, Encrypted: true, SelfReadWatermarkMs: baseSec + 850}
	m.pushEventLocked(Event{
		Type:     "message",
		ThreadID: tid,
		Message:  &Message{ID: "wa-same-sec", ThreadID: tid, TimestampMs: baseSec},
		Notify:   true,
	})
	seq := m.seq
	m.mu.Unlock()

	if !m.ClaimMessageNotification(seq, tid, "wa-same-sec") {
		t.Fatal("expected ClaimMessageNotification to allow same-second E2EE reply")
	}
}
