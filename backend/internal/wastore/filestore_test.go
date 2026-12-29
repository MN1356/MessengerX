package wastore

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
)

func TestFileStoreRoundTripAndSignalStores(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	fs := New(dir)
	dev, isNew, err := fs.LoadOrCreateDevice(waLog.Noop)
	if err != nil {
		t.Fatalf("LoadOrCreateDevice failed: %v", err)
	}
	if !isNew {
		t.Fatal("expected new device")
	}

	jid := types.JID{User: "100001", Device: 2, Server: types.MessengerServer}
	dev.ID = &jid
	if err := dev.Save(ctx); err != nil {
		t.Fatalf("dev.Save failed: %v", err)
	}

	// Identity store
	var key [32]byte
	key[0] = 0xAA
	trusted, err := dev.Identities.IsTrustedIdentity(ctx, "peer:1", key)
	if err != nil || !trusted {
		t.Fatalf("expected TOFU trusted identity, got trusted=%v err=%v", trusted, err)
	}
	if err := dev.Identities.PutIdentity(ctx, "peer:1", key); err != nil {
		t.Fatalf("PutIdentity failed: %v", err)
	}
	var other [32]byte
	other[0] = 0xBB
	trusted, _ = dev.Identities.IsTrustedIdentity(ctx, "peer:1", other)
	if trusted {
		t.Fatal("expected mismatching identity to be untrusted")
	}

	// Session + SenderKey + PreKey stores
	if err := dev.Sessions.PutSession(ctx, "peer:1", []byte("sessdata")); err != nil {
		t.Fatalf("PutSession failed: %v", err)
	}
	if err := dev.SenderKeys.PutSenderKey(ctx, "grp", "usr", []byte("skey")); err != nil {
		t.Fatalf("PutSenderKey failed: %v", err)
	}
	pks, err := dev.PreKeys.GetOrGenPreKeys(ctx, 3)
	if err != nil || len(pks) != 3 {
		t.Fatalf("GetOrGenPreKeys failed: len=%d err=%v", len(pks), err)
	}
	if err := dev.PreKeys.MarkPreKeysAsUploaded(ctx, pks[1].KeyID); err != nil {
		t.Fatalf("MarkPreKeysAsUploaded failed: %v", err)
	}
	if err := fs.Flush(); err != nil {
		t.Fatalf("Flush failed: %v", err)
	}

	// Reload from disk in fresh instance
	fs2 := New(dir)
	dev2, isNew2, err := fs2.LoadOrCreateDevice(waLog.Noop)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if isNew2 || dev2.GetJID() != jid {
		t.Fatalf("unexpected reloaded device: isNew=%v jid=%v", isNew2, dev2.GetJID())
	}
	sess, err := dev2.Sessions.GetSession(ctx, "peer:1")
	if err != nil || string(sess) != "sessdata" {
		t.Fatalf("session reload mismatch: %q err=%v", sess, err)
	}
	sk, err := dev2.SenderKeys.GetSenderKey(ctx, "grp", "usr")
	if err != nil || string(sk) != "skey" {
		t.Fatalf("sender key reload mismatch: %q err=%v", sk, err)
	}
	upCount, err := dev2.PreKeys.UploadedPreKeyCount(ctx)
	if err != nil || upCount != 2 {
		t.Fatalf("expected 2 uploaded prekeys, got %d err=%v", upCount, err)
	}

	if err := dev2.Delete(ctx); err != nil {
		t.Fatalf("dev2.Delete failed: %v", err)
	}
}

func TestGetManySessionsIncludesMissingForWithCachedSessions(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	fs := New(dir)
	dev, _, err := fs.LoadOrCreateDevice(waLog.Noop)
	if err != nil {
		t.Fatalf("LoadOrCreateDevice failed: %v", err)
	}
	if err := dev.Sessions.PutSession(ctx, "mobile:440", []byte(" invalid-not-read-for-missing ")); err != nil {
		t.Fatalf("PutSession failed: %v", err)
	}

	got, err := dev.Sessions.GetManySessions(ctx, []string{"mobile:440", "web:442"})
	if err != nil {
		t.Fatalf("GetManySessions failed: %v", err)
	}
	if val, present := got["web:442"]; !present || val != nil {
		t.Fatalf("expected missing session key web:442 to be present with nil slice so whatsmeow fetches prekeys, got present=%v val=%v", present, val)
	}

	// Verify WithCachedSessions marks missing addresses as false (present in map) so retryDevices is populated.
	existing, _, err := dev.WithCachedSessions(ctx, []string{"web:442"})
	if err != nil {
		t.Fatalf("WithCachedSessions failed: %v", err)
	}
	hasSession, present := existing["web:442"]
	if !present || hasSession {
		t.Fatalf("expected existing[\"web:442\"] = (false, true), got (%v, %v)", hasSession, present)
	}
}

func TestFileStorePrunesMessageSecretsCap(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	fs := New(dir)
	if _, _, err := fs.LoadOrCreateDevice(waLog.Noop); err != nil {
		t.Fatalf("LoadOrCreateDevice failed: %v", err)
	}
	chat := types.JID{User: "123", Server: types.MessengerServer}
	sender := types.JID{User: "456", Server: types.MessengerServer}
	total := maxPersistedAuxiliaryEntries + 50
	for i := 0; i < total; i++ {
		if err := fs.PutMessageSecret(ctx, chat, sender, fmt.Sprintf("m-%d", i), []byte{byte(i)}); err != nil {
			t.Fatalf("PutMessageSecret failed: %v", err)
		}
	}
	fs.mu.Lock()
	got := len(fs.data.MessageSecrets)
	fs.mu.Unlock()
	if got != maxPersistedAuxiliaryEntries {
		t.Fatalf("expected MessageSecrets capped at %d, got %d", maxPersistedAuxiliaryEntries, got)
	}
	if err := fs.Flush(); err != nil {
		t.Fatalf("Flush failed: %v", err)
	}
}

func TestDeleteDeviceCancelsPendingDebounceFlush(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	fs := New(dir)
	dev, _, err := fs.LoadOrCreateDevice(waLog.Noop)
	if err != nil {
		t.Fatal(err)
	}
	if err := fs.PutIdentity(ctx, "peer:1", [32]byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if err := fs.DeleteDevice(ctx, dev); err != nil {
		t.Fatal(err)
	}
	time.Sleep(fileStoreFlushDelay + 150*time.Millisecond)
	if _, err := os.Stat(fs.path); !os.IsNotExist(err) {
		t.Fatalf("expected e2ee-store.json to stay deleted after debounce window, err=%v", err)
	}
}

func TestDebounceDoesNotStarveUnderBurstWrites(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	fs := New(dir)
	if _, _, err := fs.LoadOrCreateDevice(waLog.Noop); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fs.Flush() }()

	// Write every 100ms for 800ms (> fileStoreFlushDelay=500ms); file must appear before burst ends.
	flushed := false
	for i := 0; i < 8; i++ {
		if err := fs.PutIdentity(ctx, fmt.Sprintf("peer:%d", i), [32]byte{byte(i)}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
		if st, err := os.Stat(fs.path); err == nil && st.Size() > 0 {
			flushed = true
			break
		}
	}
	if !flushed {
		t.Fatal("expected debounced flush to fire during sustained write burst")
	}
}
