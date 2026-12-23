package wastore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/util/keys"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

type persistedDevice struct {
	JID            string `json:"jid,omitempty"`
	LID            string `json:"lid,omitempty"`
	RegistrationID uint32 `json:"registration_id"`
	NoiseKeyPriv   []byte `json:"noise_key_priv"`
	IdentityPriv   []byte `json:"identity_priv"`
	SignedPreKeyID uint32 `json:"signed_pre_key_id"`
	SignedPrePriv  []byte `json:"signed_pre_priv"`
	SignedPreSig   []byte `json:"signed_pre_sig"`
	AdvSecretKey   []byte `json:"adv_secret_key"`
	AccountProto   []byte `json:"account_proto,omitempty"`
	FacebookUUID   string `json:"facebook_uuid,omitempty"`
}

type persistedPreKey struct {
	ID       uint32 `json:"id"`
	Priv     []byte `json:"priv"`
	Uploaded bool   `json:"uploaded"`
}

type persistedSecret struct {
	Sender    string `json:"sender"`
	Secret    []byte `json:"secret"`
	Timestamp int64  `json:"timestamp,omitempty"`
}

type persistedBufferedEvent struct {
	Plaintext  []byte `json:"plaintext,omitempty"`
	InsertTime int64  `json:"insert_time"`
	ServerTime int64  `json:"server_time"`
}

type persistedOutgoingEvent struct {
	ChatJID   string `json:"chat_jid"`
	MessageID string `json:"message_id"`
	Format    string `json:"format"`
	Plaintext []byte `json:"plaintext"`
	Timestamp int64  `json:"timestamp"`
}

type storeData struct {
	Device         *persistedDevice                  `json:"device,omitempty"`
	Identities     map[string][]byte                 `json:"identities,omitempty"`
	Sessions       map[string][]byte                 `json:"sessions,omitempty"`
	PreKeys        map[uint32]*persistedPreKey       `json:"pre_keys,omitempty"`
	NextPreKeyID   uint32                            `json:"next_pre_key_id"`
	SenderKeys     map[string][]byte                 `json:"sender_keys,omitempty"`
	MessageSecrets map[string]*persistedSecret       `json:"message_secrets,omitempty"`
	BufferedEvents map[string]*persistedBufferedEvent `json:"buffered_events,omitempty"`
	OutgoingEvents map[string]*persistedOutgoingEvent `json:"outgoing_events,omitempty"`
}

const (
	maxPersistedAuxiliaryEntries = 2000
	fileStoreFlushDelay          = 500 * time.Millisecond
)

// FileStore implements whatsmeow's DeviceContainer and Signal stores in a single atomic JSON file.
type FileStore struct {
	store.NoopStore
	path       string
	mu         sync.Mutex
	data       storeData
	dirty      bool
	flushTimer *time.Timer
}

var (
	_ store.AllStores       = (*FileStore)(nil)
	_ store.DeviceContainer = (*FileStore)(nil)
)

// New creates a FileStore backed by <dataDir>/e2ee-store.json.
func New(dataDir string) *FileStore {
	return &FileStore{
		NoopStore: store.NoopStore{Error: nil},
		path:      filepath.Join(dataDir, "e2ee-store.json"),
		data:      emptyStoreData(),
	}
}

func emptyStoreData() storeData {
	return storeData{
		Identities:     make(map[string][]byte),
		Sessions:       make(map[string][]byte),
		PreKeys:        make(map[uint32]*persistedPreKey),
		NextPreKeyID:   1,
		SenderKeys:     make(map[string][]byte),
		MessageSecrets: make(map[string]*persistedSecret),
		BufferedEvents: make(map[string]*persistedBufferedEvent),
		OutgoingEvents: make(map[string]*persistedOutgoingEvent),
	}
}

// LoadOrCreateDevice loads the saved whatsmeow Device from disk or creates a fresh one.
func (fs *FileStore) LoadOrCreateDevice(log waLog.Logger) (*store.Device, bool, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if err := fs.loadLocked(); err != nil {
		return nil, false, err
	}
	if fs.data.Device != nil {
		dev, err := fs.decodeDeviceLocked(fs.data.Device, log)
		if err == nil {
			fs.wireDevice(dev)
			return dev, dev.ID == nil || dev.ID.IsEmpty(), nil
		}
	}

	regBytes := make([]byte, 4)
	if _, err := rand.Read(regBytes); err != nil {
		return nil, false, fmt.Errorf("rand regid: %w", err)
	}
	nBig, _ := rand.Int(rand.Reader, big.NewInt(1<<31-1))
	adv := make([]byte, 32)
	if _, err := rand.Read(adv); err != nil {
		return nil, false, fmt.Errorf("rand adv: %w", err)
	}

	idKP := keys.NewKeyPair()
	dev := &store.Device{
		Log:            log,
		NoiseKey:       keys.NewKeyPair(),
		IdentityKey:    idKP,
		SignedPreKey:   idKP.CreateSignedPreKey(1),
		RegistrationID: uint32(nBig.Uint64()),
		AdvSecretKey:   adv,
		FacebookUUID:   uuid.New(),
	}
	fs.wireDevice(dev)
	return dev, true, nil
}

// Clear removes the persisted E2EE store file and resets in-memory maps.
func (fs *FileStore) Clear() error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.stopFlushTimerLocked()
	fs.dirty = false
	fs.data = emptyStoreData()
	err := os.Remove(fs.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Flush synchronously writes any pending debounced state to disk.
func (fs *FileStore) Flush() error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.stopFlushTimerLocked()
	if !fs.dirty {
		return nil
	}
	if err := fs.saveLocked(); err != nil {
		return err
	}
	fs.dirty = false
	return nil
}

func (fs *FileStore) stopFlushTimerLocked() {
	if fs.flushTimer != nil {
		fs.flushTimer.Stop()
		fs.flushTimer = nil
	}
}

func (fs *FileStore) saveDebouncedLocked() error {
	fs.dirty = true
	if fs.flushTimer != nil {
		fs.flushTimer.Stop()
	}
	fs.flushTimer = time.AfterFunc(fileStoreFlushDelay, func() {
		_ = fs.Flush()
	})
	return nil
}

func (fs *FileStore) pruneMapsLocked() bool {
	changed := false
	now := time.Now()
	bufCutoff := now.Add(-14 * 24 * time.Hour).UnixMilli()
	for k, ev := range fs.data.BufferedEvents {
		if ev == nil || ev.InsertTime < bufCutoff {
			delete(fs.data.BufferedEvents, k)
			changed = true
		}
	}
	outCutoff := now.Add(-7 * 24 * time.Hour).UnixMilli()
	for k, ev := range fs.data.OutgoingEvents {
		if ev == nil || ev.Timestamp < outCutoff {
			delete(fs.data.OutgoingEvents, k)
			changed = true
		}
	}
	if len(fs.data.BufferedEvents) > maxPersistedAuxiliaryEntries {
		type kv struct {
			k string
			t int64
		}
		items := make([]kv, 0, len(fs.data.BufferedEvents))
		for k, v := range fs.data.BufferedEvents {
			items = append(items, kv{k: k, t: v.InsertTime})
		}
		sort.Slice(items, func(i, j int) bool { return items[i].t < items[j].t })
		for i := 0; i < len(items)-maxPersistedAuxiliaryEntries; i++ {
			delete(fs.data.BufferedEvents, items[i].k)
		}
		changed = true
	}
	if len(fs.data.OutgoingEvents) > maxPersistedAuxiliaryEntries {
		type kv struct {
			k string
			t int64
		}
		items := make([]kv, 0, len(fs.data.OutgoingEvents))
		for k, v := range fs.data.OutgoingEvents {
			items = append(items, kv{k: k, t: v.Timestamp})
		}
		sort.Slice(items, func(i, j int) bool { return items[i].t < items[j].t })
		for i := 0; i < len(items)-maxPersistedAuxiliaryEntries; i++ {
			delete(fs.data.OutgoingEvents, items[i].k)
		}
		changed = true
	}
	if len(fs.data.MessageSecrets) > maxPersistedAuxiliaryEntries {
		type kv struct {
			k string
			t int64
		}
		items := make([]kv, 0, len(fs.data.MessageSecrets))
		for k, v := range fs.data.MessageSecrets {
			var ts int64
			if v != nil {
				ts = v.Timestamp
			}
			items = append(items, kv{k: k, t: ts})
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].t != items[j].t {
				return items[i].t < items[j].t
			}
			return items[i].k < items[j].k
		})
		for i := 0; i < len(items)-maxPersistedAuxiliaryEntries; i++ {
			delete(fs.data.MessageSecrets, items[i].k)
		}
		changed = true
	}
	return changed
}

func (fs *FileStore) wireDevice(dev *store.Device) {
	dev.SetAllStores(fs)
	dev.LIDs = fs
	dev.Container = fs
	dev.Initialized = true
}

func (fs *FileStore) loadLocked() error {
	raw, err := os.ReadFile(fs.path)
	if errors.Is(err, os.ErrNotExist) {
		fs.data = emptyStoreData()
		return nil
	}
	if err != nil {
		return fmt.Errorf("read e2ee store: %w", err)
	}
	d := emptyStoreData()
	if err := json.Unmarshal(raw, &d); err != nil {
		return fmt.Errorf("decode e2ee store: %w", err)
	}
	if d.Identities == nil {
		d.Identities = make(map[string][]byte)
	}
	if d.Sessions == nil {
		d.Sessions = make(map[string][]byte)
	}
	if d.PreKeys == nil {
		d.PreKeys = make(map[uint32]*persistedPreKey)
	}
	if d.NextPreKeyID == 0 {
		d.NextPreKeyID = 1
	}
	if d.SenderKeys == nil {
		d.SenderKeys = make(map[string][]byte)
	}
	if d.MessageSecrets == nil {
		d.MessageSecrets = make(map[string]*persistedSecret)
	}
	if d.BufferedEvents == nil {
		d.BufferedEvents = make(map[string]*persistedBufferedEvent)
	}
	if d.OutgoingEvents == nil {
		d.OutgoingEvents = make(map[string]*persistedOutgoingEvent)
	}
	fs.data = d
	if fs.pruneMapsLocked() {
		fs.dirty = true
	}
	return nil
}

func (fs *FileStore) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(fs.path), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(fs.data)
	if err != nil {
		return err
	}
	tmp := fs.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, fs.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (fs *FileStore) decodeDeviceLocked(pd *persistedDevice, log waLog.Logger) (*store.Device, error) {
	if len(pd.NoiseKeyPriv) != 32 || len(pd.IdentityPriv) != 32 || len(pd.SignedPrePriv) != 32 || len(pd.SignedPreSig) != 64 {
		return nil, errors.New("corrupt persisted device keys")
	}
	dev := &store.Device{
		Log:            log,
		RegistrationID: pd.RegistrationID,
		NoiseKey:       keys.NewKeyPairFromPrivateKey(*(*[32]byte)(pd.NoiseKeyPriv)),
		IdentityKey:    keys.NewKeyPairFromPrivateKey(*(*[32]byte)(pd.IdentityPriv)),
		SignedPreKey: &keys.PreKey{
			KeyPair:   *keys.NewKeyPairFromPrivateKey(*(*[32]byte)(pd.SignedPrePriv)),
			KeyID:     pd.SignedPreKeyID,
			Signature: (*[64]byte)(pd.SignedPreSig),
		},
		AdvSecretKey: append([]byte(nil), pd.AdvSecretKey...),
	}
	if pd.JID != "" {
		jid, err := types.ParseJID(pd.JID)
		if err == nil {
			dev.ID = &jid
		}
	}
	if pd.LID != "" {
		if lid, err := types.ParseJID(pd.LID); err == nil {
			dev.LID = lid
		}
	}
	if pd.FacebookUUID != "" {
		if u, err := uuid.Parse(pd.FacebookUUID); err == nil {
			dev.FacebookUUID = u
		}
	}
	if len(pd.AccountProto) > 0 {
		var acc waAdv.ADVSignedDeviceIdentity
		if err := proto.Unmarshal(pd.AccountProto, &acc); err == nil {
			dev.Account = &acc
		}
	}
	return dev, nil
}

func (fs *FileStore) PutDevice(_ context.Context, dev *store.Device) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if dev == nil || dev.ID == nil {
		return errors.New("device JID must be set")
	}
	var accBytes []byte
	if dev.Account != nil {
		accBytes, _ = proto.Marshal(dev.Account)
	}
	fs.data.Device = &persistedDevice{
		JID:            dev.ID.String(),
		LID:            dev.LID.String(),
		RegistrationID: dev.RegistrationID,
		NoiseKeyPriv:   append([]byte(nil), dev.NoiseKey.Priv[:]...),
		IdentityPriv:   append([]byte(nil), dev.IdentityKey.Priv[:]...),
		SignedPreKeyID: dev.SignedPreKey.KeyID,
		SignedPrePriv:  append([]byte(nil), dev.SignedPreKey.Priv[:]...),
		SignedPreSig:   append([]byte(nil), dev.SignedPreKey.Signature[:]...),
		AdvSecretKey:   append([]byte(nil), dev.AdvSecretKey...),
		AccountProto:   accBytes,
		FacebookUUID:   dev.FacebookUUID.String(),
	}
	fs.wireDevice(dev)
	fs.stopFlushTimerLocked()
	if err := fs.saveLocked(); err != nil {
		return err
	}
	fs.dirty = false
	return nil
}

func (fs *FileStore) DeleteDevice(_ context.Context, _ *store.Device) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.data = emptyStoreData()
	err := os.Remove(fs.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// IdentityStore

func (fs *FileStore) PutIdentity(_ context.Context, address string, key [32]byte) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.data.Identities[address] = append([]byte(nil), key[:]...)
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) DeleteAllIdentities(_ context.Context, phone string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	prefix := phone + ":"
	for k := range fs.data.Identities {
		if k == phone || strings.HasPrefix(k, prefix) || strings.HasPrefix(k, phone+".") || strings.HasPrefix(k, phone+"@") {
			delete(fs.data.Identities, k)
		}
	}
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) DeleteIdentity(_ context.Context, address string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	delete(fs.data.Identities, address)
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) IsTrustedIdentity(_ context.Context, address string, key [32]byte) (bool, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	existing, ok := fs.data.Identities[address]
	if !ok {
		return true, nil
	}
	if len(existing) != 32 {
		return false, nil
	}
	return *(*[32]byte)(existing) == key, nil
}

// SessionStore

func (fs *FileStore) GetSession(_ context.Context, address string) ([]byte, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	b, ok := fs.data.Sessions[address]
	if !ok {
		return nil, nil
	}
	return append([]byte(nil), b...), nil
}

func (fs *FileStore) HasSession(_ context.Context, address string) (bool, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	_, ok := fs.data.Sessions[address]
	return ok, nil
}

func (fs *FileStore) GetManySessions(_ context.Context, addresses []string) (map[string][]byte, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	out := make(map[string][]byte, len(addresses))
	for _, a := range addresses {
		if b, ok := fs.data.Sessions[a]; ok {
			out[a] = append([]byte(nil), b...)
		} else {
			out[a] = nil
		}
	}
	return out, nil
}

func (fs *FileStore) PutSession(_ context.Context, address string, session []byte) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.data.Sessions[address] = append([]byte(nil), session...)
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) PutManySessions(_ context.Context, sessions map[string][]byte) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	for k, v := range sessions {
		fs.data.Sessions[k] = append([]byte(nil), v...)
	}
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) DeleteAllSessions(_ context.Context, phone string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	for k := range fs.data.Sessions {
		if k == phone || strings.HasPrefix(k, phone+":") || strings.HasPrefix(k, phone+".") || strings.HasPrefix(k, phone+"@") {
			delete(fs.data.Sessions, k)
		}
	}
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) DeleteSession(_ context.Context, address string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	delete(fs.data.Sessions, address)
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) MigratePNToLID(_ context.Context, _, _ types.JID) error {
	return nil
}

// PreKeyStore

func (fs *FileStore) GetOrGenPreKeys(_ context.Context, count uint32) ([]*keys.PreKey, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	var out []*keys.PreKey
	for _, pk := range fs.data.PreKeys {
		if !pk.Uploaded && len(pk.Priv) == 32 {
			out = append(out, &keys.PreKey{
				KeyPair: *keys.NewKeyPairFromPrivateKey(*(*[32]byte)(pk.Priv)),
				KeyID:   pk.ID,
			})
			if uint32(len(out)) >= count {
				return out, nil
			}
		}
	}
	changed := false
	for uint32(len(out)) < count {
		id := fs.data.NextPreKeyID
		fs.data.NextPreKeyID++
		nk := keys.NewPreKey(id)
		fs.data.PreKeys[id] = &persistedPreKey{
			ID:       id,
			Priv:     append([]byte(nil), nk.Priv[:]...),
			Uploaded: false,
		}
		out = append(out, nk)
		changed = true
	}
	if changed {
		if err := fs.saveDebouncedLocked(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (fs *FileStore) GenOnePreKey(_ context.Context) (*keys.PreKey, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	id := fs.data.NextPreKeyID
	fs.data.NextPreKeyID++
	nk := keys.NewPreKey(id)
	fs.data.PreKeys[id] = &persistedPreKey{
		ID:       id,
		Priv:     append([]byte(nil), nk.Priv[:]...),
		Uploaded: false,
	}
	if err := fs.saveDebouncedLocked(); err != nil {
		return nil, err
	}
	return nk, nil
}

func (fs *FileStore) GetPreKey(_ context.Context, id uint32) (*keys.PreKey, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	pk, ok := fs.data.PreKeys[id]
	if !ok || len(pk.Priv) != 32 {
		return nil, nil
	}
	return &keys.PreKey{
		KeyPair: *keys.NewKeyPairFromPrivateKey(*(*[32]byte)(pk.Priv)),
		KeyID:   pk.ID,
	}, nil
}

func (fs *FileStore) RemovePreKey(_ context.Context, id uint32) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	delete(fs.data.PreKeys, id)
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) MarkPreKeysAsUploaded(_ context.Context, upToID uint32) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	for id, pk := range fs.data.PreKeys {
		if id <= upToID {
			pk.Uploaded = true
		}
	}
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) UploadedPreKeyCount(_ context.Context) (int, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	count := 0
	for _, pk := range fs.data.PreKeys {
		if pk.Uploaded {
			count++
		}
	}
	return count, nil
}

// SenderKeyStore

func senderKeyMapKey(group, user string) string {
	return group + "|" + user
}

func (fs *FileStore) PutSenderKey(_ context.Context, group, user string, session []byte) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.data.SenderKeys[senderKeyMapKey(group, user)] = append([]byte(nil), session...)
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) GetSenderKey(_ context.Context, group, user string) ([]byte, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	b, ok := fs.data.SenderKeys[senderKeyMapKey(group, user)]
	if !ok {
		return nil, nil
	}
	return append([]byte(nil), b...), nil
}

// MsgSecretStore

func msgSecretKey(chat, sender types.JID, id types.MessageID) string {
	return chat.String() + "|" + sender.String() + "|" + id
}

func (fs *FileStore) PutMessageSecrets(_ context.Context, inserts []store.MessageSecretInsert) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	now := time.Now().UnixMilli()
	for _, ins := range inserts {
		k := msgSecretKey(ins.Chat, ins.Sender, ins.ID)
		fs.data.MessageSecrets[k] = &persistedSecret{
			Sender:    ins.Sender.String(),
			Secret:    append([]byte(nil), ins.Secret...),
			Timestamp: now,
		}
	}
	fs.pruneMapsLocked()
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) PutMessageSecret(_ context.Context, chat, sender types.JID, id types.MessageID, secret []byte) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	k := msgSecretKey(chat, sender, id)
	fs.data.MessageSecrets[k] = &persistedSecret{
		Sender:    sender.String(),
		Secret:    append([]byte(nil), secret...),
		Timestamp: time.Now().UnixMilli(),
	}
	fs.pruneMapsLocked()
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) GetMessageSecret(_ context.Context, chat, sender types.JID, id types.MessageID) ([]byte, types.JID, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	k := msgSecretKey(chat, sender, id)
	ps, ok := fs.data.MessageSecrets[k]
	if !ok {
		return nil, types.EmptyJID, nil
	}
	sJID, _ := types.ParseJID(ps.Sender)
	return append([]byte(nil), ps.Secret...), sJID, nil
}

// EventBuffer

func (fs *FileStore) DoDecryptionTxn(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func (fs *FileStore) GetBufferedEvent(_ context.Context, ciphertextHash [32]byte) (*store.BufferedEvent, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	ev, ok := fs.data.BufferedEvents[hex.EncodeToString(ciphertextHash[:])]
	if !ok {
		return nil, nil
	}
	return &store.BufferedEvent{
		Plaintext:  append([]byte(nil), ev.Plaintext...),
		InsertTime: time.UnixMilli(ev.InsertTime),
		ServerTime: time.Unix(ev.ServerTime, 0),
	}, nil
}

func (fs *FileStore) PutBufferedEvent(_ context.Context, ciphertextHash [32]byte, plaintext []byte, serverTimestamp time.Time) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.data.BufferedEvents[hex.EncodeToString(ciphertextHash[:])] = &persistedBufferedEvent{
		Plaintext:  append([]byte(nil), plaintext...),
		InsertTime: time.Now().UnixMilli(),
		ServerTime: serverTimestamp.Unix(),
	}
	fs.pruneMapsLocked()
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) ClearBufferedEventPlaintext(_ context.Context, ciphertextHash [32]byte) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if ev, ok := fs.data.BufferedEvents[hex.EncodeToString(ciphertextHash[:])]; ok {
		ev.Plaintext = nil
		return fs.saveDebouncedLocked()
	}
	return nil
}

func (fs *FileStore) DeleteOldBufferedHashes(_ context.Context) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	cutoff := time.Now().Add(-14 * 24 * time.Hour).UnixMilli()
	changed := false
	for k, ev := range fs.data.BufferedEvents {
		if ev.InsertTime < cutoff {
			delete(fs.data.BufferedEvents, k)
			changed = true
		}
	}
	if changed {
		return fs.saveDebouncedLocked()
	}
	return nil
}

func outgoingEventKey(chatJID types.JID, id types.MessageID) string {
	return chatJID.String() + "|" + id
}

func (fs *FileStore) GetOutgoingEvent(_ context.Context, chatJID, altChatJID types.JID, id types.MessageID) (string, []byte, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if ev, ok := fs.data.OutgoingEvents[outgoingEventKey(chatJID, id)]; ok {
		return ev.Format, append([]byte(nil), ev.Plaintext...), nil
	}
	if !altChatJID.IsEmpty() {
		if ev, ok := fs.data.OutgoingEvents[outgoingEventKey(altChatJID, id)]; ok {
			return ev.Format, append([]byte(nil), ev.Plaintext...), nil
		}
	}
	return "", nil, sql.ErrNoRows
}

func (fs *FileStore) AddOutgoingEvent(_ context.Context, chatJID types.JID, id types.MessageID, format string, plaintext []byte) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	fs.data.OutgoingEvents[outgoingEventKey(chatJID, id)] = &persistedOutgoingEvent{
		ChatJID:   chatJID.String(),
		MessageID: id,
		Format:    format,
		Plaintext: append([]byte(nil), plaintext...),
		Timestamp: time.Now().UnixMilli(),
	}
	fs.pruneMapsLocked()
	return fs.saveDebouncedLocked()
}

func (fs *FileStore) DeleteOldOutgoingEvents(_ context.Context) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	cutoff := time.Now().Add(-7 * 24 * time.Hour).UnixMilli()
	changed := false
	for k, ev := range fs.data.OutgoingEvents {
		if ev.Timestamp < cutoff {
			delete(fs.data.OutgoingEvents, k)
			changed = true
		}
	}
	if changed {
		return fs.saveDebouncedLocked()
	}
	return nil
}
