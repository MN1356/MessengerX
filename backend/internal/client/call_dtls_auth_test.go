package client

import (
	"strings"
	"testing"

	"go.mau.fi/libsignal/ecc"
)

func TestBuildVerifyAndInjectDtlsAuth(t *testing.T) {
	kp, err := ecc.GenerateKeyPair()
	if err != nil {
		t.Fatalf("GenerateKeyPair: %v", err)
	}
	sdp := strings.Join([]string{
		"v=0",
		"o=- 0 0 IN IP4 127.0.0.1",
		"s=-",
		"t=0 0",
		"m=audio 9 UDP/TLS/RTP/SAVPF 111",
		"a=fingerprint:sha-256 AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99",
		"",
	}, "\r\n")

	val, err := buildDtlsAuth(sdp, "1000123456", 42, kp)
	if err != nil {
		t.Fatalf("buildDtlsAuth: %v", err)
	}
	dev, ok := verifyDtlsAuth(sdp, "1000123456", val)
	if !ok || dev != 42 {
		t.Fatalf("verifyDtlsAuth = (%d, %v), want (42, true)", dev, ok)
	}
	if _, wrongUser := verifyDtlsAuth(sdp, "999", val); wrongUser {
		t.Fatal("expected verifyDtlsAuth to fail for wrong user ID")
	}

	injected := injectSDPDtlsAuth(sdp, val)
	if !strings.Contains(injected, "\r\na=x-dtls-auth:"+val+"\r\n") {
		t.Fatalf("expected injected a=x-dtls-auth line, got:\n%s", injected)
	}
}
