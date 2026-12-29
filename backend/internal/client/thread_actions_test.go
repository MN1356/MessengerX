package client

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"messenger-bb10/backend/internal/logbuf"
	"messenger-bb10/backend/internal/store"
)

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	prevAllow := allowPrivateMediaForTest.Swap(true)
	t.Cleanup(func() { allowPrivateMediaForTest.Store(prevAllow) })
	st := store.New(t.TempDir())
	mgr := NewManager(st, zerolog.Nop(), logbuf.New(64))
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 100
	mgr.userName = "Self User"
	mgr.mu.Unlock()
	return mgr
}

func TestIngestReceiptsPinnedAndRequests(t *testing.T) {
	mgr := newTestManager(t)

	tbl := &table.LSTable{
		LSDeleteThenInsertThread: []*table.LSDeleteThenInsertThread{{
			ThreadKey:               200,
			ThreadName:              "Group Chat",
			ThreadType:              table.GROUP_THREAD,
			FolderName:              "pending",
			MuteExpireTimeMs:        -1,
			LastActivityTimestampMs: 5000,
		}},
		LSAddParticipantIdToGroupThread: []*table.LSAddParticipantIdToGroupThread{
			{ThreadKey: 200, ContactId: 201, IsAdmin: true, Nickname: "Alice Nick", ReadWatermarkTimestampMs: 4200, DeliveredWatermarkTimestampMs: 4500},
			{ThreadKey: 200, ContactId: 202, IsAdmin: false, ReadWatermarkTimestampMs: 3900},
		},
		LSDeleteThenInsertMessageRequest: []*table.LSDeleteThenInsertMessageRequest{{
			ThreadKey:            200,
			MessageRequestStatus: 1,
		}},
		LSInsertMessage: []*table.LSInsertMessage{{
			ThreadKey:   200,
			MessageId:   "msg_pin_1",
			SenderId:    201,
			Text:        "Important meeting at 5pm",
			TimestampMs: 4100,
		}},
		LSSetPinnedMessage: []*table.LSSetPinnedMessage{{
			ThreadKey: 200,
			MessageId: "msg_pin_1",
		}},
		LSUpdateReadReceipt: []*table.LSUpdateReadReceipt{{
			ThreadKey:                200,
			ContactId:                201,
			ReadWatermarkTimestampMs: 4900,
		}},
		LSUpdateDeliveryReceipt: []*table.LSUpdateDeliveryReceipt{{
			ThreadKey:                     200,
			ContactId:                     202,
			DeliveredWatermarkTimestampMs: 5000,
		}},
	}

	mgr.mu.Lock()
	mgr.ingestTableLocked(tbl, false)
	th := mgr.threads[200]
	mgr.mu.Unlock()

	if th == nil {
		t.Fatal("expected thread 200 to exist")
	}
	if th.Folder != "pending" {
		t.Fatalf("Folder = %q, want pending", th.Folder)
	}
	if th.MuteExpireMs != -1 {
		t.Fatalf("MuteExpireMs = %d, want -1", th.MuteExpireMs)
	}
	if th.PinnedMessageID != "msg_pin_1" || th.PinnedMessageText != "Important meeting at 5pm" {
		t.Fatalf("unexpected pinned message: id=%q text=%q", th.PinnedMessageID, th.PinnedMessageText)
	}
	if th.ReadWatermarkMs != 4900 {
		t.Fatalf("ReadWatermarkMs = %d, want 4900", th.ReadWatermarkMs)
	}
	if th.DeliveredWatermarkMs != 5000 {
		t.Fatalf("DeliveredWatermarkMs = %d, want 5000", th.DeliveredWatermarkMs)
	}

	parts, err := mgr.GetThreadParticipants(200)
	if err != nil {
		t.Fatalf("GetThreadParticipants: %v", err)
	}
	if len(parts) < 2 || !parts[0].IsAdmin || parts[0].ID != 201 {
		t.Fatalf("unexpected participants ordering/admin: %+v", parts)
	}

	mgr.mu.Lock()
	mgr.ingestTableLocked(&table.LSTable{
		LSMoveThreadToInboxAndUpdateParent: []*table.LSMoveThreadToInboxAndUpdateParent{{ThreadKey: 200}},
		LSClearPinnedMessages:              []*table.LSClearPinnedMessages{{ThreadKey: 200}},
	}, false)
	mgr.mu.Unlock()

	if th.Folder != "inbox" || th.PinnedMessageID != "" {
		t.Fatalf("expected inbox and cleared pin, got folder=%q pin=%q", th.Folder, th.PinnedMessageID)
	}
}

func TestDeleteMessageForMeDeleteThreadAndCache(t *testing.T) {
	mgr := newTestManager(t)
	mgr.mu.Lock()
	mgr.threads[300] = &Thread{ID: 300, Name: "Bob", Snippet: "second"}
	mgr.messages[300] = []*Message{
		{ID: "m1", ThreadID: 300, Text: "first", TimestampMs: 100},
		{ID: "m2", ThreadID: 300, Text: "second", TimestampMs: 200},
	}
	mgr.msgSeen[300] = map[string]struct{}{"m1": {}, "m2": {}}
	mgr.mu.Unlock()

	if err := mgr.DeleteMessageForMe(context.Background(), 300, "m2"); err != nil {
		t.Fatalf("DeleteMessageForMe: %v", err)
	}
	mgr.mu.RLock()
	if len(mgr.messages[300]) != 1 || mgr.threads[300].Snippet != "first" {
		t.Fatalf("unexpected state after DeleteMessageForMe: msgs=%d snippet=%q", len(mgr.messages[300]), mgr.threads[300].Snippet)
	}
	mgr.mu.RUnlock()

	if err := os.MkdirAll(mgr.mediaDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mgr.mediaDir(), "sample.jpg"), []byte("123456"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, c := mgr.CacheStats()
	if b != 6 || c != 1 {
		t.Fatalf("CacheStats = (%d, %d), want (6, 1)", b, c)
	}
	fb, fc, err := mgr.ClearMediaCache()
	if err != nil || fb != 6 || fc != 1 {
		t.Fatalf("ClearMediaCache = (%d, %d, %v), want (6, 1, nil)", fb, fc, err)
	}
	b2, c2 := mgr.CacheStats()
	if b2 != 0 || c2 != 0 {
		t.Fatalf("expected empty cache after clear, got (%d, %d)", b2, c2)
	}

	if err := mgr.DeleteThread(context.Background(), 300); err != nil {
		t.Fatalf("DeleteThread: %v", err)
	}
	mgr.mu.RLock()
	if mgr.threads[300] != nil {
		t.Fatal("expected thread 300 removed")
	}
	mgr.mu.RUnlock()
	time.Sleep(20 * time.Millisecond)
	mgr.persistMu.Lock()
	mgr.persistMu.Unlock()
}

func TestThreadExtrasSync(t *testing.T) {
	mgr := newTestManager(t)
	mgr.mu.Lock()
	mgr.ingestTableLocked(&table.LSTable{
		LSDeleteThenInsertThread: []*table.LSDeleteThenInsertThread{{
			ThreadKey:               400,
			ThreadName:              "Alice",
			ThreadType:              table.ONE_TO_ONE,
			LastActivityTimestampMs: 7000,
			CustomEmoji:             "🔥",
			ThemeFbid:               12345,
			DisappearingSettingTtl:  86400,
			ThreadInviteLink:        "https://m.me/j/abc",
		}},
	}, false)
	th := mgr.threads[400]
	if th == nil {
		mgr.mu.Unlock()
		t.Fatal("expected thread 400")
	}
	if th.CustomEmoji != "🔥" || th.ThemeFbid != 12345 || th.DisappearingTtl != 86400 || th.InviteLink != "https://m.me/j/abc" {
		mgr.mu.Unlock()
		t.Fatalf("unexpected thread extras: %+v", th)
	}
	mgr.ingestTableLocked(&table.LSTable{
		LSUpdateOrInsertThread: []*table.LSUpdateOrInsertThread{{
			ThreadKey:               400,
			LastActivityTimestampMs: 7100,
		}},
		LSUpdateThreadInviteLinksInfo: []*table.LSUpdateThreadInviteLinksInfo{{
			ThreadKey:        400,
			ThreadInviteLink: "https://m.me/j/xyz",
		}},
	}, false)
	if th.CustomEmoji != "🔥" || th.InviteLink != "https://m.me/j/xyz" {
		mgr.mu.Unlock()
		t.Fatalf("expected preserved CustomEmoji and updated InviteLink, got %+v", th)
	}
	mgr.mu.Unlock()
}

func TestRecentCallsOrdering(t *testing.T) {
	mgr := newTestManager(t)
	mgr.mu.Lock()
	mgr.threads[501] = &Thread{ID: 501, Name: "Alice", Encrypted: true}
	mgr.threads[502] = &Thread{ID: 502, Name: "Bob"}
	mgr.messages[501] = []*Message{
		{ID: "c1", ThreadID: 501, Kind: "call", CallType: "voice", CallMissed: true, Text: "Missed voice call", TimestampMs: 1000},
		{ID: "t1", ThreadID: 501, Kind: "text", Text: "hello", TimestampMs: 2000},
	}
	mgr.messages[502] = []*Message{
		{ID: "c2", ThreadID: 502, Kind: "call", CallType: "video", IsSelf: true, Text: "Video call", TimestampMs: 3000},
	}
	mgr.mu.Unlock()

	calls := mgr.RecentCalls(10)
	if len(calls) != 2 {
		t.Fatalf("expected 2 calls, got %d", len(calls))
	}
	if calls[0].ID != "c2" || calls[0].ThreadName != "Bob" || calls[1].ID != "c1" || !calls[1].CallMissed || !calls[1].Encrypted {
		t.Fatalf("unexpected calls result: %+v", calls)
	}
}

func TestPhase1ThreadActionsAndReadReceipts(t *testing.T) {
	mgr := newTestManager(t)
	t.Cleanup(func() {
		time.Sleep(20 * time.Millisecond)
		mgr.persistMu.Lock()
		mgr.persistMu.Unlock()
	})
	mgr.mu.Lock()
	mgr.threads[600] = &Thread{ID: 600, Name: "Group", ThreadType: int64(table.GROUP_THREAD), Folder: "inbox", LastActivityMs: 9000}
	mgr.messages[600] = []*Message{
		{ID: "mid.p1", ThreadID: 600, SenderID: 201, SenderName: "Alice", Text: "Important note", TimestampMs: 9000},
	}
	mgr.mu.Unlock()

	if err := mgr.SetNickname(t.Context(), 600, 201, "Ali"); err != nil {
		t.Fatalf("SetNickname: %v", err)
	}
	if err := mgr.SetQuickEmoji(t.Context(), 600, "🚀"); err != nil {
		t.Fatalf("SetQuickEmoji: %v", err)
	}
	if err := mgr.SetPinnedMessage(t.Context(), 600, "mid.p1", true); err != nil {
		t.Fatalf("SetPinnedMessage(true): %v", err)
	}
	if err := mgr.SetDisappearing(t.Context(), 600, 86400); err != nil {
		t.Fatalf("SetDisappearing: %v", err)
	}
	if err := mgr.MarkUnread(t.Context(), 600); err != nil {
		t.Fatalf("MarkUnread: %v", err)
	}
	mgr.mu.RLock()
	th := mgr.threads[600]
	nick := mgr.threadNicknames[600][201]
	mgr.mu.RUnlock()
	if nick != "Ali" || th.CustomEmoji != "🚀" || th.PinnedMessageID != "mid.p1" || th.PinnedMessageText != "Important note" || th.DisappearingTtl != 86400 || th.UnreadCount != 1 {
		t.Fatalf("unexpected thread state after updates: nick=%q th=%+v", nick, th)
	}
	mgr.mu.Lock()
	mgr.threads[601] = &Thread{ID: 601, Name: "Bob", ThreadType: int64(table.ONE_TO_ONE), Folder: "inbox", LastActivityMs: 9100}
	mgr.mu.Unlock()
	if err := mgr.SetNickname(t.Context(), 601, 601, "Bobby"); err != nil {
		t.Fatalf("SetNickname(1:1): %v", err)
	}
	threads, err := mgr.Threads()
	if err != nil {
		t.Fatalf("Threads: %v", err)
	}
	var gotPeerNick string
	for _, item := range threads {
		if item.ID == 601 {
			gotPeerNick = item.PeerNickname
		}
	}
	if gotPeerNick != "Bobby" {
		t.Fatalf("expected PeerNickname=%q on 1:1 thread, got %q", "Bobby", gotPeerNick)
	}

	mgr.SetReadReceipts(false)
	if mgr.ReadReceiptsEnabled() {
		t.Fatal("expected ReadReceiptsEnabled() == false")
	}
	if err := mgr.MarkRead(t.Context(), 600); err != nil {
		t.Fatalf("MarkRead with receipts off: %v", err)
	}
	if err := mgr.RestrictThread(t.Context(), 600, true); err != nil {
		t.Fatalf("RestrictThread(true): %v", err)
	}
	mgr.mu.RLock()
	unreadAfter := mgr.threads[600].UnreadCount
	folderAfter := mgr.threads[600].Folder
	muteAfter := mgr.threads[600].MuteExpireMs
	mgr.mu.RUnlock()
	if unreadAfter != 0 || folderAfter != "archived" || muteAfter != -1 {
		t.Fatalf("unexpected unread/restrict state: unread=%d folder=%q mute=%d", unreadAfter, folderAfter, muteAfter)
	}
}

func TestPhase3ThreadDetailsIngestion(t *testing.T) {
	mgr := newTestManager(t)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.ingestTableLocked(&table.LSTable{
		LSDeleteThenInsertThread: []*table.LSDeleteThenInsertThread{{
			ThreadKey:                700,
			ThreadName:               "Announcements",
			ThreadType:               table.COMMUNITY_BROADCAST_JOINED_THREAD,
			ThreadDescription:        "Official updates channel",
			MemberCount:              42,
			PendingJoinRequestsCount: 3,
			ThreadInviteLink:         "https://m.me/j/comm700",
			LastActivityTimestampMs:  9500,
		}},
	}, false)
	mgr.mu.Unlock()

	th, err := mgr.RefreshThreadInfo(t.Context(), 700)
	if err != nil {
		t.Fatalf("RefreshThreadInfo failed: %v", err)
	}
	if th.Description != "Official updates channel" || th.MemberCount != 42 || th.PendingJoinRequestsCount != 3 || th.InviteLink != "https://m.me/j/comm700" {
		t.Fatalf("unexpected refreshed community thread: %+v", th)
	}
}
