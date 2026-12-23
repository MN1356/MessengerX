package client

import (
	"context"
	"encoding/hex"
	"testing"

	"go.mau.fi/libsignal/keys/identity"
	"go.mau.fi/libsignal/keys/prekey"
	"go.mau.fi/libsignal/protocol"
	"go.mau.fi/libsignal/session"
	"go.mau.fi/libsignal/util/optional"
)

func TestCallE2EEDecryptRoundTrip(t *testing.T) {
	ctx := context.Background()

	recvKeys, err := GenerateCallKeys()
	if err != nil {
		t.Fatalf("GenerateCallKeys recv: %v", err)
	}
	recv := newCallE2EESession(recvKeys)

	sendKeys, err := GenerateCallKeys()
	if err != nil {
		t.Fatalf("GenerateCallKeys send: %v", err)
	}
	send := newCallE2EESession(sendKeys)

	recvAddr := protocol.NewSignalAddress("self:xyz", 1)
	bundle := prekey.NewBundle(
		0,
		1,
		optional.NewOptionalUint32(1),
		1,
		recvKeys.OneTimePreKey.PublicKey(),
		recvKeys.SignedPreKey.PublicKey(),
		recvKeys.SignedSig,
		identity.NewKey(recvKeys.Identity.PublicKey()),
	)
	sb := session.NewBuilder(send.store, send.store, send.store, send.store, recvAddr, send.ser)
	if err := sb.ProcessBundle(ctx, bundle); err != nil {
		t.Fatalf("ProcessBundle: %v", err)
	}

	sc := session.NewCipher(sb, recvAddr)
	wantPT := []byte("test-sframe-key-material-32bytes")
	ct, err := sc.Encrypt(ctx, wantPT)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if ct.Type() != protocol.PREKEY_TYPE {
		t.Fatalf("expected PREKEY_TYPE, got %d", ct.Type())
	}

	// Wrap in exact E2eeKey Thrift wire structure: #1=sender, #3={#2=Thrift{#1:1, #2:pksm}}
	inner := &compactWriter{}
	inner.writeI64(1, 1)
	inner.writeBytes(2, ct.Serialize())
	inner.stop()

	outer := &compactWriter{}
	outer.writeString(1, "peer:abc")
	outer.writeStruct(3, func(sub *compactWriter) {
		sub.writeBytes(2, inner.b)
		sub.writeI16(3, 2)
		sub.writeI64(4, 1)
		sub.writeString(5, "")
	})
	outer.stop()

	sender, kind, gotPT, err := recv.DecryptE2eeKey(ctx, outer.b)
	if err != nil {
		t.Fatalf("DecryptE2eeKey: %v", err)
	}
	if sender != "peer:abc" || kind != "prekey" {
		t.Fatalf("unexpected metadata: sender=%q kind=%q", sender, kind)
	}
	if string(gotPT) != string(wantPT) {
		t.Fatalf("plaintext mismatch: got %q, want %q", gotPT, wantPT)
	}
}

func TestEncryptE2eeKeyAndCapturedBundleDecode(t *testing.T) {
	// Captured 218B PeerPreKeyBundle from live Meta JoinResponse E2eeState.
	const capturedPeerBundleHex = "2c2600180000180018210506127fce0a171c698e3bad8d68336f47e26d6232a1ff263fdb8fff2855e0d50f1c2c2821051b167aca1816aed3f1d950a0c550a3ffa60c69ad69616577b8290cc7137dec4e15020018406b2d4b3396ebe98884f4e5da6db777b3d782fae3cb27070c0f49754a0cec99ab4d062326b5cbfac9bda59923c2f40ac29cf8ac8bbb4020a5896aae395aa2210f001c2821055e87cf3da9cfb1a735627ae4de337359fb8c019bd77a9d21d722b7f08ee1c46b1502006c2c2600180000180018001c2c28001500001800001c28001500000000"
	rawBundle, err := hex.DecodeString(capturedPeerBundleHex)
	if err != nil {
		t.Fatalf("DecodeString: %v", err)
	}
	parsed, err := DecodePreKeyBundle(rawBundle)
	if err != nil {
		t.Fatalf("DecodePreKeyBundle: %v", err)
	}
	if len(parsed.IdentityKey) != 33 || len(parsed.SignedPreKey) != 33 || len(parsed.SignedSig) != 64 || len(parsed.OneTimePreKey) != 33 {
		t.Fatalf("unexpected decoded lengths: id=%d spk=%d sig=%d opk=%d",
			len(parsed.IdentityKey), len(parsed.SignedPreKey), len(parsed.SignedSig), len(parsed.OneTimePreKey))
	}

	ctx := context.Background()
	recvKeys, _ := GenerateCallKeys()
	sendKeys, _ := GenerateCallKeys()
	recv := newCallE2EESession(recvKeys)
	send := newCallE2EESession(sendKeys)

	chainKey := make([]byte, sframeChainKeyLen)
	for i := range chainKey {
		chainKey[i] = byte(i + 1)
	}

	payload, isPreKey, err := send.EncryptE2eeKey(ctx, "1001:selfTag12345678", "2002:peerTag", encodePreKeyBundle(recvKeys), chainKey)
	if err != nil || !isPreKey {
		t.Fatalf("EncryptE2eeKey: isPreKey=%v err=%v", isPreKey, err)
	}
	sender, kind, gotPT, err := recv.DecryptE2eeKey(ctx, payload)
	if err != nil {
		t.Fatalf("DecryptE2eeKey: %v", err)
	}
	if sender != "1001:selfTag12345678" || kind != "prekey" || string(gotPT) != string(chainKey) {
		t.Fatalf("mismatch sender=%q kind=%q ptLen=%d", sender, kind, len(gotPT))
	}

	pkt := EncodeE2eeKeyDataMessage("ROOM:999", "srv", "12345", "67890", "1001", "2002", 4, payload)
	msg, err := DecodeSignalingMessage(pkt)
	if err != nil {
		t.Fatalf("DecodeSignalingMessage: %v", err)
	}
	if msg.BodyType != 17 || msg.DataTopic != "E2eeKey" || len(msg.DataPayload) != len(payload) {
		t.Fatalf("unexpected DataMessage decode: bodyType=%d topic=%q len=%d", msg.BodyType, msg.DataTopic, len(msg.DataPayload))
	}

	// Verify EncryptE2eeKey still emits PreKeySignalMessage even after DecryptE2eeKey ran first for the same peer.
	recv2 := newCallE2EESession(recvKeys)
	send2 := newCallE2EESession(sendKeys)
	inboundFromRecv, _, err := recv2.EncryptE2eeKey(ctx, "2002:peerTag", "1001:selfTag12345678", encodePreKeyBundle(sendKeys), chainKey)
	if err != nil {
		t.Fatalf("inbound EncryptE2eeKey: %v", err)
	}
	if _, _, _, err := send2.DecryptE2eeKey(ctx, inboundFromRecv); err != nil {
		t.Fatalf("send2 DecryptE2eeKey: %v", err)
	}
	_, stillPreKey, err := send2.EncryptE2eeKey(ctx, "1001:selfTag12345678", "2002:peerTag", encodePreKeyBundle(recvKeys), chainKey)
	if err != nil || !stillPreKey {
		t.Fatalf("expected outbound PreKeySignalMessage after inbound decrypt, got isPreKey=%v err=%v", stillPreKey, err)
	}

	// Verify EncryptE2eeAck round-trip on the session established by DecryptE2eeKey.
	ackPayload, err := send2.EncryptE2eeAck(ctx, "1001:selfTag12345678", "2002:peerTag")
	if err != nil {
		t.Fatalf("EncryptE2eeAck: %v", err)
	}
	ackSender, ackKind, ackPT, err := recv2.DecryptE2eeKey(ctx, ackPayload)
	if err != nil || ackSender != "1001:selfTag12345678" || string(ackPT) != "ack" {
		t.Fatalf("DecryptE2eeKey(ack) mismatch: sender=%q kind=%q pt=%q err=%v", ackSender, ackKind, string(ackPT), err)
	}
}
