package client

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/messagix"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/whatsmeow/types/events"
	"messenger-bb10/backend/internal/logbuf"
	"messenger-bb10/backend/internal/store"
)

func TestAntiFlagCooldownCircuitBreakerAndBackfillCap(t *testing.T) {
	mgr := newTestManager(t)

	// 1. ForceReconnect & ForceReconnectAll enforce 15s cooldown.
	mgr.mu.Lock()
	mgr.connected = false
	mgr.lastForceReconnect = time.Now()
	mgr.lastNetReconnect = time.Now()
	mgr.pendingSavedState = &store.State{UserID: 100, Cookies: map[string]string{"xs": "a", "c_user": "100", "datr": "b"}}
	mgr.mu.Unlock()

	mgr.ForceReconnect()
	mgr.ForceReconnectAll()
	mgr.mu.RLock()
	if mgr.connectingSaved {
		mgr.mu.RUnlock()
		t.Fatal("expected ForceReconnect/ForceReconnectAll to respect 15s cooldown")
	}
	mgr.mu.RUnlock()

	// 2. PermanentErrorEvent(ErrCheckpointRequired) trips authBlocked circuit breaker.
	mgr.handleEvent(context.Background(), nil, &messagix.PermanentErrorEvent{Err: httpclient.ErrCheckpointRequired})
	mgr.mu.RLock()
	blocked := mgr.authBlocked
	loggedIn := mgr.loggedIn
	pending := mgr.pendingSavedState
	mgr.mu.RUnlock()
	if !blocked || loggedIn || pending != nil {
		t.Fatalf("expected authBlocked=true, loggedIn=false, pending=nil; got blocked=%v loggedIn=%v pending=%v", blocked, loggedIn, pending)
	}
	// ConnectSaved must immediately no-op while authBlocked.
	if err := mgr.ConnectSaved(context.Background(), &store.State{UserID: 100, Cookies: map[string]string{"xs": "a", "c_user": "100", "datr": "b"}}); err != nil {
		t.Fatalf("ConnectSaved while authBlocked returned err: %v", err)
	}

	// 3. collectSnippetBackfillTargetsLocked(5) caps at 5 targets.
	mgr2 := newTestManager(t)
	mgr2.mu.Lock()
	for i := 1; i <= 12; i++ {
		mgr2.threads[int64(i)] = &Thread{ID: int64(i), Name: fmt.Sprintf("T%d", i), LastActivityMs: int64(i * 100)}
	}
	targets := mgr2.collectSnippetBackfillTargetsLocked(5)
	mgr2.mu.Unlock()
	if len(targets) != 5 {
		t.Fatalf("expected 5 snippet backfill targets, got %d", len(targets))
	}

	// 4. ConnectFailureNotFound must NOT clear waStore or auto re-register.
	st := store.New(t.TempDir())
	mgr3 := NewManager(st, zerolog.Nop(), logbuf.New(64))
	_, _, err := mgr3.waStore.LoadOrCreateDevice(nil)
	if err != nil {
		t.Fatalf("LoadOrCreateDevice: %v", err)
	}
	mgr3.handleWAEvent(&events.ConnectFailure{Reason: events.ConnectFailureNotFound})
	mgr3.mu.RLock()
	e2eeStatus := mgr3.e2eeStatus
	resetTried := mgr3.e2eeResetTried
	mgr3.mu.RUnlock()
	if resetTried || e2eeStatus == "re-registering" {
		t.Fatalf("expected no auto re-registration on ConnectFailure, got resetTried=%v status=%q", resetTried, e2eeStatus)
	}
}

func TestNetworkDropErrorAndE2EEKickTracking(t *testing.T) {
	for _, errStr := range []string{
		"read: software caused connection abort",
		"dgw: pong timeout",
		"dial tcp: i/o timeout",
	} {
		if !isNetworkDropError(errStr) {
			t.Fatalf("expected isNetworkDropError(%q) = true", errStr)
		}
	}
	for _, errStr := range []string{
		"",
		"dgw: received drain frame (SLB)",
		"dgw: received drain frame (AppServerPush)",
	} {
		if isNetworkDropError(errStr) {
			t.Fatalf("expected isNetworkDropError(%q) = false", errStr)
		}
	}

	mgr := newTestManager(t)
	mgr.handleEvent(context.Background(), nil, &messagix.TransientDisconnectEvent{Err: errors.New("dgw: received drain frame (SLB)")})
	mgr.mu.RLock()
	dropAfterDrain := mgr.lastNetDropAt
	mgr.mu.RUnlock()
	if !dropAfterDrain.IsZero() {
		t.Fatalf("expected drain frame not to set lastNetDropAt, got %v", dropAfterDrain)
	}

	mgr.handleEvent(context.Background(), nil, &messagix.TransientDisconnectEvent{Err: errors.New("read: software caused connection abort")})
	mgr.mu.RLock()
	dropAfterAbort := mgr.lastNetDropAt
	mgr.mu.RUnlock()
	if dropAfterAbort.IsZero() {
		t.Fatal("expected connection abort to set lastNetDropAt")
	}
}

func TestSignalRTCWakeNonBlocking(t *testing.T) {
	mgr := newTestManager(t)
	mgr.signalRTCWake()
	mgr.signalRTCWake() // must not block when buffer is already full
	select {
	case <-mgr.rtcWake:
	default:
		t.Fatal("expected signalRTCWake to enqueue wakeup signal")
	}
}
