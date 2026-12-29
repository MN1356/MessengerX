package messagix

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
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
