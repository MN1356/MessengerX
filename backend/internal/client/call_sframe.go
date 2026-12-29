package client

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
)

const (
	sframeAES128KeyLen = 16
	sframeSaltLen      = 12
	sframeChainKeyLen  = 32
	sframeTagLen       = 8
	sframeMaxRatchet   = 32
)

type ghashFieldElem struct {
	hi uint64
	lo uint64
}

var ghashRed [256]uint64

func init() {
	for i := 0; i < 256; i++ {
		var hi uint64
		lo := uint64(i)
		for b := 0; b < 8; b++ {
			lsb := lo & 1
			lo = (lo >> 1) | (hi << 63)
			hi >>= 1
			if lsb != 0 {
				hi ^= 0xe100000000000000
			}
		}
		ghashRed[i] = hi
	}
}

func ghashDouble(e ghashFieldElem) ghashFieldElem {
	lsb := e.lo & 1
	e.lo = (e.lo >> 1) | (e.hi << 63)
	e.hi >>= 1
	if lsb != 0 {
		e.hi ^= 0xe100000000000000
	}
	return e
}

func makeGHashTable(h [16]byte) [256]ghashFieldElem {
	var tbl [256]ghashFieldElem
	v := ghashFieldElem{
		hi: binary.BigEndian.Uint64(h[0:8]),
		lo: binary.BigEndian.Uint64(h[8:16]),
	}
	// tbl[0x80] = H, tbl[0x40] = H*x, ..., tbl[0x01] = H*x^7.
	for bit := uint(7); ; bit-- {
		tbl[1<<bit] = v
		if bit == 0 {
			break
		}
		v = ghashDouble(v)
	}
	for b := 1; b < 256; b++ {
		low := b & -b
		if low != b {
			prev := tbl[b^low]
			cur := tbl[low]
			tbl[b] = ghashFieldElem{hi: prev.hi ^ cur.hi, lo: prev.lo ^ cur.lo}
		}
	}
	return tbl
}

type sframeKeyEntry struct {
	blk          cipher.Block
	salt         [sframeSaltLen]byte
	nextChainKey [sframeChainKeyLen]byte
	ghashTbl     [256]ghashFieldElem
}

// sframeKeyRing maintains Meta SFrame AES-128-GCM-64 keys indexed by key ID.
type sframeKeyRing struct {
	mu        sync.Mutex
	keys      map[uint64]*sframeKeyEntry
	latestKID uint64
	hasKey    bool
}

func newSFrameKeyRing() *sframeKeyRing {
	return &sframeKeyRing{
		keys: make(map[uint64]*sframeKeyEntry),
	}
}

// HasKey reports whether at least one SFrame key has been installed.
func (r *sframeKeyRing) HasKey() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	ok := r.hasKey
	r.mu.Unlock()
	return ok
}

// SetChainKey derives and stores AES-128-GCM key, 12-byte salt, and next ratchet key for kid.
func (r *sframeKeyRing) SetChainKey(kid uint64, chainKey []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.setChainKeyLocked(kid, chainKey)
}

// SetNextChainKey stores chainKey under latestKID+1 (or kid=1 if empty) and returns the assigned kid.
func (r *sframeKeyRing) SetNextChainKey(chainKey []byte) (uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	kid := uint64(1)
	if r.hasKey {
		kid = r.latestKID + 1
	}
	if err := r.setChainKeyLocked(kid, chainKey); err != nil {
		return 0, err
	}
	return kid, nil
}

func (r *sframeKeyRing) setChainKeyLocked(kid uint64, chainKey []byte) error {
	if len(chainKey) != sframeChainKeyLen {
		return fmt.Errorf("sframe chain key must be %d bytes, got %d", sframeChainKeyLen, len(chainKey))
	}
	prk := hkdfExtract(nil, chainKey)
	okm := hkdfExpand(prk, nil, sframeAES128KeyLen+sframeSaltLen+sframeChainKeyLen)
	blk, err := aes.NewCipher(okm[:sframeAES128KeyLen])
	if err != nil {
		return err
	}
	var h, zero [16]byte
	blk.Encrypt(h[:], zero[:])
	entry := &sframeKeyEntry{
		blk:      blk,
		ghashTbl: makeGHashTable(h),
	}
	copy(entry.salt[:], okm[sframeAES128KeyLen:sframeAES128KeyLen+sframeSaltLen])
	copy(entry.nextChainKey[:], okm[sframeAES128KeyLen+sframeSaltLen:])
	r.keys[kid] = entry
	if !r.hasKey || kid >= r.latestKID {
		r.latestKID = kid
		r.hasKey = true
	}
	return nil
}

func (r *sframeKeyRing) getEntry(kid uint64) (*sframeKeyEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.keys[kid]; ok {
		return e, nil
	}
	if !r.hasKey {
		return nil, errors.New("sframe keyring empty")
	}
	if kid <= r.latestKID || kid-r.latestKID > sframeMaxRatchet {
		return nil, fmt.Errorf("sframe unknown key id %d (latest %d)", kid, r.latestKID)
	}
	for cur := r.latestKID; cur < kid; cur++ {
		prev := r.keys[cur]
		if prev == nil {
			return nil, fmt.Errorf("sframe missing intermediate key id %d", cur)
		}
		if err := r.setChainKeyLocked(cur+1, prev.nextChainKey[:]); err != nil {
			return nil, err
		}
	}
	return r.keys[kid], nil
}

// DecryptFrame verifies and decrypts a Meta SFrame media frame (trailer format + AES-128-GCM-64).
func (r *sframeKeyRing) DecryptFrame(pkt []byte) ([]byte, uint64, uint64, error) {
	return r.DecryptFrameWithOptions(pkt, 0, false, false)
}

// unescapeH264RBSP removes H.264 NAL emulation-prevention bytes (0x00 0x00 0x03 -> 0x00 0x00).
func unescapeH264RBSP(in []byte) []byte {
	var out []byte
	zeros := 0
	for i, b := range in {
		if b == 0x03 && zeros >= 2 {
			if out == nil {
				out = make([]byte, i, len(in)-1)
				copy(out, in[:i])
			}
			zeros = 0
			continue
		}
		if out != nil {
			out = append(out, b)
		}
		if b == 0x00 {
			zeros++
		} else {
			zeros = 0
		}
	}
	if out == nil {
		return in
	}
	return out
}

// DecryptFrameWithOptions verifies and decrypts a Meta SFrame media frame with optional unencrypted H.264 prefix and RBSP unescaping.
func (r *sframeKeyRing) DecryptFrameWithOptions(pkt []byte, prefixLen int, aadWithPrefix bool, unescapeRBSP bool) ([]byte, uint64, uint64, error) {
	aadMode := 0
	if aadWithPrefix {
		aadMode = 1
	}
	return r.decryptFrameAdvanced(pkt, prefixLen, sframeTagLen, aadMode, unescapeRBSP)
}

func (r *sframeKeyRing) decryptFrameAdvanced(pkt []byte, prefixLen, tagLen, aadMode int, unescapeRBSP bool) ([]byte, uint64, uint64, error) {
	if !r.HasKey() {
		return nil, 0, 0, errors.New("sframe keyring empty")
	}
	if prefixLen < 0 || prefixLen >= len(pkt) {
		return nil, 0, 0, errors.New("sframe invalid prefix length")
	}
	prefix := pkt[:prefixLen]
	body := pkt[prefixLen:]
	if unescapeRBSP {
		body = unescapeH264RBSP(body)
	}
	kid, ctr, tlen, err := parseSFrameTrailer(body)
	if err != nil {
		return nil, 0, 0, err
	}
	entry, err := r.getEntry(kid)
	if err != nil {
		return nil, kid, ctr, err
	}
	return decryptPreparedAdvanced(prefix, body, entry, kid, ctr, tlen, tagLen, aadMode)
}

func decryptPreparedAdvanced(prefix, body []byte, entry *sframeKeyEntry, kid, ctr uint64, tlen, tagLen, aadMode int) ([]byte, uint64, uint64, error) {
	if tagLen <= 0 {
		tagLen = sframeTagLen
	}
	prefixLen := len(prefix)
	ctAndTag := body[:len(body)-tlen]
	if len(ctAndTag) < tagLen {
		return nil, kid, ctr, errors.New("sframe frame shorter than tag")
	}
	ct := ctAndTag[:len(ctAndTag)-tagLen]
	tag := ctAndTag[len(ctAndTag)-tagLen:]
	trailer := body[len(body)-tlen:]

	var aad []byte
	startCode4 := []byte{0x00, 0x00, 0x00, 0x01}
	startCode3 := []byte{0x00, 0x00, 0x01}
	switch aadMode {
	case 1: // prefix + trailer
		aad = make([]byte, 0, prefixLen+len(trailer))
		aad = append(aad, prefix...)
		aad = append(aad, trailer...)
	case 2: // trailer + prefix
		aad = make([]byte, 0, len(trailer)+prefixLen)
		aad = append(aad, trailer...)
		aad = append(aad, prefix...)
	case 3: // empty AAD
		aad = nil
	case 4: // 00000001 + prefix + trailer (Annex-B frame header + trailer)
		aad = make([]byte, 0, 4+prefixLen+len(trailer))
		aad = append(aad, startCode4...)
		aad = append(aad, prefix...)
		aad = append(aad, trailer...)
	case 5: // trailer + 00000001 + prefix
		aad = make([]byte, 0, len(trailer)+4+prefixLen)
		aad = append(aad, trailer...)
		aad = append(aad, startCode4...)
		aad = append(aad, prefix...)
	case 6: // 000001 + prefix + trailer
		aad = make([]byte, 0, 3+prefixLen+len(trailer))
		aad = append(aad, startCode3...)
		aad = append(aad, prefix...)
		aad = append(aad, trailer...)
	case 7: // trailer + 000001 + prefix
		aad = make([]byte, 0, len(trailer)+3+prefixLen)
		aad = append(aad, trailer...)
		aad = append(aad, startCode3...)
		aad = append(aad, prefix...)
	case 8: // 00000001 + prefix (without trailer)
		aad = make([]byte, 0, 4+prefixLen)
		aad = append(aad, startCode4...)
		aad = append(aad, prefix...)
	case 9: // prefix only
		aad = prefix
	case 10: // trailer body without trailing length byte
		aad = trailer[:len(trailer)-1]
	case 11: // prefix + trailer body
		aad = make([]byte, 0, prefixLen+len(trailer)-1)
		aad = append(aad, prefix...)
		aad = append(aad, trailer[:len(trailer)-1]...)
	case 12: // 00000001 + prefix + trailer body
		aad = make([]byte, 0, 4+prefixLen+len(trailer)-1)
		aad = append(aad, startCode4...)
		aad = append(aad, prefix...)
		aad = append(aad, trailer[:len(trailer)-1]...)
	default: // 0: trailer only
		aad = trailer
	}

	nonce := sframeNonce(entry.salt, ctr)
	expected := entry.gcmTag(nonce[:], aad, ct)
	if subtle.ConstantTimeCompare(expected[:tagLen], tag) != 1 {
		return nil, kid, ctr, errors.New("sframe authentication failed")
	}

	var ctrBlk [16]byte
	copy(ctrBlk[:sframeSaltLen], nonce[:])
	binary.BigEndian.PutUint32(ctrBlk[sframeSaltLen:], 2)
	out := make([]byte, prefixLen+len(ct))
	copy(out, prefix)
	cipher.NewCTR(entry.blk, ctrBlk[:]).XORKeyStream(out[prefixLen:], ct)
	return out, kid, ctr, nil
}

func (r *sframeKeyRing) decryptFrameWithPrefixAAD(pkt []byte, prefixLen, tagLen int, aadPrefix []byte, trailerFirst, unescapeRBSP bool) ([]byte, uint64, uint64, error) {
	if !r.HasKey() {
		return nil, 0, 0, errors.New("sframe keyring empty")
	}
	if prefixLen < 0 || prefixLen >= len(pkt) {
		return nil, 0, 0, errors.New("sframe invalid prefix length")
	}
	prefix := pkt[:prefixLen]
	body := pkt[prefixLen:]
	if unescapeRBSP {
		body = unescapeH264RBSP(body)
	}
	kid, ctr, tlen, err := parseSFrameTrailer(body)
	if err != nil {
		return nil, 0, 0, err
	}
	entry, err := r.getEntry(kid)
	if err != nil {
		return nil, kid, ctr, err
	}
	return decryptPreparedWithPrefixAAD(prefix, body, entry, kid, ctr, tlen, tagLen, aadPrefix, trailerFirst)
}

func decryptPreparedWithPrefixAAD(prefix, body []byte, entry *sframeKeyEntry, kid, ctr uint64, tlen, tagLen int, aadPrefix []byte, trailerFirst bool) ([]byte, uint64, uint64, error) {
	if tagLen <= 0 {
		tagLen = sframeTagLen
	}
	prefixLen := len(prefix)
	ctAndTag := body[:len(body)-tlen]
	if len(ctAndTag) < tagLen {
		return nil, kid, ctr, errors.New("sframe frame shorter than tag")
	}
	ct := ctAndTag[:len(ctAndTag)-tagLen]
	tag := ctAndTag[len(ctAndTag)-tagLen:]
	trailer := body[len(body)-tlen:]

	aad := make([]byte, 0, len(trailer)+len(aadPrefix))
	if trailerFirst {
		aad = append(aad, trailer...)
		aad = append(aad, aadPrefix...)
	} else {
		aad = append(aad, aadPrefix...)
		aad = append(aad, trailer...)
	}

	nonce := sframeNonce(entry.salt, ctr)
	expected := entry.gcmTag(nonce[:], aad, ct)
	if subtle.ConstantTimeCompare(expected[:tagLen], tag) != 1 {
		return nil, kid, ctr, errors.New("sframe authentication failed")
	}

	var ctrBlk [16]byte
	copy(ctrBlk[:sframeSaltLen], nonce[:])
	binary.BigEndian.PutUint32(ctrBlk[sframeSaltLen:], 2)
	out := make([]byte, prefixLen+len(ct))
	copy(out, prefix)
	cipher.NewCTR(entry.blk, ctrBlk[:]).XORKeyStream(out[prefixLen:], ct)
	return out, kid, ctr, nil
}

// EncryptFrame seals a plaintext media frame with Meta SFrame (AES-128-GCM-64 + trailing varint footer).
func (r *sframeKeyRing) EncryptFrame(plaintext []byte, kid uint64, ctr uint64) ([]byte, error) {
	entry, err := r.getEntry(kid)
	if err != nil {
		return nil, err
	}
	trailer := buildSFrameTrailer(kid, ctr)
	nonce := sframeNonce(entry.salt, ctr)

	var ctrBlk [16]byte
	copy(ctrBlk[:sframeSaltLen], nonce[:])
	binary.BigEndian.PutUint32(ctrBlk[sframeSaltLen:], 2)

	out := make([]byte, len(plaintext)+sframeTagLen+len(trailer))
	ct := out[:len(plaintext)]
	cipher.NewCTR(entry.blk, ctrBlk[:]).XORKeyStream(ct, plaintext)
	tag := entry.gcmTag(nonce[:], trailer, ct)
	copy(out[len(plaintext):len(plaintext)+sframeTagLen], tag[:sframeTagLen])
	copy(out[len(plaintext)+sframeTagLen:], trailer)
	return out, nil
}

// EncryptFrameWithPrefixAAD seals a frame leaving pkt[:prefixLen] unencrypted while authenticating
// trailer || aadPrefix (matching Meta's H.264 SFrame layout).
func (r *sframeKeyRing) EncryptFrameWithPrefixAAD(pkt []byte, prefixLen int, aadPrefix []byte, kid, ctr uint64) ([]byte, error) {
	if prefixLen < 0 || prefixLen >= len(pkt) {
		return nil, errors.New("sframe invalid prefix length")
	}
	entry, err := r.getEntry(kid)
	if err != nil {
		return nil, err
	}
	trailer := buildSFrameTrailer(kid, ctr)
	aad := make([]byte, 0, len(trailer)+len(aadPrefix))
	aad = append(aad, trailer...)
	aad = append(aad, aadPrefix...)
	nonce := sframeNonce(entry.salt, ctr)

	var ctrBlk [16]byte
	copy(ctrBlk[:sframeSaltLen], nonce[:])
	binary.BigEndian.PutUint32(ctrBlk[sframeSaltLen:], 2)

	plain := pkt[prefixLen:]
	out := make([]byte, prefixLen+len(plain)+sframeTagLen+len(trailer))
	copy(out[:prefixLen], pkt[:prefixLen])
	ct := out[prefixLen : prefixLen+len(plain)]
	cipher.NewCTR(entry.blk, ctrBlk[:]).XORKeyStream(ct, plain)
	tag := entry.gcmTag(nonce[:], aad, ct)
	copy(out[prefixLen+len(plain):prefixLen+len(plain)+sframeTagLen], tag[:sframeTagLen])
	copy(out[prefixLen+len(plain)+sframeTagLen:], trailer)
	return out, nil
}

func sframeNonce(salt [sframeSaltLen]byte, ctr uint64) [sframeSaltLen]byte {
	var n [sframeSaltLen]byte
	binary.BigEndian.PutUint64(n[4:12], ctr)
	for i := 0; i < sframeSaltLen; i++ {
		n[i] ^= salt[i]
	}
	return n
}

func parseSFrameTrailer(pkt []byte) (kid, ctr uint64, tlen int, err error) {
	if len(pkt) < 3 {
		return 0, 0, 0, errors.New("sframe frame too short")
	}
	tlen = int(pkt[len(pkt)-1])
	if tlen < 3 || tlen > 21 || tlen > len(pkt) {
		return 0, 0, 0, fmt.Errorf("sframe invalid trailer length %d", tlen)
	}
	body := pkt[len(pkt)-tlen : len(pkt)-1]
	kid, n1, ok := readUVarint(body)
	if !ok {
		return 0, 0, 0, errors.New("sframe invalid trailer kid")
	}
	ctr, n2, ok := readUVarint(body[n1:])
	if !ok || n1+n2 != len(body) {
		return 0, 0, 0, errors.New("sframe invalid trailer counter")
	}
	return kid, ctr, tlen, nil
}

func buildSFrameTrailer(kid, ctr uint64) []byte {
	var buf [21]byte
	n := appendUVarint(buf[:0], kid)
	n = appendUVarint(n, ctr)
	n = append(n, byte(len(n)+1))
	out := make([]byte, len(n))
	copy(out, n)
	return out
}

func readUVarint(b []byte) (uint64, int, bool) {
	var v uint64
	var shift uint
	for i := 0; i < len(b) && i < 10; i++ {
		c := b[i]
		v |= uint64(c&0x7f) << shift
		if c&0x80 == 0 {
			return v, i + 1, true
		}
		shift += 7
	}
	return 0, 0, false
}

func appendUVarint(dst []byte, v uint64) []byte {
	for v >= 0x80 {
		dst = append(dst, byte(v)|0x80)
		v >>= 7
	}
	return append(dst, byte(v))
}

func hkdfExtract(salt, ikm []byte) []byte {
	mac := hmac.New(sha256.New, salt)
	mac.Write(ikm)
	return mac.Sum(nil)
}

func hkdfExpand(prk, info []byte, n int) []byte {
	var out, t []byte
	for c := byte(1); len(out) < n; c++ {
		mac := hmac.New(sha256.New, prk)
		mac.Write(t)
		mac.Write(info)
		mac.Write([]byte{c})
		t = mac.Sum(nil)
		out = append(out, t...)
	}
	return out[:n]
}

// gcmTag computes the full 16-byte NIST SP 800-38D GCM authentication tag using the cached GHASH table.
func (e *sframeKeyEntry) gcmTag(nonce, aad, ct []byte) [16]byte {
	var j0, mask [16]byte
	copy(j0[:sframeSaltLen], nonce)
	binary.BigEndian.PutUint32(j0[sframeSaltLen:], 1)
	e.blk.Encrypt(mask[:], j0[:])

	s := ghashWithTable(&e.ghashTbl, aad, ct)
	var tag [16]byte
	for i := 0; i < 16; i++ {
		tag[i] = s[i] ^ mask[i]
	}
	return tag
}

func ghashMulTable(tbl *[256]ghashFieldElem, y ghashFieldElem) ghashFieldElem {
	var b [16]byte
	binary.BigEndian.PutUint64(b[0:8], y.hi)
	binary.BigEndian.PutUint64(b[8:16], y.lo)
	var z ghashFieldElem
	for i := 15; i >= 0; i-- {
		rem := z.lo & 0xff
		z.lo = (z.lo >> 8) | (z.hi << 56)
		z.hi = (z.hi >> 8) ^ ghashRed[rem]
		t := tbl[b[i]]
		z.hi ^= t.hi
		z.lo ^= t.lo
	}
	return z
}

func ghashWithTable(tbl *[256]ghashFieldElem, aad, ct []byte) [16]byte {
	var y ghashFieldElem
	feed := func(data []byte) {
		for len(data) > 0 {
			var blk [16]byte
			copy(blk[:], data)
			y.hi ^= binary.BigEndian.Uint64(blk[0:8])
			y.lo ^= binary.BigEndian.Uint64(blk[8:16])
			y = ghashMulTable(tbl, y)
			if len(data) < 16 {
				break
			}
			data = data[16:]
		}
	}
	feed(aad)
	feed(ct)
	var lenBlk [16]byte
	binary.BigEndian.PutUint64(lenBlk[0:8], uint64(len(aad))*8)
	binary.BigEndian.PutUint64(lenBlk[8:16], uint64(len(ct))*8)
	feed(lenBlk[:])
	var out [16]byte
	binary.BigEndian.PutUint64(out[0:8], y.hi)
	binary.BigEndian.PutUint64(out[8:16], y.lo)
	return out
}

// gcmTag computes the full 16-byte NIST SP 800-38D GCM authentication tag.
func gcmTag(blk cipher.Block, nonce, aad, ct []byte) [16]byte {
	var h, j0, mask [16]byte
	blk.Encrypt(h[:], make([]byte, 16))
	copy(j0[:sframeSaltLen], nonce)
	binary.BigEndian.PutUint32(j0[sframeSaltLen:], 1)
	blk.Encrypt(mask[:], j0[:])

	s := ghash(h, aad, ct)
	var tag [16]byte
	for i := 0; i < 16; i++ {
		tag[i] = s[i] ^ mask[i]
	}
	return tag
}

func ghash(h [16]byte, aad, ct []byte) [16]byte {
	var y [16]byte
	mulH := func() {
		var z [16]byte
		v := h
		for i := 0; i < 16; i++ {
			for bit := 7; bit >= 0; bit-- {
				if (y[i]>>uint(bit))&1 != 0 {
					for j := 0; j < 16; j++ {
						z[j] ^= v[j]
					}
				}
				lsb := v[15] & 1
				for j := 15; j > 0; j-- {
					v[j] = (v[j] >> 1) | (v[j-1] << 7)
				}
				v[0] >>= 1
				if lsb != 0 {
					v[0] ^= 0xe1
				}
			}
		}
		y = z
	}
	feed := func(data []byte) {
		for len(data) > 0 {
			var blk [16]byte
			n := copy(blk[:], data)
			for i := 0; i < n; i++ {
				y[i] ^= blk[i]
			}
			mulH()
			data = data[n:]
		}
	}
	feed(aad)
	feed(ct)
	var lenBlk [16]byte
	binary.BigEndian.PutUint64(lenBlk[0:8], uint64(len(aad))*8)
	binary.BigEndian.PutUint64(lenBlk[8:16], uint64(len(ct))*8)
	feed(lenBlk[:])
	return y
}
