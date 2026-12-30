package messagix

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
)

func TestSyncManagerResyncCooldown(t *testing.T) {
	sm := &SyncManager{}
	now := time.Now()

	if !sm.canStartResync(1, now) {
		t.Fatal("expected first resync to be allowed")
	}
	// In-flight dedup blocks concurrent resync even after cooldown.
	if sm.canStartResync(1, now.Add(liveResyncCooldown+time.Second)) {
		t.Fatal("expected concurrent in-flight resync to be blocked")
	}
	sm.finishResync(1)

	// Cooldown blocks immediate retry after completion.
	if sm.canStartResync(1, now.Add(liveResyncCooldown-time.Second)) {
		t.Fatal("expected resync inside cooldown window to be blocked")
	}
	// After cooldown elapses, resync is allowed again.
	if !sm.canStartResync(1, now.Add(liveResyncCooldown)) {
		t.Fatal("expected resync after cooldown window to be allowed")
	}
	sm.finishResync(1)
}

func TestSocketResumeDispatchesMessageRowsWithoutTransaction(t *testing.T) {
	c := &Client{}
	sm := &SyncManager{client: c}
	frame := &table.LSTable{
		LSUpsertMessage: []*table.LSUpsertMessage{{MessageId: "first-missed-message"}},
	}
	dispatches := 0
	c.SetEventHandler(func(ctx context.Context, evt any) {
		dispatches++
		if evt != frame || !IsLightspeedCursorResume(ctx) || IsUnsolicitedLightspeed(ctx) {
			t.Fatal("missing server rows or incorrect delivery source")
		}
	})
	sm.dispatchSocketSyncTable(t.Context(), &table.LSTable{}, true)
	sm.dispatchSocketSyncTable(t.Context(), frame, true)
	if dispatches != 1 {
		t.Fatalf("got %d dispatches, want one message-bearing frame", dispatches)
	}
}

func TestSyncManagerConcurrentStoreAccess(t *testing.T) {
	c := &Client{}
	sm := c.newSyncManager()
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				cur := fmt.Sprintf("cur-%d-%d", id, i)
				_ = sm.SyncTransactions([]*table.LSExecuteFirstBlockForSyncTransactionV4{{
					DatabaseID:     1,
					NextCursor:     cur,
					SendSyncParams: i%2 == 0,
					SyncChannel:    int64(socket.MailBox),
					CurrentSeqID:   int64(i),
				}})
				_ = sm.GetCursor(1)
				_ = sm.UpdateDatabaseSyncParams([]*socket.QueryMetadata{{
					DatabaseID:        1,
					LastAppliedCursor: &cur,
					SendSyncParams:    false,
					SyncChannel:       socket.MailBox,
				}})
				_ = sm.updateThreadRanges([]*table.LSUpsertSyncGroupThreadsRange{{
					SyncGroup:                  1,
					HasMoreBefore:              true,
					MinLastActivityTimestampMS: int64(i),
					MinThreadKey:               int64(id),
				}})
				_ = sm.getSyncGroupKeyStore(1)
			}
		}(g)
	}
	wg.Wait()
}

func TestIsEmptyMailboxSequenceStub(t *testing.T) {
	advancedBlock := &table.LSExecuteFirstBlockForSyncTransactionV4{
		DatabaseID:    1,
		CurrentCursor: "cur-1",
		NextCursor:    "cur-2",
	}
	stub := &table.LSTable{
		LSExecuteFirstBlockForSyncTransactionV4: []*table.LSExecuteFirstBlockForSyncTransactionV4{advancedBlock},
		LSUpsertSequenceId:                      []*table.LSUpsertSequenceID{{LastAppliedMailboxSequenceId: 2014594}},
		LSDisableSyncForSyncGroup:               []*table.LSDisableSyncForSyncGroup{{SyncGroup: 10}},
	}
	if !isEmptyMailboxSequenceStub(stub) {
		t.Fatal("expected db=1 advanced sequence-only stub with disable_sg=[10] to match")
	}

	notAdvanced := &table.LSTable{
		LSExecuteFirstBlockForSyncTransactionV4: []*table.LSExecuteFirstBlockForSyncTransactionV4{{
			DatabaseID:    1,
			CurrentCursor: "cur-1",
			NextCursor:    "cur-1",
		}},
		LSUpsertSequenceId: []*table.LSUpsertSequenceID{{LastAppliedMailboxSequenceId: 2014594}},
	}
	if isEmptyMailboxSequenceStub(notAdvanced) {
		t.Fatal("non-advancing cursor must not match")
	}

	withMessage := &table.LSTable{
		LSExecuteFirstBlockForSyncTransactionV4: []*table.LSExecuteFirstBlockForSyncTransactionV4{advancedBlock},
		LSUpsertSequenceId:                      []*table.LSUpsertSequenceID{{LastAppliedMailboxSequenceId: 2014595}},
		LSInsertMessage:                         []*table.LSInsertMessage{{MessageId: "mid.1"}},
	}
	if isEmptyMailboxSequenceStub(withMessage) {
		t.Fatal("frame carrying LSInsertMessage must not match")
	}

	withReceipt := &table.LSTable{
		LSExecuteFirstBlockForSyncTransactionV4: []*table.LSExecuteFirstBlockForSyncTransactionV4{advancedBlock},
		LSUpsertSequenceId:                      []*table.LSUpsertSequenceID{{LastAppliedMailboxSequenceId: 2014595}},
		LSUpdateReadReceipt:                     []*table.LSUpdateReadReceipt{{ThreadKey: 1}},
	}
	if isEmptyMailboxSequenceStub(withReceipt) {
		t.Fatal("frame carrying LSUpdateReadReceipt must not match")
	}

	withReceiptAndDisableSG := &table.LSTable{
		LSExecuteFirstBlockForSyncTransactionV4: []*table.LSExecuteFirstBlockForSyncTransactionV4{advancedBlock},
		LSUpsertSequenceId:                      []*table.LSUpsertSequenceID{{LastAppliedMailboxSequenceId: 2014596}},
		LSDisableSyncForSyncGroup:               []*table.LSDisableSyncForSyncGroup{{SyncGroup: 10}},
		LSUpdateReadReceipt:                     []*table.LSUpdateReadReceipt{{ThreadKey: 1}},
	}
	if !isEmptyMailboxSequenceStub(withReceiptAndDisableSG) {
		t.Fatal("frame carrying disable_sg=[10] + read receipt with no messages must match")
	}
}

func TestResyncMetadataForcesMailboxChannelForDB1(t *testing.T) {
	c := &Client{}
	sm := c.newSyncManager()
	sm.syncParams = &types.LSPlatformMessengerSyncParams{
		Mailbox: `{"mailbox":1}`,
		Contact: `{"contact":2}`,
		E2Ee:    `{"e2ee":3}`,
	}
	cur := "cur-old"
	storeMeta := &socket.QueryMetadata{
		DatabaseID:        1,
		LastAppliedCursor: &cur,
		SendSyncParams:    false,
		SyncChannel:       socket.SyncChannel(3),
	}
	db := resyncQueryMetadata(1, storeMeta, true)
	if db.SyncChannel != socket.MailBox {
		t.Fatalf("got SyncChannel=%d, want MailBox (%d)", db.SyncChannel, socket.MailBox)
	}
	if db.LastAppliedCursor != nil {
		t.Fatalf("expected cleared cursor, got %q", *db.LastAppliedCursor)
	}
	if got := sm.getSyncParams(1, db.SyncChannel); got == nil || *got != `{"mailbox":1}` {
		t.Fatalf("got sync params %v, want mailbox params", got)
	}
}

func TestStubResyncCancelAndQueue(t *testing.T) {
	c := &Client{socket: &dgw.Socket{}}
	sm := c.newSyncManager()
	c.syncManager = sm
	sm.stubResyncDelay = 40 * time.Millisecond

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	unsolicitedCtx := context.WithValue(ctx, unsolicitedLightspeedKey{}, true)

	stub := &table.LSTable{
		LSExecuteFirstBlockForSyncTransactionV4: []*table.LSExecuteFirstBlockForSyncTransactionV4{{
			DatabaseID:    1,
			CurrentCursor: "c1",
			NextCursor:    "c2",
		}},
		LSUpsertSequenceId:        []*table.LSUpsertSequenceID{{LastAppliedMailboxSequenceId: 100}},
		LSDisableSyncForSyncGroup: []*table.LSDisableSyncForSyncGroup{{SyncGroup: 10}},
	}
	// Scheduling a stub sets the debounce timer; an unrelated unsolicited live
	// push must NOT cancel it, whereas a sync/resync response carrying messages does.
	sm.handleLiveSyncResets(unsolicitedCtx, stub)
	sm.resyncMu.Lock()
	hasTimer := sm.stubResyncTimer != nil
	sm.resyncMu.Unlock()
	if !hasTimer {
		t.Fatal("expected stub to schedule debounce timer")
	}
	sm.handleLiveSyncResets(unsolicitedCtx, &table.LSTable{
		LSInsertMessage: []*table.LSInsertMessage{{MessageId: "unrelated-1to1"}},
	})
	sm.resyncMu.Lock()
	stillArmed := sm.stubResyncTimer != nil
	sm.resyncMu.Unlock()
	if !stillArmed {
		t.Fatal("unrelated unsolicited message must not cancel pending stub timer")
	}
	sm.handleLiveSyncResets(ctx, &table.LSTable{
		LSUpsertMessage: []*table.LSUpsertMessage{{MessageId: "resync-msg"}},
	})
	sm.resyncMu.Lock()
	timerCleared := sm.stubResyncTimer == nil
	sm.resyncMu.Unlock()
	if !timerCleared {
		t.Fatal("expected sync/resync response carrying messages to cancel pending stub timer")
	}

	// If a resync is in-flight when a stub arrives, it queues a follow-up instead of dropping it.
	if !sm.canStartResyncWithCooldown(1, time.Now(), stubResyncCooldown) {
		t.Fatal("failed to mark db=1 resync in-flight")
	}
	sm.handleLiveSyncResets(unsolicitedCtx, stub)
	sm.resyncMu.Lock()
	queued := sm.stubResyncQueued
	sm.resyncMu.Unlock()
	if !queued {
		t.Fatal("expected stub during in-flight resync to queue follow-up")
	}
	c.clearSocketSyncWaiters()
	sm.resyncMu.Lock()
	afterClear := sm.stubResyncQueued || sm.stubResyncTimer != nil
	sm.resyncMu.Unlock()
	if afterClear {
		t.Fatal("expected clearSocketSyncWaiters to clear queued stub resync")
	}
}
