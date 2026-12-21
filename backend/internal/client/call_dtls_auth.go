package client

// Adapted from MessX Lite v19 (callgo/dtls_auth.go, AGPL-3.0): Messenger's "x-dtls-auth" SDP attribute.
// Signs the DTLS fingerprint using the account's persistent E2EE identity key (XEdDSA) so peers verify our SDP.

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"

	"go.mau.fi/libsignal/ecc"
)

const (
	dtlsAuthContext = "dtls_authentication_context"
	dtlsAuthKeyMode = 2
)

type sdpFingerprint struct{ algo, digest string }

func uniqueFingerprints(sdp string) []sdpFingerprint {
	var out []sdpFingerprint
	seen := map[string]bool{}
	for _, line := range strings.Split(sdp, "\n") {
		line = strings.TrimRight(line, "\r")
		if !strings.HasPrefix(line, "a=fingerprint:") {
			continue
		}
		f := strings.Fields(strings.TrimPrefix(line, "a=fingerprint:"))
		if len(f) != 2 || seen[f[1]] {
			continue
		}
		seen[f[1]] = true
		out = append(out, sdpFingerprint{algo: f[0], digest: f[1]})
	}
	return out
}

func dtlsAuthMessage(userID string, deviceID int32, fp sdpFingerprint, pub []byte) []byte {
	var b []byte
	b = append(b, dtlsAuthContext...)
	b = append(b, userID...)
	b = append(b, strconv.FormatInt(int64(deviceID), 10)...)
	b = append(b, strconv.Itoa(dtlsAuthKeyMode)...)
	b = append(b, fp.algo...)
	b = append(b, fp.digest...)
	return append(b, pub...)
}

func encodeDtlsAuthInfo(deviceID int32, pub []byte, sig []byte) []byte {
	w := &compactWriter{}
	w.writeI32(1, 1)
	w.writeStruct(2, func(sub *compactWriter) {
		sub.writeI16(1, dtlsAuthKeyMode)
		sub.writeI32(2, deviceID)
		sub.writeBytes(3, pub)
	})
	w.writeBytes(3, sig)
	w.stop()
	return w.b
}

// buildDtlsAuth builds the base64 a=x-dtls-auth attribute value for a local SDP.
func buildDtlsAuth(sdp, userID string, deviceID int32, id *ecc.ECKeyPair) (string, error) {
	if id == nil || userID == "" || deviceID <= 0 {
		return "", errors.New("no E2EE device identity")
	}
	fps := uniqueFingerprints(sdp)
	if len(fps) != 1 {
		return "", errors.New("SDP must have exactly one DTLS fingerprint, has " + strconv.Itoa(len(fps)))
	}
	pub := id.PublicKey().Serialize()
	sig := ecc.CalculateSignature(id.PrivateKey(), dtlsAuthMessage(userID, deviceID, fps[0], pub))
	return base64.StdEncoding.EncodeToString(encodeDtlsAuthInfo(deviceID, pub, sig[:])), nil
}

// verifyDtlsAuth verifies an a=x-dtls-auth attribute value against an SDP.
func verifyDtlsAuth(sdp, userID, value string) (int32, bool) {
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return 0, false
	}
	dev, pub, sig, ok := parseDtlsAuthInfo(raw)
	fps := uniqueFingerprints(sdp)
	if !ok || len(fps) != 1 || len(sig) != 64 {
		return dev, false
	}
	key, err := ecc.DecodePoint(pub, 0)
	if err != nil {
		return dev, false
	}
	var s [64]byte
	copy(s[:], sig)
	return dev, ecc.VerifySignature(key, dtlsAuthMessage(userID, dev, fps[0], pub), s)
}

func parseDtlsAuthInfo(b []byte) (dev int32, pub, sig []byte, ok bool) {
	i := 0
	varint := func() (uint64, bool) {
		var v uint64
		for s := uint(0); i < len(b) && s < 64; s += 7 {
			c := b[i]
			i++
			v |= uint64(c&0x7f) << s
			if c < 0x80 {
				return v, true
			}
		}
		return 0, false
	}
	zz := func(v uint64) int64 { return int64(v>>1) ^ -int64(v&1) }
	bytesField := func() ([]byte, bool) {
		n, ok := varint()
		if !ok || n > uint64(len(b)-i) {
			return nil, false
		}
		v := b[i : i+int(n)]
		i += int(n)
		return v, true
	}
	if i >= len(b) || b[i] != 0x15 {
		return
	}
	i++
	if _, ok2 := varint(); !ok2 || i >= len(b) || b[i] != 0x1c {
		return
	}
	i++
	if i >= len(b) || b[i] != 0x14 {
		return
	}
	i++
	if _, ok2 := varint(); !ok2 || i >= len(b) || b[i] != 0x15 {
		return
	}
	i++
	dv, ok2 := varint()
	if !ok2 {
		return
	}
	dev = int32(zz(dv))
	if i >= len(b) || b[i] != 0x18 {
		return
	}
	i++
	pub, ok2 = bytesField()
	if !ok2 || i >= len(b) || b[i] != 0x00 {
		return
	}
	i++
	if i >= len(b) || b[i] != 0x18 {
		return
	}
	i++
	sig, ok = bytesField()
	return
}

// injectSDPDtlsAuth inserts a=x-dtls-auth:<value> after each a=fingerprint: line if absent.
func injectSDPDtlsAuth(sdp, value string) string {
	if value == "" || strings.Contains(sdp, "a=x-dtls-auth:") {
		return sdp
	}
	eol := "\n"
	if strings.Contains(sdp, "\r\n") {
		eol = "\r\n"
	}
	lines := strings.Split(sdp, "\n")
	out := make([]string, 0, len(lines)+2)
	for _, rawLine := range lines {
		clean := strings.TrimRight(rawLine, "\r")
		out = append(out, clean)
		if strings.HasPrefix(clean, "a=fingerprint:") {
			out = append(out, "a=x-dtls-auth:"+value)
		}
	}
	return strings.Join(out, eol)
}

func (m *Manager) injectLocalDtlsAuth(sdp string) string {
	if sdp == "" || strings.Contains(sdp, "a=x-dtls-auth:") {
		return sdp
	}
	m.mu.RLock()
	uid := m.userID
	e2ee := m.e2eeCli
	m.mu.RUnlock()
	if uid <= 0 || e2ee == nil || e2ee.Store == nil || e2ee.Store.ID == nil || e2ee.Store.IdentityKey == nil || e2ee.Store.IdentityKey.Pub == nil || e2ee.Store.IdentityKey.Priv == nil {
		return sdp
	}
	devID := int32(e2ee.Store.ID.Device)
	idPair := ecc.NewECKeyPair(
		ecc.NewDjbECPublicKey(*e2ee.Store.IdentityKey.Pub),
		ecc.NewDjbECPrivateKey(*e2ee.Store.IdentityKey.Priv),
	)
	val, err := buildDtlsAuth(sdp, strconv.FormatInt(uid, 10), devID, idPair)
	if err != nil {
		m.logger.Debug().Err(err).Msg("WebRTC x-dtls-auth skipped")
		return sdp
	}
	return injectSDPDtlsAuth(sdp, val)
}
