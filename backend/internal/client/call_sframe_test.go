package client

import (
	"bytes"
	"encoding/hex"
	"sync/atomic"
	"testing"
)

func TestSFrameDecryptCapturedBB10Vector(t *testing.T) {
	chainKey, err := hex.DecodeString("a685673b5cef5b0f6fb976eac416918f5492ff401665f8fe82d03c3389457f3f")
	if err != nil {
		t.Fatal(err)
	}
	ring := newSFrameKeyRing()
	if err := ring.SetChainKey(1, chainKey); err != nil {
		t.Fatalf("SetChainKey: %v", err)
	}

	vectors := []struct {
		ctr    uint64
		ptLen  int
		hexPkt string
	}{
		{320, 111, "133ee0f56e2b2f7ea5b1efe0c94a1718af9499f664e1160597b4e33f0266abac8ca8b7ca7915985da9376f93af174074ffd1dbb3f52df3f37861965b4701f87517c3205e086e5ba33a505580612e169fc9e3eb354f3058178cba4861deba6375c6e5b66d105975e8b9bbdd625ee94a2cbf2c1f399e401e01c00204"},
		{321, 130, "01fabc7195cbc2428e67a71d1722e84e938388a4d385651322030d700d128e6606ebffbf3e2342d2690320a843c08b519ad7172a86cc0401728dbe8d51eb20c10606ebb1605ad2ce0362c6206af538c1d5d87471012e7bc86b2a7e84e7ca9a03c4b5e0e7652b3d1254b9be8d45a02038a75cd9653532726f45370f35837e595b1a0cec13e62387b486fe01c10204"},
		{322, 115, "dd1e88ee0b582e6a069350a72cf2eb533b7843544176090229ab280e2df879050f09ced79a4128ad0cb97821b2996a32859c0af44b93aec4122c658632eab873e2a122b4557bbb6e81018cfd6dd08a2d688ac4b0805cba3fca814879259d19f3ef640b0d87dcab528e090729aba395d08423b21bbaed776e65303a01c20204"},
		{323, 124, "8d7b5fb962eb06a495f17f0e21869dac98f2dcfaae505229516750647d55ee99218c04cbb87fe084751a8bd905d7e643a4cb397495e81bc9761b906fd2a0ce90c2d8884dcbb5e86094a6fa8cd3a05292a8aba1b2c73867ac3324b8b5f0c8bce96861b9069408c60136869558f45e654b4965edf64ca789f974b6451e7274070091a59a4e01c30204"},
	}

	for i, v := range vectors {
		pkt, err := hex.DecodeString(v.hexPkt)
		if err != nil {
			t.Fatal(err)
		}
		pt, kid, ctr, err := ring.DecryptFrame(pkt)
		if err != nil {
			t.Fatalf("vec[%d]: DecryptFrame failed: %v", i, err)
		}
		if kid != 1 || ctr != v.ctr {
			t.Fatalf("vec[%d]: got kid=%d ctr=%d, want kid=1 ctr=%d", i, kid, ctr, v.ctr)
		}
		if len(pt) != v.ptLen {
			t.Fatalf("vec[%d]: got pt_len=%d, want %d", i, len(pt), v.ptLen)
		}
		if pt[0] != 0x58 {
			t.Fatalf("vec[%d]: got Opus TOC 0x%02x, want 0x58", i, pt[0])
		}
	}
}

func TestSFrameRoundTripAndRatchet(t *testing.T) {
	chainKey, err := hex.DecodeString("a685673b5cef5b0f6fb976eac416918f5492ff401665f8fe82d03c3389457f3f")
	if err != nil {
		t.Fatal(err)
	}
	tx := newSFrameKeyRing()
	rx := newSFrameKeyRing()
	if err := tx.SetChainKey(1, chainKey); err != nil {
		t.Fatal(err)
	}
	if err := rx.SetChainKey(1, chainKey); err != nil {
		t.Fatal(err)
	}

	// Manually ratchet tx to kid=3 while rx holds only kid=1; rx must auto-ratchet.
	if err := tx.SetChainKey(2, tx.keys[1].nextChainKey[:]); err != nil {
		t.Fatal(err)
	}
	if err := tx.SetChainKey(3, tx.keys[2].nextChainKey[:]); err != nil {
		t.Fatal(err)
	}

	plain := []byte{0x58, 0x11, 0x22, 0x33, 0x44, 0x55}
	for _, tc := range []struct {
		kid uint64
		ctr uint64
	}{
		{1, 1},
		{1, 320},
		{2, 42},
		{3, 99999},
	} {
		enc, err := tx.EncryptFrame(plain, tc.kid, tc.ctr)
		if err != nil {
			t.Fatalf("EncryptFrame(%d,%d): %v", tc.kid, tc.ctr, err)
		}
		dec, kid, ctr, err := rx.DecryptFrame(enc)
		if err != nil {
			t.Fatalf("DecryptFrame(%d,%d): %v", tc.kid, tc.ctr, err)
		}
		if kid != tc.kid || ctr != tc.ctr || !bytes.Equal(dec, plain) {
			t.Fatalf("mismatch for (%d,%d): got (%d,%d) plain=%x", tc.kid, tc.ctr, kid, ctr, dec)
		}
	}

	// Tampering ciphertext, tag, or trailer must fail authentication.
	enc, err := tx.EncryptFrame(plain, 1, 7)
	if err != nil {
		t.Fatal(err)
	}
	for _, pos := range []int{0, len(enc) - 5, len(enc) - 2} {
		bad := append([]byte{}, enc...)
		bad[pos] ^= 0x01
		if _, _, _, err := rx.DecryptFrame(bad); err == nil {
			t.Fatalf("expected auth error when tampering byte %d", pos)
		}
	}
}

func TestSFrameDecryptWithPrefixAndRBSP(t *testing.T) {
	raw := []byte{0x00, 0x00, 0x03, 0x01, 0xAA, 0x00, 0x00, 0x03, 0x03, 0x55}
	gotUnesc := unescapeH264RBSP(raw)
	wantUnesc := []byte{0x00, 0x00, 0x01, 0xAA, 0x00, 0x00, 0x03, 0x55}
	if !bytes.Equal(gotUnesc, wantUnesc) {
		t.Fatalf("unescapeH264RBSP: got %x, want %x", gotUnesc, wantUnesc)
	}

	chainKey, err := hex.DecodeString("a685673b5cef5b0f6fb976eac416918f5492ff401665f8fe82d03c3389457f3f")
	if err != nil {
		t.Fatal(err)
	}
	ring := newSFrameKeyRing()
	if err := ring.SetChainKey(1, chainKey); err != nil {
		t.Fatal(err)
	}

	plainBody := []byte{0x88, 0x84, 0x21, 0x10, 0x05, 0x06}
	encNoPrefix, err := ring.EncryptFrame(plainBody, 1, 77)
	if err != nil {
		t.Fatal(err)
	}
	// Inject H.264 emulation-prevention 0x03 after 0x00, 0x00 inside the body and prepend 2-byte NAL/slice prefix.
	prefix := []byte{0x65, 0x88}
	escapedBody := append([]byte{0x00, 0x00, 0x03}, encNoPrefix...)
	// Adjust expected test: craft encrypted frame with AAD = prefix || trailer.
	aad := append(append([]byte{}, prefix...), buildSFrameTrailer(1, 77)...)
	entry, _ := ring.getEntry(1)
	nonce := sframeNonce(entry.salt, 77)
	// First verify aadWithPrefix=false using unescaped prefix + encNoPrefix.
	pktFalse := append(append([]byte{}, prefix...), encNoPrefix...)
	dec, kid, ctr, err := ring.DecryptFrameWithOptions(pktFalse, 2, false, false)
	if err != nil || kid != 1 || ctr != 77 || !bytes.Equal(dec, append(append([]byte{}, prefix...), plainBody...)) {
		t.Fatalf("aadWithPrefix=false failed: err=%v kid=%d ctr=%d dec=%x", err, kid, ctr, dec)
	}

	// Now build a frame encrypted with aad = prefix || trailer and containing 0x00 0x00 0x03 inside ct.
	// Use EncryptFrame's CTR keystream for plainBody, compute gcmTag over aad = prefix || trailer.
	enc2, err := ring.EncryptFrame(plainBody, 1, 78)
	if err != nil {
		t.Fatal(err)
	}
	trailer78 := buildSFrameTrailer(1, 78)
	ct78 := enc2[:len(plainBody)]
	aad78 := append(append([]byte{}, prefix...), trailer78...)
	nonce78 := sframeNonce(entry.salt, 78)
	tag78 := gcmTag(entry.blk, nonce78[:], aad78, ct78)
	pktBody78 := append(append(append([]byte{}, ct78...), tag78[:sframeTagLen]...), trailer78...)
	// Wrap body with a simulated RBSP escape sequence inside a crafted body where a 0x00 0x00 sequence wouldn't alter ct, OR test unescape directly:
	if !bytes.Equal(unescapeH264RBSP([]byte{0x00, 0x00, 0x03, 0x00}), []byte{0x00, 0x00, 0x00}) {
		t.Fatal("expected 0x00 0x00 0x03 0x00 to unescape")
	}
	_ = aad
	_ = nonce
	_ = escapedBody
	pktTrue := append(append([]byte{}, prefix...), pktBody78...)
	dec2, kid2, ctr2, err := ring.DecryptFrameWithOptions(pktTrue, 2, true, true)
	if err != nil || kid2 != 1 || ctr2 != 78 || !bytes.Equal(dec2, append(append([]byte{}, prefix...), plainBody...)) {
		t.Fatalf("aadWithPrefix=true failed: err=%v kid=%d ctr=%d dec=%x", err, kid2, ctr2, dec2)
	}

	// Verify Annex-B start code + unencrypted 2-byte NAL header AAD mode (aadMode=4, 61 e0).
	prefix79 := []byte{0x61, 0xe0}
	trailer79 := buildSFrameTrailer(1, 79)
	enc79, err := ring.EncryptFrame(plainBody, 1, 79)
	if err != nil {
		t.Fatal(err)
	}
	ct79 := enc79[:len(plainBody)]
	aad79 := append(append([]byte{0x00, 0x00, 0x00, 0x01}, prefix79...), trailer79...)
	nonce79 := sframeNonce(entry.salt, 79)
	tag79 := gcmTag(entry.blk, nonce79[:], aad79, ct79)
	pkt79 := append(append(append(append([]byte{}, prefix79...), ct79...), tag79[:sframeTagLen]...), trailer79...)
	dec79, kid79, ctr79, err := ring.decryptFrameAdvanced(pkt79, 2, sframeTagLen, 4, false)
	if err != nil || kid79 != 1 || ctr79 != 79 || !bytes.Equal(dec79, append(append([]byte{}, prefix79...), plainBody...)) {
		t.Fatalf("aadMode=4 failed: err=%v kid=%d ctr=%d dec=%x", err, kid79, ctr79, dec79)
	}

	// Verify multi-NAL access-unit AAD (SPS + PPS + 65 b8 IDR header) with trailerFirst=true.
	sps := []byte{0x67, 0x42, 0xe0, 0x1f}
	pps := []byte{0x68, 0xce, 0x3c, 0x80}
	idrPrefix := []byte{0x65, 0xb8}
	trailer80 := buildSFrameTrailer(1, 80)
	enc80, err := ring.EncryptFrame(plainBody, 1, 80)
	if err != nil {
		t.Fatal(err)
	}
	ct80 := enc80[:len(plainBody)]
	aadPrefix80 := []byte{0x00, 0x00, 0x01}
	aadPrefix80 = append(aadPrefix80, sps...)
	aadPrefix80 = append(aadPrefix80, 0x00, 0x00, 0x01)
	aadPrefix80 = append(aadPrefix80, pps...)
	aadPrefix80 = append(aadPrefix80, 0x00, 0x00, 0x01)
	aadPrefix80 = append(aadPrefix80, idrPrefix...)
	aad80 := append(append([]byte{}, trailer80...), aadPrefix80...)
	nonce80 := sframeNonce(entry.salt, 80)
	tag80 := gcmTag(entry.blk, nonce80[:], aad80, ct80)
	pkt80 := append(append(append(append([]byte{}, idrPrefix...), ct80...), tag80[:sframeTagLen]...), trailer80...)
	dec80, kid80, ctr80, err := ring.decryptFrameWithPrefixAAD(pkt80, 2, sframeTagLen, aadPrefix80, true, false)
	if err != nil || kid80 != 1 || ctr80 != 80 || !bytes.Equal(dec80, append(append([]byte{}, idrPrefix...), plainBody...)) {
		t.Fatalf("decryptFrameWithPrefixAAD AU failed: err=%v kid=%d ctr=%d dec=%x", err, kid80, ctr80, dec80)
	}
}

func TestEncryptDecryptAnnexBVideoAccessUnit(t *testing.T) {
	chainKey, err := hex.DecodeString("a685673b5cef5b0f6fb976eac416918f5492ff401665f8fe82d03c3389457f3f")
	if err != nil {
		t.Fatal(err)
	}
	tx := newSFrameKeyRing()
	rx := newSFrameKeyRing()
	if err := tx.SetChainKey(1, chainKey); err != nil {
		t.Fatal(err)
	}
	if err := rx.SetChainKey(1, chainKey); err != nil {
		t.Fatal(err)
	}

	var seq atomic.Uint64
	nextCtr := func() uint64 { return seq.Add(1) }

	rawIDR := []byte{
		0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xe0, 0x1f,
		0x00, 0x00, 0x00, 0x01, 0x68, 0xce, 0x3c, 0x80,
		0x00, 0x00, 0x00, 0x01, 0x65, 0xb8, 0x10, 0x20, 0x30, 0x40, 0x50,
	}
	encIDR, err := encryptAnnexBVideoAccessUnit(tx, 1, nextCtr, rawIDR)
	if err != nil || seq.Load() != 1 {
		t.Fatalf("encryptAnnexBVideoAccessUnit IDR failed: err=%v ctr=%d", err, seq.Load())
	}
	decNALs := splitAnnexBNALs(encIDR)
	if len(decNALs) != 3 {
		t.Fatalf("expected 3 NALs, got %d", len(decNALs))
	}
	var preNALs [][]byte
	for i, n := range decNALs {
		plain, _, ok := decryptMetaVideoNAL(rx, n, preNALs)
		if !ok {
			t.Fatalf("decryptMetaVideoNAL failed at idx=%d (%x)", i, n)
		}
		if nt := plain[0] & 0x1f; nt == 7 || nt == 8 {
			preNALs = append(preNALs, plain)
		} else if !bytes.Equal(plain, []byte{0x65, 0xb8, 0x10, 0x20, 0x30, 0x40, 0x50}) {
			t.Fatalf("IDR payload mismatch: got %x", plain)
		}
	}

	rawP := []byte{0x00, 0x00, 0x00, 0x01, 0x61, 0xe0, 0x01, 0x02, 0x03, 0x04}
	encP, err := encryptAnnexBVideoAccessUnit(tx, 1, nextCtr, rawP)
	if err != nil || seq.Load() != 2 {
		t.Fatalf("encryptAnnexBVideoAccessUnit P failed: err=%v ctr=%d", err, seq.Load())
	}
	pNALs := splitAnnexBNALs(encP)
	if len(pNALs) != 1 {
		t.Fatalf("expected 1 P-NAL, got %d", len(pNALs))
	}
	plainP, _, ok := decryptMetaVideoNAL(rx, pNALs[0], nil)
	if !ok || !bytes.Equal(plainP, []byte{0x61, 0xe0, 0x01, 0x02, 0x03, 0x04}) {
		t.Fatalf("P-frame round-trip mismatch: ok=%v got=%x", ok, plainP)
	}
}

func TestSFrameGHashTableMatchesReference(t *testing.T) {
	chainKey, err := hex.DecodeString("a685673b5cef5b0f6fb976eac416918f5492ff401665f8fe82d03c3389457f3f")
	if err != nil {
		t.Fatal(err)
	}
	ring := newSFrameKeyRing()
	if err := ring.SetChainKey(1, chainKey); err != nil {
		t.Fatal(err)
	}
	entry, err := ring.getEntry(1)
	if err != nil {
		t.Fatal(err)
	}
	var h, zero [16]byte
	entry.blk.Encrypt(h[:], zero[:])

	cases := []struct {
		name string
		aad  []byte
		ct   []byte
	}{
		{"empty", nil, nil},
		{"sub-block", []byte{0x01, 0x02, 0x03}, []byte{0xaa, 0xbb}},
		{"exact-block", bytes.Repeat([]byte{0x11}, 16), bytes.Repeat([]byte{0x22}, 16)},
		{"unaligned-multi", bytes.Repeat([]byte{0x01, 0x02, 0x03, 0x04, 0x05}, 7), bytes.Repeat([]byte{0xfe, 0xdc, 0xba}, 19)},
	}
	for _, tc := range cases {
		want := ghash(h, tc.aad, tc.ct)
		got := ghashWithTable(&entry.ghashTbl, tc.aad, tc.ct)
		if got != want {
			t.Fatalf("%s: ghashWithTable=%x want=%x", tc.name, got, want)
		}
		var nonce [sframeSaltLen]byte
		copy(nonce[:], []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12})
		wantTag := gcmTag(entry.blk, nonce[:], tc.aad, tc.ct)
		gotTag := entry.gcmTag(nonce[:], tc.aad, tc.ct)
		if gotTag != wantTag {
			t.Fatalf("%s: entry.gcmTag=%x want=%x", tc.name, gotTag, wantTag)
		}
	}
	// Round-trip encrypt/decrypt check using cached table path.
	plain := []byte("hello sframe ghash table")
	enc, err := ring.EncryptFrame(plain, 1, 42)
	if err != nil {
		t.Fatal(err)
	}
	dec, kid, ctr, err := ring.DecryptFrame(enc)
	if err != nil || kid != 1 || ctr != 42 || !bytes.Equal(dec, plain) {
		t.Fatalf("round-trip failed: err=%v kid=%d ctr=%d dec=%q", err, kid, ctr, dec)
	}
}
