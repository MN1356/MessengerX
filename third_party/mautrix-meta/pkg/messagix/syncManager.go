package messagix

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"go.mau.fi/util/exsync"

	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
	"go.mau.fi/mautrix-meta/pkg/messagix/graphql"
	"go.mau.fi/mautrix-meta/pkg/messagix/methods"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
)

// TesterSyncTrace is set by the dedicated tester build via -ldflags -X.
var TesterSyncTrace string

const (
	SyncResponseTimeout           = 30 * time.Second
	NonPrimarySyncResponseTimeout = 12 * time.Second
	liveResyncCooldown            = 60 * time.Second
	stubResyncDebounce            = 2 * time.Second
	stubResyncCooldown            = 10 * time.Second
)

type SyncManager struct {
	client *Client
	storeMu sync.RWMutex
	// for syncing / cursors
	store map[int64]*socket.QueryMetadata
	// for thread/message fetching
	keyStore   map[int64]*socket.KeyStoreData
	syncParams *types.LSPlatformMessengerSyncParams
	streams    *exsync.Map[int64, *dgw.PersistentStream]

	threadRangeLock       sync.Mutex
	threadRangeGen        map[int64]uint64
	threadRangeChanged    chan struct{}
	initialThreadFetchGen map[int64]uint64

	resyncMu         sync.Mutex
	lastResync       map[int64]time.Time
	resyncInFlight   map[int64]bool
	stubResyncTimer  *time.Timer
	stubResyncQueued bool
	stubResyncCtx    context.Context
	stubResyncSock   *dgw.Socket
	stubResyncDelay  time.Duration
}

func (c *Client) newSyncManager() *SyncManager {
	return &SyncManager{
		client: c,
		store: map[int64]*socket.QueryMetadata{
			1: {SendSyncParams: false, SyncChannel: socket.MailBox},
			2: {SendSyncParams: true, SyncChannel: socket.Contact}, // FB/IG sync params (previously null?): {"locale": "en_US"}
			//2:   {SendSyncParams: false, SyncChannel: socket.Contact},
			5:   {SendSyncParams: true}, // FB sync params: {"locale": "en_US"} TODO may be removed
			6:   {SendSyncParams: true}, // IG sync params: {"locale": "en_US"}
			7:   {SendSyncParams: true}, // IG sync params: {"mnet_rank_types": [44]}
			16:  {SendSyncParams: true}, // FB/IG sync params: {"locale": "en_US"}
			26:  {SendSyncParams: true}, // FB sync params: {"locale": "en_US"}
			28:  {SendSyncParams: true}, // FB sync params: {"locale": "en_US"}
			89:  {SendSyncParams: true}, // FB/IG sync params: {"locale": "en_US"}
			95:  {SendSyncParams: false, SyncChannel: socket.Contact},
			104: {SendSyncParams: true}, // FB sync params: {"locale": "en_US"}
			120: {SendSyncParams: true}, // FB sync params: {"locale": "en_US"}
			140: {SendSyncParams: true}, // FB sync params: {"locale": "en_US"}
			141: {SendSyncParams: true}, // FB sync params: {"locale": "en_US"}
			142: {SendSyncParams: true}, // FB sync params: {"locale": "en_US"}
			143: {SendSyncParams: true}, // FB sync params: {"locale": "en_US"}
			145: {SendSyncParams: true}, // FB sync params: {"locale": "en_US"}
			196: {SendSyncParams: true}, // FB sync params: {"locale": "en_US"}
			197: {SendSyncParams: true}, // FB/IG sync params: {"locale": "en_US"}
			198: {SendSyncParams: true}, // FB/IG sync params: {"locale": "en_US"}
			202: {SendSyncParams: true}, // FB sync params: {"locale": "en_US"}
		},
		keyStore: map[int64]*socket.KeyStoreData{
			1:  {MinThreadKey: 0, ParentThreadKey: -1, MinLastActivityTimestampMs: 9999999999999, HasMoreBefore: false},
			95: {MinThreadKey: 0, ParentThreadKey: -1, MinLastActivityTimestampMs: 9999999999999, HasMoreBefore: false},
		},
		syncParams: &types.LSPlatformMessengerSyncParams{},
		streams:    exsync.NewMap[int64, *dgw.PersistentStream](),

		threadRangeGen:        make(map[int64]uint64),
		threadRangeChanged:    make(chan struct{}),
		initialThreadFetchGen: make(map[int64]uint64),
		lastResync:            make(map[int64]time.Time),
		resyncInFlight:        make(map[int64]bool),
	}
}

func (sm *SyncManager) ensureSyncedSocket(ctx context.Context, databases []int64, s *dgw.Socket) (err error) {
	var wg sync.WaitGroup
	wg.Add(len(databases))
	for _, db := range databases {
		go sm.syncSocketData(ctx, db, wg.Done, &err, s)
	}
	wg.Wait()

	return
}

func cloneQueryMetadata(src *socket.QueryMetadata) *socket.QueryMetadata {
	if src == nil {
		return nil
	}
	cp := *src
	if src.LastAppliedCursor != nil {
		cur := *src.LastAppliedCursor
		cp.LastAppliedCursor = &cur
	}
	return &cp
}

func (sm *SyncManager) syncSocketData(ctx context.Context, db int64, cb func(), outErr *error, s *dgw.Socket) {
	defer cb()
	sm.storeMu.RLock()
	database := cloneQueryMetadata(sm.store[db])
	sm.storeMu.RUnlock()
	if database == nil {
		sm.client.Logger.Error().Int64("database_id", db).Msg("Could not find sync store for database")
		return
	}

	err := sm.recursivelySyncSocketData(ctx, db, database, nil, s)
	if err != nil {
		sm.client.Logger.Err(err).
			Int64("database_id", db).
			Bool("send_params", database.SendSyncParams).
			Msg("Failed to sync database through socket")
		if db == 1 {
			*outErr = err
		}
	} else {
		sm.client.Logger.Debug().
			Any("database_id", db).
			Any("database", database).
			Msg("Synced database")
	}
}

func (c *Client) clearSocketSyncWaiters() {
	if c.syncManager != nil {
		c.syncManager.cancelPendingStubResync()
	}
	if c.socketSyncWaiters == nil {
		return
	}
	for _, ch := range c.socketSyncWaiters.SwapData(nil) {
		close(ch)
	}
}

func (sm *SyncManager) recursivelySyncSocketData(
	ctx context.Context, databaseID int64, db *socket.QueryMetadata, stream *dgw.PersistentStream, s *dgw.Socket,
) error {
	var t int
	payload := &socket.DatabaseQuery{
		Database: databaseID,
		Version:  json.Number(strconv.FormatInt(sm.client.configs.VersionID, 10)),
		EpochID:  methods.GenerateEpochID(),
	}

	var prevCursor string
	if db.LastAppliedCursor != nil {
		prevCursor = *db.LastAppliedCursor
	}
	if db.SendSyncParams {
		t = 1
		payload.SyncParams = sm.getSyncParams(databaseID, db.SyncChannel)
	} else {
		t = 2
		payload.LastAppliedCursor = db.LastAppliedCursor
	}

	jsonPayload, err := json.Marshal(&payload)
	if err != nil {
		return fmt.Errorf("failed to marshal database query: %w", err)
	}
	req, packetID, err := sm.client.encodeLSRequest(jsonPayload, t)
	if err != nil {
		return fmt.Errorf("failed to encode lightspeed request: %w", err)
	}
	var started time.Time
	if TesterSyncTrace == "enabled" {
		started = time.Now()
		sm.client.Logger.Info().Int64("db", databaseID).Int64("request", packetID).
			Bool("recursive", stream != nil).Bool("has_cursor", prevCursor != "").
			Bool("send_params", db.SendSyncParams).Int64("channel", int64(db.SyncChannel)).Msg("[SYNC_TRACE] LS request")
	}
	// A response can race context cancellation after the waiter was removed
	// from the map. Its single send must not wait for an abandoned receiver.
	ch := make(chan *PublishResponseData, 1)
	if oldCh, swapped := sm.client.socketSyncWaiters.Swap(packetID, ch); swapped {
		close(oldCh)
	}
	defer func() {
		if current, ok := sm.client.socketSyncWaiters.Get(packetID); ok && current == ch {
			sm.client.socketSyncWaiters.Delete(packetID)
		}
	}()

	sm.client.Logger.Trace().
		RawJSON("payload", jsonPayload).
		Int64("database_id", databaseID).
		Msg("Syncing database via socket")
	if stream == nil {
		if s != sm.client.socket {
			return fmt.Errorf("socket changed during sync, expected %p, got %p", sm.client.socket, s)
		}
		stream, err = s.EstablishStream(ctx, dgw.StreamInit{
			InitPayload:  req,
			LogName:      fmt.Sprintf("db %d", databaseID),
			FrameHandler: sm.client.handleFrame,
		})
		if err != nil {
			return fmt.Errorf("failed to establish stream: %w", err)
		}
		sm.streams.Set(databaseID, stream)
	} else {
		err = stream.SendData(ctx, req)
		if err != nil {
			return fmt.Errorf("failed to send recursive query: %w", err)
		}
	}
	respTimeout := SyncResponseTimeout
	if databaseID != 1 {
		respTimeout = NonPrimarySyncResponseTimeout
	}
	if TesterSyncTrace == "enabled" {
		defer func() {
			sm.client.Logger.Info().Int64("db", databaseID).Int64("request", packetID).
				Int64("elapsed_ms", time.Since(started).Milliseconds()).Msg("[SYNC_TRACE] LS request subtree end")
		}()
	}
	var resp *PublishResponseData
	select {
	case resp = <-ch:
		if resp == nil {
			return fmt.Errorf("publish response data not received")
		}
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(respTimeout):
		return fmt.Errorf("timeout waiting for database sync response")
	}

	if TesterSyncTrace == "enabled" {
		sm.client.Logger.Info().Int64("db", databaseID).Int64("request", packetID).
			Int64("elapsed_ms", time.Since(started).Milliseconds()).Int("operations", len(resp.Sp)).Msg("[SYNC_TRACE] LS response")
	}
	tbl, err := resp.Parse(ctx)
	if err != nil {
		return fmt.Errorf("failed to parse table for syncing socket data: %w", err)
	}

	if len(tbl.LSHandleSyncFailure) > 0 {
		// TODO handle these somehow?
		sm.client.Logger.Warn().
			Any("sync_failures", tbl.LSHandleSyncFailure).
			Msg("Sync failures found")
	}
	firstBlocks := tbl.GetLSExecuteFirstBlockForSyncTransactionV4()
	cursorResume := t == 2 && prevCursor != "" && prevCursor != "dummy_cursor"
	if len(firstBlocks) == 0 {
		fields := tbl.NonNilFields()
		sm.client.Logger.Warn().
			Any("database_id", databaseID).
			Int64("request", packetID).
			Int("operations", len(resp.Sp)).
			Int("fields", len(fields)).
			Strs("field_names", fields).
			Msg("No transactions found")
		sm.dispatchSocketSyncTable(ctx, tbl, cursorResume)
		if databaseID == 1 && !db.SendSyncParams && prevCursor != "" {
			sm.triggerDatabaseResync(ctx, databaseID, "no_transactions_on_cursor_resume", true)
		}
		return nil
	}
	block := firstBlocks[0]
	nextCursor, currentCursor := block.NextCursor, block.CurrentCursor
	if TesterSyncTrace == "enabled" {
		sm.client.Logger.Info().Int64("db", databaseID).Int64("request", packetID).Int64("txn_seq", block.CurrentSeqID).
			Int("blocks", len(firstBlocks)).Int64("status", int64(block.SyncStatus)).Bool("send_params", block.SendSyncParams).
			Bool("matched_previous", currentCursor == prevCursor).Bool("advanced", nextCursor != currentCursor && nextCursor != prevCursor).
			Bool("empty", nextCursor == "").Bool("dummy", nextCursor == "dummy_cursor").Bool("recursive_allowed", shouldRecurseDatabase[databaseID]).
			Msg("[SYNC_TRACE] LS transaction")
	}
	sm.client.Logger.Debug().
		Any("full_block", block).
		Any("block_response", block).
		Any("database_id", payload.Database).
		Any("payload", string(jsonPayload)).
		Strs("response_table_fields", tbl.NonNilFields()).
		Msg("Synced database")
	// TODO remove this after confirming there's nothing useful
	sm.client.Logger.Debug().
		Int64("database_id", databaseID).
		Int64("sync_status", int64(block.SyncStatus)).
		Bool("cursor_changed", nextCursor != prevCursor && nextCursor != currentCursor).
		Strs("fields", tbl.NonNilFields()).
		Msg("[MSG_TRACE] LS sync")
	sm.dispatchSocketSyncTable(ctx, tbl, cursorResume)
	if nextCursor == currentCursor || nextCursor == prevCursor || nextCursor == "dummy_cursor" || nextCursor == "" || !shouldRecurseDatabase[databaseID] {
		return nil
	}

	// Update the last applied cursor to the next cursor and recursively fetch again
	db.LastAppliedCursor = &nextCursor
	db.SendSyncParams = block.SendSyncParams
	db.SyncChannel = socket.SyncChannel(block.SyncChannel)
	err = sm.updateSyncGroupCursors(tbl) // Also sync the transaction with the store map because the db param is just a copy of the map entry
	if err != nil {
		return err
	}

	return sm.recursivelySyncSocketData(ctx, databaseID, db, stream, s)
}

func (sm *SyncManager) dispatchSocketSyncTable(ctx context.Context, tbl *table.LSTable, cursorResume bool) {
	if len(tbl.GetLSExecuteFirstBlockForSyncTransactionV4()) == 0 &&
		len(tbl.LSInsertMessage)+len(tbl.LSUpsertMessage)+len(tbl.LSDeleteThenInsertMessage)+
			len(tbl.LSEditMessage)+len(tbl.LSDeleteMessage) == 0 {
		return
	}
	if cursorResume {
		ctx = context.WithValue(ctx, lightspeedCursorResumeKey{}, true)
	}
	sm.client.HandleEvent(ctx, tbl)
}

func (sm *SyncManager) canStartResync(databaseID int64, now time.Time) bool {
	return sm.canStartResyncWithCooldown(databaseID, now, liveResyncCooldown)
}

func (sm *SyncManager) canStartResyncWithCooldown(databaseID int64, now time.Time, cooldown time.Duration) bool {
	sm.resyncMu.Lock()
	defer sm.resyncMu.Unlock()
	if sm.resyncInFlight == nil {
		sm.resyncInFlight = make(map[int64]bool)
	}
	if sm.lastResync == nil {
		sm.lastResync = make(map[int64]time.Time)
	}
	if sm.resyncInFlight[databaseID] {
		return false
	}
	if last, ok := sm.lastResync[databaseID]; ok && now.Sub(last) < cooldown {
		return false
	}
	sm.resyncInFlight[databaseID] = true
	sm.lastResync[databaseID] = now
	return true
}

func (sm *SyncManager) finishResync(databaseID int64) {
	sm.resyncMu.Lock()
	delete(sm.resyncInFlight, databaseID)
	var qCtx context.Context
	var qSock *dgw.Socket
	if databaseID == 1 && sm.stubResyncQueued {
		qCtx = sm.stubResyncCtx
		qSock = sm.stubResyncSock
		sm.stubResyncQueued = false
		sm.stubResyncCtx = nil
		sm.stubResyncSock = nil
	}
	sm.resyncMu.Unlock()
	if qCtx != nil && qCtx.Err() == nil && sm.client != nil && sm.client.socket == qSock {
		sm.scheduleStubResync(qCtx)
	}
}

func (sm *SyncManager) cancelPendingStubResync() {
	if sm == nil {
		return
	}
	sm.resyncMu.Lock()
	if sm.stubResyncTimer != nil {
		sm.stubResyncTimer.Stop()
		sm.stubResyncTimer = nil
	}
	sm.stubResyncQueued = false
	sm.stubResyncCtx = nil
	sm.stubResyncSock = nil
	sm.resyncMu.Unlock()
}

func isEmptyMailboxSequenceStub(tbl *table.LSTable) bool {
	if tbl == nil || len(tbl.LSUpsertSequenceId) == 0 {
		return false
	}
	hasAdvancedDB1 := false
	for _, b := range tbl.GetLSExecuteFirstBlockForSyncTransactionV4() {
		if b != nil && b.DatabaseID == 1 && b.NextCursor != "" && b.NextCursor != b.CurrentCursor {
			hasAdvancedDB1 = true
			break
		}
	}
	if !hasAdvancedDB1 {
		return false
	}
	hasCoreContent := len(tbl.LSInsertMessage) > 0 ||
		len(tbl.LSUpsertMessage) > 0 ||
		len(tbl.LSDeleteThenInsertMessage) > 0 ||
		len(tbl.LSEditMessage) > 0 ||
		len(tbl.LSDeleteMessage) > 0 ||
		len(tbl.LSDeleteThenInsertThread) > 0 ||
		len(tbl.LSUpdateOrInsertThread) > 0 ||
		len(tbl.LSUpdateThreadSnippet) > 0 ||
		len(tbl.LSUpsertReaction) > 0 ||
		len(tbl.LSDeleteReaction) > 0 ||
		len(tbl.LSInsertNewMessageRange) > 0 ||
		len(tbl.LSUpdateExistingMessageRange) > 0 ||
		len(tbl.LSDeleteThread) > 0
	if hasCoreContent {
		return false
	}
	// If Meta explicitly sent LSDisableSyncForSyncGroup (e.g. sg=10) with an
	// advancing db=1 cursor and zero message/thread/reaction ops, treat it as a
	// mailbox stub even if a read receipt or typing indicator rode along.
	if len(tbl.LSDisableSyncForSyncGroup) > 0 {
		return true
	}
	return len(tbl.LSUpdateReadReceipt) == 0 &&
		len(tbl.LSMarkThreadRead) == 0 &&
		len(tbl.LSMarkThreadReadV2) == 0 &&
		len(tbl.LSUpdateTypingIndicator) == 0
}

func (sm *SyncManager) scheduleStubResync(ctx context.Context) {
	if sm == nil || sm.client == nil || sm.client.socket == nil {
		return
	}
	sock := sm.client.socket
	sm.resyncMu.Lock()
	if sm.resyncInFlight[1] {
		sm.stubResyncQueued = true
		sm.stubResyncCtx = ctx
		sm.stubResyncSock = sock
		sm.resyncMu.Unlock()
		return
	}
	delay := stubResyncDebounce
	if sm.stubResyncDelay > 0 {
		delay = sm.stubResyncDelay
	}
	if last, ok := sm.lastResync[1]; ok {
		if rem := stubResyncCooldown - time.Since(last); rem > delay {
			delay = rem
		}
	}
	if sm.stubResyncTimer != nil {
		sm.stubResyncTimer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		sm.resyncMu.Lock()
		if sm.stubResyncTimer == timer {
			sm.stubResyncTimer = nil
		}
		sm.resyncMu.Unlock()
		if ctx.Err() != nil || sm.client == nil || sm.client.socket != sock {
			return
		}
		sm.triggerDatabaseResyncWithCooldown(ctx, 1, "empty_mailbox_sequence_stub", true, stubResyncCooldown, true)
	})
	sm.stubResyncTimer = timer
	sm.resyncMu.Unlock()
}

func resyncQueryMetadata(databaseID int64, storeMeta *socket.QueryMetadata, clearCursor bool) *socket.QueryMetadata {
	// When sending sync params for db=1, always use MailBox params rather than
	// whatever channel (e.g. 3/E2EE) Meta stamped on an earlier transaction.
	syncCh := storeMeta.SyncChannel
	if databaseID == 1 {
		syncCh = socket.MailBox
	}
	db := &socket.QueryMetadata{
		DatabaseID:     databaseID,
		SendSyncParams: true,
		SyncChannel:    syncCh,
	}
	if !clearCursor && storeMeta.LastAppliedCursor != nil {
		cur := *storeMeta.LastAppliedCursor
		db.LastAppliedCursor = &cur
	}
	return db
}

func (sm *SyncManager) triggerDatabaseResync(ctx context.Context, databaseID int64, reason string, clearCursor bool) {
	liveResync := reason == "disable_sync_for_sync_group" || reason == "no_transactions_on_cursor_resume"
	sm.triggerDatabaseResyncWithCooldown(ctx, databaseID, reason, clearCursor, liveResyncCooldown, liveResync)
}

func (sm *SyncManager) triggerDatabaseResyncWithCooldown(ctx context.Context, databaseID int64, reason string, clearCursor bool, cooldown time.Duration, liveResync bool) {
	if databaseID != 1 {
		return
	}
	if !sm.canStartResyncWithCooldown(databaseID, time.Now(), cooldown) {
		return
	}
	sock := sm.client.socket
	stream, _ := sm.streams.Get(databaseID)
	sm.storeMu.RLock()
	storeMeta := cloneQueryMetadata(sm.store[databaseID])
	sm.storeMu.RUnlock()
	if sock == nil || storeMeta == nil {
		sm.finishResync(databaseID)
		return
	}
	db := resyncQueryMetadata(databaseID, storeMeta, clearCursor)
	if TesterSyncTrace == "enabled" {
		sm.client.Logger.Info().
			Int64("db", databaseID).
			Str("reason", reason).
			Bool("clear_cursor", clearCursor).
			Bool("live_resync", liveResync).
			Msg("[SYNC_TRACE] LS auto-resync")
	} else {
		sm.client.Logger.Debug().
			Int64("db", databaseID).
			Str("reason", reason).
			Bool("clear_cursor", clearCursor).
			Bool("live_resync", liveResync).
			Msg("Triggering LightSpeed auto-resync")
	}
	go func() {
		defer sm.finishResync(databaseID)
		resyncCtx, cancel := context.WithTimeout(ctx, SyncResponseTimeout)
		defer cancel()
		if liveResync {
			resyncCtx = context.WithValue(resyncCtx, lightspeedLiveResyncKey{}, true)
		}
		if err := sm.recursivelySyncSocketData(resyncCtx, databaseID, db, stream, sock); err != nil {
			sm.client.Logger.Err(err).
				Int64("database_id", databaseID).
				Str("reason", reason).
				Msg("Failed to auto-resync database")
		}
	}()
}

func (sm *SyncManager) handleLiveSyncResets(ctx context.Context, tbl *table.LSTable) {
	// Only cancel a pending stub resync when a sync/resync response delivers
	// messages; an unsolicited live push for an unrelated 1:1 chat must not
	// cancel recovery for a group whose message was omitted into a stub.
	if !IsUnsolicitedLightspeed(ctx) && len(tbl.LSInsertMessage)+len(tbl.LSUpsertMessage)+len(tbl.LSDeleteThenInsertMessage) > 0 {
		sm.cancelPendingStubResync()
	}
	for _, block := range tbl.GetLSExecuteFirstBlockForSyncTransactionV4() {
		if block.SyncStatus != table.SyncStatusResync || !shouldRecurseDatabase[block.DatabaseID] {
			continue
		}
		sm.client.Logger.Debug().
			Int64("database_id", block.DatabaseID).
			Msg("Got sync reset on live connection, resyncing database")
		if TesterSyncTrace == "enabled" {
			sm.client.Logger.Info().Int64("db", block.DatabaseID).Int64("txn_seq", block.CurrentSeqID).Msg("[SYNC_TRACE] LS reset")
		}
		stream, _ := sm.streams.Get(block.DatabaseID)
		syncCh := socket.SyncChannel(block.SyncChannel)
		if block.DatabaseID == 1 && block.SendSyncParams {
			syncCh = socket.MailBox
		}
		db := &socket.QueryMetadata{
			LastAppliedCursor: &block.NextCursor,
			SendSyncParams:    block.SendSyncParams,
			SyncChannel:       syncCh,
		}
		resyncCtx := ctx
		if block.DatabaseID == 1 {
			resyncCtx = context.WithValue(ctx, lightspeedLiveResyncKey{}, true)
		}
		go func(rctx context.Context, dbID int64, qm *socket.QueryMetadata) {
			err := sm.recursivelySyncSocketData(rctx, dbID, qm, stream, sm.client.socket)
			if err != nil {
				sm.client.Logger.Err(err).
					Int64("database_id", dbID).
					Msg("Failed to resync database after live sync reset")
			}
		}(resyncCtx, block.DatabaseID, db)
	}
	for _, dis := range tbl.LSDisableSyncForSyncGroup {
		if dis != nil && dis.SyncGroup == 1 {
			sm.triggerDatabaseResync(ctx, 1, "disable_sync_for_sync_group", true)
			return
		}
	}
	if IsUnsolicitedLightspeed(ctx) && isEmptyMailboxSequenceStub(tbl) {
		sm.scheduleStubResync(ctx)
	}
}

func (sm *SyncManager) SyncDataGraphQL(ctx context.Context, dbs []int64) (*table.LSTable, error) {
	var tableData *table.LSTable
	var cutoverLinks []*table.LSCreateOpenToE2EEThreadLink
	for _, db := range dbs {
		sm.storeMu.RLock()
		database := cloneQueryMetadata(sm.store[db])
		sm.storeMu.RUnlock()
		if database == nil {
			return nil, fmt.Errorf("could not find sync store for database: %d", db)
		}

		variables := &graphql.LSPlatformGraphQLLightspeedVariables{
			Database:          int(db),
			LastAppliedCursor: database.LastAppliedCursor,
			Version:           sm.client.configs.VersionID,
			EpochID:           0,
		}
		if database.SendSyncParams {
			variables.SyncParams = sm.getSyncParams(db, database.SyncChannel)
		}

		lsTable, err := sm.client.http.MakeLSRequest(ctx, variables, 1)
		if err != nil {
			return nil, err
		}

		if db == 1 {
			tableData = lsTable
		} else if db == 95 {
			cutoverLinks = append(cutoverLinks, lsTable.LSCreateOpenToE2EEThreadLink...)
		}
		err = sm.updateSyncGroupCursors(lsTable)
		if err != nil {
			return nil, err
		}
	}

	if tableData != nil {
		tableData.LSCreateOpenToE2EEThreadLink = append(tableData.LSCreateOpenToE2EEThreadLink, cutoverLinks...)
	}
	return tableData, nil
}

func (sm *SyncManager) SyncTransactions(transactions []*table.LSExecuteFirstBlockForSyncTransactionV4) error {
	sm.storeMu.Lock()
	defer sm.storeMu.Unlock()
	for _, transaction := range transactions {
		database, ok := sm.store[transaction.DatabaseID]
		if !ok {
			return fmt.Errorf("failed to update database %d by block transaction", transaction.DatabaseID)
		}

		prevCursor := database.LastAppliedCursor
		nextCur := transaction.NextCursor
		database.LastAppliedCursor = &nextCur
		database.SendSyncParams = transaction.SendSyncParams
		database.SyncChannel = socket.SyncChannel(transaction.SyncChannel)
		database.CurrentSeqID = transaction.CurrentSeqID
		sm.client.Logger.Debug().
			Any("prev_cursor", prevCursor).
			Any("new_cursor", database.LastAppliedCursor).
			Str("txn_prev_cursor", transaction.CurrentCursor).
			Str("txn_next_cursor", transaction.NextCursor).
			Any("sync_channel", database.SyncChannel).
			Any("send_sync_params", database.SendSyncParams).
			Int64("current_seq_id", database.CurrentSeqID).
			Any("database_id", transaction.DatabaseID).
			Msg("Updated database by transaction")
	}

	return nil
}

func (sm *SyncManager) UpdateDatabaseSyncParams(dbs []*socket.QueryMetadata) error {
	sm.storeMu.Lock()
	defer sm.storeMu.Unlock()
	for _, db := range dbs {
		database, ok := sm.store[db.DatabaseID]
		if !ok {
			return fmt.Errorf("failed to update sync params for database: %d", db.DatabaseID)
		}
		if db.LastAppliedCursor != nil {
			cur := *db.LastAppliedCursor
			database.LastAppliedCursor = &cur
		} else {
			database.LastAppliedCursor = nil
		}
		database.SendSyncParams = db.SendSyncParams
		database.SyncChannel = db.SyncChannel
	}
	return nil
}

var dbID7Params = `{"mnet_rank_types":[44]}`

func (sm *SyncManager) getSyncParams(dbID int64, ch socket.SyncChannel) *string {
	if dbID == 7 {
		return &dbID7Params
	}
	switch ch {
	case socket.MailBox:
		return &sm.syncParams.Mailbox
	case socket.Contact:
		return &sm.syncParams.Contact
	default:
		return &sm.syncParams.E2Ee
	}
}

func (sm *SyncManager) GetCursor(db int64) string {
	sm.storeMu.RLock()
	defer sm.storeMu.RUnlock()
	database, ok := sm.store[db]
	if !ok || database.LastAppliedCursor == nil {
		return ""
	}
	return *database.LastAppliedCursor
}

func (c *Client) GetCursor(db int64) string {
	if c == nil || c.syncManager == nil {
		return ""
	}
	return c.syncManager.GetCursor(db)
}

func (sm *SyncManager) updateThreadRanges(ranges []*table.LSUpsertSyncGroupThreadsRange) error {
	var err error
	var updatedGroups []int64
	sm.storeMu.Lock()
	for _, syncGroupData := range ranges {
		syncGroup := syncGroupData.SyncGroup
		if !syncGroupData.HasMoreBefore {
			if keyStore, ok := sm.keyStore[syncGroup]; ok && syncGroupData.ParentThreadKey == 0 {
				keyStore.HasMoreBefore = false
				updatedGroups = append(updatedGroups, syncGroup)
			}
			continue
		}
		keyStore, ok := sm.keyStore[syncGroup]
		if !ok {
			err = fmt.Errorf("could not find keyStore by database ID %d", syncGroup)
			sm.client.Logger.Error().
				Any("sync_group_data", syncGroupData).
				Int64("database_id", syncGroup).
				Msg("Could not find key store by database ID")
			continue
		}
		keyStore.HasMoreBefore = syncGroupData.HasMoreBefore
		keyStore.MinLastActivityTimestampMs = syncGroupData.MinLastActivityTimestampMS
		keyStore.MinThreadKey = syncGroupData.MinThreadKey
		keyStore.ParentThreadKey = syncGroupData.ParentThreadKey

		sm.client.Logger.Debug().
			Any("key_store", keyStore).
			Any("database_id", syncGroup).
			Msg("Updated thread ranges")
		updatedGroups = append(updatedGroups, syncGroup)
	}
	sm.storeMu.Unlock()
	for _, sg := range updatedGroups {
		sm.markThreadRangeUpdated(sg)
	}
	return err
}

func (sm *SyncManager) markThreadRangeUpdated(syncGroup int64) {
	sm.threadRangeLock.Lock()
	sm.threadRangeGen[syncGroup]++
	close(sm.threadRangeChanged)
	sm.threadRangeChanged = make(chan struct{})
	sm.threadRangeLock.Unlock()
}

func (sm *SyncManager) markInitialThreadFetch(syncGroups ...int64) {
	sm.threadRangeLock.Lock()
	for _, syncGroup := range syncGroups {
		sm.initialThreadFetchGen[syncGroup] = sm.threadRangeGen[syncGroup]
	}
	sm.threadRangeLock.Unlock()
}

func (c *Client) WaitForInitialThreadRange(ctx context.Context, syncGroup int64) error {
	c.syncManager.threadRangeLock.Lock()
	gen := c.syncManager.initialThreadFetchGen[syncGroup]
	c.syncManager.threadRangeLock.Unlock()
	return c.WaitForThreadRange(ctx, syncGroup, gen)
}

func (c *Client) ThreadRangeGeneration(syncGroup int64) uint64 {
	c.syncManager.threadRangeLock.Lock()
	defer c.syncManager.threadRangeLock.Unlock()
	return c.syncManager.threadRangeGen[syncGroup]
}

func (c *Client) WaitForThreadRange(ctx context.Context, syncGroup int64, generation uint64) error {
	for {
		c.syncManager.threadRangeLock.Lock()
		gen, changed := c.syncManager.threadRangeGen[syncGroup], c.syncManager.threadRangeChanged
		c.syncManager.threadRangeLock.Unlock()
		if gen > generation {
			return nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (sm *SyncManager) getSyncGroupKeyStore(db int64) *socket.KeyStoreData {
	sm.storeMu.RLock()
	keyStore, ok := sm.keyStore[db]
	var cp *socket.KeyStoreData
	if ok && keyStore != nil {
		v := *keyStore
		cp = &v
	}
	sm.storeMu.RUnlock()
	if !ok {
		sm.client.Logger.Warn().Any("databaseId", db).Msg("could not get sync group keystore by databaseId")
	}

	return cp
}

func (c *Client) GetSyncGroupKeyStore(syncGroup int64) *socket.KeyStoreData {
	if c == nil || c.syncManager == nil {
		return nil
	}
	return c.syncManager.getSyncGroupKeyStore(syncGroup)
}

/*
these 3 return the same stuff
updateThreadsRangesV2, upsertInboxThreadsRange, upsertSyncGroupThreadsRange
*/
func (sm *SyncManager) updateSyncGroupCursors(table *table.LSTable) error {
	return errors.Join(
		sm.updateThreadRanges(table.LSUpsertSyncGroupThreadsRange),
		sm.SyncTransactions(table.GetLSExecuteFirstBlockForSyncTransactionV4()),
	)
}
