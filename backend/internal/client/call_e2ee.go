package client

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"go.mau.fi/libsignal/ecc"
	"go.mau.fi/libsignal/keys/identity"
	"go.mau.fi/libsignal/keys/prekey"
	"go.mau.fi/libsignal/protocol"
	"go.mau.fi/libsignal/serialize"
	"go.mau.fi/libsignal/session"
	"go.mau.fi/libsignal/state/record"
	"go.mau.fi/libsignal/util/optional"
)

type callE2EESession struct {
	mu      sync.Mutex
	ser     *serialize.Serializer
	store   *callSignalStore
	txStore *callSignalStore
}

func newCallSignalStore(ser *serialize.Serializer, keys *RTCCallKeys) *callSignalStore {
	return &callSignalStore{
		ser:          ser,
		identityPair: identity.NewKeyPair(identity.NewKey(keys.Identity.PublicKey()), keys.Identity.PrivateKey()),
		preKeys:      make(map[uint32]*record.PreKey),
		signedKeys:   make(map[uint32]*record.SignedPreKey),
		sessions:     make(map[string]*record.Session),
		identities:   make(map[string]*identity.Key),
	}
}

func newCallE2EESession(keys *RTCCallKeys) *callE2EESession {
	ser := serialize.NewProtoBufSerializer()
	st := newCallSignalStore(ser, keys)
	txSt := newCallSignalStore(ser, keys)
	if keys.OneTimePreKey != nil {
		st.preKeys[1] = record.NewPreKey(1, keys.OneTimePreKey, ser.PreKeyRecord)
	}
	if keys.SignedPreKey != nil {
		st.signedKeys[1] = record.NewSignedPreKey(1, 0, keys.SignedPreKey, keys.SignedSig, ser.SignedPreKeyRecord)
	}
	return &callE2EESession{
		ser:     ser,
		store:   st,
		txStore: txSt,
	}
}

func (s *callE2EESession) DecryptE2eeKey(ctx context.Context, payload []byte) (sender string, msgKind string, plaintext []byte, err error) {
	sender, preKeyMsg, signalMsg, err := DecodeE2eeKeyData(payload)
	if err != nil {
		return "", "", nil, fmt.Errorf("decode E2eeKey thrift: %w", err)
	}
	if sender == "" {
		return "", "", nil, errors.New("E2eeKey missing sender")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	addr := protocol.NewSignalAddress(sender, 1)
	builder := session.NewBuilder(s.store, s.store, s.store, s.store, addr, s.ser)
	cipher := session.NewCipher(builder, addr)

	if len(preKeyMsg) > 0 {
		pksm, err := protocol.NewPreKeySignalMessageFromBytes(preKeyMsg, s.ser.PreKeySignalMessage, s.ser.SignalMessage)
		if err != nil {
			return sender, "prekey", nil, fmt.Errorf("parse PreKeySignalMessage: %w", err)
		}
		pt, err := cipher.DecryptMessage(ctx, pksm)
		if err != nil {
			return sender, "prekey", nil, fmt.Errorf("decrypt PreKeySignalMessage: %w", err)
		}
		return sender, "prekey", pt, nil
	}

	if len(signalMsg) > 0 {
		sm, err := protocol.NewSignalMessageFromBytes(signalMsg, s.ser.SignalMessage)
		if err != nil {
			return sender, "signal", nil, fmt.Errorf("parse SignalMessage: %w", err)
		}
		pt, err := cipher.Decrypt(ctx, sm)
		if err != nil && s.txStore != nil {
			txBuilder := session.NewBuilder(s.txStore, s.txStore, s.txStore, s.txStore, addr, s.ser)
			txCipher := session.NewCipher(txBuilder, addr)
			if pt2, err2 := txCipher.Decrypt(ctx, sm); err2 == nil {
				return sender, "signal", pt2, nil
			}
		}
		if err != nil {
			return sender, "signal", nil, fmt.Errorf("decrypt SignalMessage: %w", err)
		}
		return sender, "signal", pt, nil
	}

	return sender, "", nil, errors.New("E2eeKey had neither prekey nor signal message")
}

// EncryptE2eeKey builds a Signal session if needed from peerBundleBytes and encrypts chainKey into an E2eeKey payload.
func (s *callE2EESession) EncryptE2eeKey(
	ctx context.Context,
	selfEndpointID, peerEndpointID string,
	peerBundleBytes, chainKey []byte,
) ([]byte, bool, error) {
	if peerEndpointID == "" {
		return nil, false, errors.New("E2eeKey missing peer endpoint")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	addr := protocol.NewSignalAddress(peerEndpointID, 1)
	txStore := s.txStore
	if txStore == nil {
		txStore = s.store
	}
	builder := session.NewBuilder(txStore, txStore, txStore, txStore, addr, s.ser)

	hasSess, err := txStore.ContainsSession(ctx, addr)
	if err != nil {
		return nil, false, err
	}
	if !hasSess {
		if len(peerBundleBytes) == 0 {
			return nil, false, errors.New("missing peer prekey bundle")
		}
		kb, err := DecodePreKeyBundle(peerBundleBytes)
		if err != nil {
			return nil, false, fmt.Errorf("decode peer prekey bundle: %w", err)
		}
		if len(kb.IdentityKey) == 0 || len(kb.SignedPreKey) == 0 || len(kb.SignedSig) != 64 {
			return nil, false, errors.New("incomplete peer prekey bundle")
		}
		idPub, err := ecc.DecodePoint(kb.IdentityKey, 0)
		if err != nil {
			return nil, false, fmt.Errorf("decode peer identity key: %w", err)
		}
		spkPub, err := ecc.DecodePoint(kb.SignedPreKey, 0)
		if err != nil {
			return nil, false, fmt.Errorf("decode peer signed prekey: %w", err)
		}
		var opkPub ecc.ECPublicKeyable
		var opkID *optional.Uint32
		if len(kb.OneTimePreKey) > 0 {
			opkPub, err = ecc.DecodePoint(kb.OneTimePreKey, 0)
			if err != nil {
				return nil, false, fmt.Errorf("decode peer onetime prekey: %w", err)
			}
			opkID = optional.NewOptionalUint32(uint32(kb.OneTimePreKeyID))
		}
		var sig [64]byte
		copy(sig[:], kb.SignedSig)
		bundle := prekey.NewBundle(
			0,
			1,
			opkID,
			uint32(kb.SignedPreKeyID),
			opkPub,
			spkPub,
			sig,
			identity.NewKey(idPub),
		)
		if err := builder.ProcessBundle(ctx, bundle); err != nil {
			return nil, false, fmt.Errorf("process peer bundle: %w", err)
		}
	}

	cipher := session.NewCipher(builder, addr)
	ct, err := cipher.Encrypt(ctx, chainKey)
	if err != nil {
		return nil, false, fmt.Errorf("encrypt E2eeKey: %w", err)
	}
	isPreKey := ct.Type() == protocol.PREKEY_TYPE
	return EncodeE2eeKeyData(selfEndpointID, ct.Serialize(), isPreKey), isPreKey, nil
}

// EncryptE2eeAck encrypts a Signal-level "ack" back to peerEndpointID on the session established by DecryptE2eeKey.
func (s *callE2EESession) EncryptE2eeAck(ctx context.Context, selfEndpointID, peerEndpointID string) ([]byte, error) {
	if peerEndpointID == "" {
		return nil, errors.New("E2eeKey ack missing peer endpoint")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	addr := protocol.NewSignalAddress(peerEndpointID, 1)
	st := s.store
	if has, err := st.ContainsSession(ctx, addr); err != nil || !has {
		if s.txStore != nil {
			if hasTx, errTx := s.txStore.ContainsSession(ctx, addr); errTx == nil && hasTx {
				st = s.txStore
			} else {
				return nil, errors.New("no signal session for E2eeKey ack")
			}
		} else {
			return nil, errors.New("no signal session for E2eeKey ack")
		}
	}
	builder := session.NewBuilder(st, st, st, st, addr, s.ser)
	cipher := session.NewCipher(builder, addr)
	ct, err := cipher.Encrypt(ctx, []byte("ack"))
	if err != nil {
		return nil, fmt.Errorf("encrypt E2eeKey ack: %w", err)
	}
	return EncodeE2eeKeyData(selfEndpointID, ct.Serialize(), ct.Type() == protocol.PREKEY_TYPE), nil
}

type callSignalStore struct {
	ser          *serialize.Serializer
	identityPair *identity.KeyPair
	preKeys      map[uint32]*record.PreKey
	signedKeys   map[uint32]*record.SignedPreKey
	sessions     map[string]*record.Session
	identities   map[string]*identity.Key
}

func (s *callSignalStore) GetIdentityKeyPair() *identity.KeyPair {
	return s.identityPair
}

func (s *callSignalStore) GetLocalRegistrationID() uint32 {
	return 0
}

func (s *callSignalStore) SaveIdentity(_ context.Context, addr *protocol.SignalAddress, key *identity.Key) error {
	s.identities[addr.String()] = key
	return nil
}

func (s *callSignalStore) IsTrustedIdentity(_ context.Context, _ *protocol.SignalAddress, _ *identity.Key) (bool, error) {
	return true, nil
}

func (s *callSignalStore) LoadPreKey(_ context.Context, id uint32) (*record.PreKey, error) {
	pk, ok := s.preKeys[id]
	if !ok {
		return nil, fmt.Errorf("missing prekey %d", id)
	}
	return pk, nil
}

func (s *callSignalStore) StorePreKey(_ context.Context, id uint32, rec *record.PreKey) error {
	s.preKeys[id] = rec
	return nil
}

func (s *callSignalStore) ContainsPreKey(_ context.Context, id uint32) (bool, error) {
	_, ok := s.preKeys[id]
	return ok, nil
}

func (s *callSignalStore) RemovePreKey(_ context.Context, id uint32) error {
	delete(s.preKeys, id)
	return nil
}

func (s *callSignalStore) LoadSignedPreKey(_ context.Context, id uint32) (*record.SignedPreKey, error) {
	spk, ok := s.signedKeys[id]
	if !ok {
		return nil, fmt.Errorf("missing signed prekey %d", id)
	}
	return spk, nil
}

func (s *callSignalStore) LoadSignedPreKeys(_ context.Context) ([]*record.SignedPreKey, error) {
	out := make([]*record.SignedPreKey, 0, len(s.signedKeys))
	for _, spk := range s.signedKeys {
		out = append(out, spk)
	}
	return out, nil
}

func (s *callSignalStore) StoreSignedPreKey(_ context.Context, id uint32, rec *record.SignedPreKey) error {
	s.signedKeys[id] = rec
	return nil
}

func (s *callSignalStore) ContainsSignedPreKey(_ context.Context, id uint32) (bool, error) {
	_, ok := s.signedKeys[id]
	return ok, nil
}

func (s *callSignalStore) RemoveSignedPreKey(_ context.Context, id uint32) error {
	delete(s.signedKeys, id)
	return nil
}

func (s *callSignalStore) LoadSession(_ context.Context, addr *protocol.SignalAddress) (*record.Session, error) {
	if sess, ok := s.sessions[addr.String()]; ok {
		return sess, nil
	}
	return record.NewSession(s.ser.Session, s.ser.State), nil
}

func (s *callSignalStore) GetSubDeviceSessions(_ context.Context, name string) ([]uint32, error) {
	return nil, nil
}

func (s *callSignalStore) StoreSession(_ context.Context, addr *protocol.SignalAddress, rec *record.Session) error {
	s.sessions[addr.String()] = rec
	return nil
}

func (s *callSignalStore) ContainsSession(_ context.Context, addr *protocol.SignalAddress) (bool, error) {
	_, ok := s.sessions[addr.String()]
	return ok, nil
}

func (s *callSignalStore) DeleteSession(_ context.Context, addr *protocol.SignalAddress) error {
	delete(s.sessions, addr.String())
	return nil
}

func (s *callSignalStore) DeleteAllSessions(_ context.Context) error {
	s.sessions = make(map[string]*record.Session)
	return nil
}
