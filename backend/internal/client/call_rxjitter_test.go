package client

import (
	"testing"
	"time"
)

func TestVideoJitterOutOfOrderAndDropRecovery(t *testing.T) {
	j := newVideoJitter()
	t0 := time.Unix(1700000000, 0)

	// Initialize sequence tracking at seq=9 (1-packet IDR) so j.next advances to 10.
	out, wantKey := j.push(rxPkt{seq: 9, ts: 500, marker: true, payload: []byte{0x65, 0x00}}, t0)
	if len(out) != 1 || wantKey {
		t.Fatalf("expected initial IDR seq=9, got frames=%d wantKey=%v", len(out), wantKey)
	}

	// Packet seq=11 arrives before seq=10 for a 2-packet keyframe.
	out, wantKey = j.push(rxPkt{seq: 11, ts: 1000, marker: true, payload: []byte{0x65, 0x01}}, t0.Add(5*time.Millisecond))
	if len(out) != 0 || wantKey {
		t.Fatalf("expected wait on gap seq=10, got frames=%d wantKey=%v", len(out), wantKey)
	}
	out, wantKey = j.push(rxPkt{seq: 10, ts: 1000, marker: false, payload: []byte{0x67, 0x42}}, t0.Add(10*time.Millisecond))
	if len(out) != 1 || wantKey || len(out[0].pkts) != 2 || !out[0].key {
		t.Fatalf("expected assembled keyframe with 2 packets and wantKey=false, got %+v wantKey=%v", out, wantKey)
	}

	// Missing seq=12 in delta frame, seq=13 arrives -> after rxMaxWait drops frame and requests keyframe.
	out, _ = j.push(rxPkt{seq: 13, ts: 2000, marker: true, payload: []byte{0x41, 0x02}}, t0.Add(20*time.Millisecond))
	if len(out) != 0 {
		t.Fatalf("expected no frame yet on gap seq=12, got %d", len(out))
	}
	// Delta frame seq=14 arrives later -> forces timeout expiry of gap seq=12, and delta frame 14 is skipped until IDR.
	out, wantKey = j.push(rxPkt{seq: 14, ts: 3000, marker: true, payload: []byte{0x41, 0x03}}, t0.Add(250*time.Millisecond))
	if len(out) != 0 || !wantKey || j.st.lostFrames != 1 || j.st.skipped != 1 {
		t.Fatalf("expected lost+skipped delta recovery state, got frames=%d wantKey=%v st=%+v", len(out), wantKey, j.st)
	}

	// Next keyframe seq=15 clears needKey.
	out, wantKey = j.push(rxPkt{seq: 15, ts: 4000, marker: true, payload: []byte{0x65, 0x09}}, t0.Add(260*time.Millisecond))
	if len(out) != 1 || wantKey || !out[0].key {
		t.Fatalf("expected recovery IDR frame, got frames=%d wantKey=%v", len(out), wantKey)
	}
}
