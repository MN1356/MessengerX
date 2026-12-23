package client

import (
	"context"
	"strings"
	"testing"

	"github.com/pion/webrtc/v4"
	"go.mau.fi/whatsmeow/types/events"
)

func TestMatchSDPICEParams(t *testing.T) {
	base := strings.Join([]string{
		"v=0",
		"o=- 1 2 IN IP4 127.0.0.1",
		"m=audio 9 UDP/TLS/RTP/SAVPF 111",
		"a=ice-ufrag:ufragBase",
		"a=ice-pwd:pwdBase1234567890",
		"m=video 9 UDP/TLS/RTP/SAVPF 96",
		"a=ice-ufrag:ufragBase",
		"a=ice-pwd:pwdBase1234567890",
		"",
	}, "\r\n")

	targetDiff := strings.Join([]string{
		"v=0",
		"m=audio 9 UDP/TLS/RTP/SAVPF 111",
		"a=ice-ufrag:otherUfrag",
		"a=ice-pwd:otherPwd1234567890",
		"m=data 9 UDP/DTLS/SCTP webrtc-datachannel",
		"a=ice-ufrag:otherUfrag",
		"a=ice-pwd:otherPwd1234567890",
		"",
	}, "\r\n")

	got, changed := matchSDPICEParams(base, targetDiff)
	if !changed {
		t.Fatalf("expected changed=true for differing credentials")
	}
	if !strings.Contains(got, "a=ice-ufrag:ufragBase\r\n") || !strings.Contains(got, "a=ice-pwd:pwdBase1234567890\r\n") {
		t.Fatalf("expected CRLF-preserved rewritten ICE params, got:\n%s", got)
	}
	if strings.Contains(got, "otherUfrag") || strings.Contains(got, "otherPwd") {
		t.Fatalf("old ICE params remained in SDP:\n%s", got)
	}

	gotSame, changedSame := matchSDPICEParams(base, got)
	if changedSame {
		t.Fatalf("expected changed=false when credentials already match")
	}
	if gotSame != got {
		t.Fatalf("expected unchanged SDP")
	}
}

func TestMergeRemoteSDPUpdateAndPionRenegotiation(t *testing.T) {
	m := &Manager{}
	pc, _, _, _, _, _, err := m.createOfferPeerConnection(nil, "stream-1", nil, nil, nil, false)
	if err != nil {
		t.Fatalf("createOfferPeerConnection: %v", err)
	}
	defer pc.Close()

	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatalf("CreateOffer: %v", err)
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		t.Fatalf("SetLocalDescription(offer): %v", err)
	}

	joinAns := strings.Join([]string{
		"v=0",
		"o=- 2179543503868163101 2 IN IP4 127.0.0.1",
		"s=-",
		"t=0 0",
		"a=group:BUNDLE 0 1 2",
		"a=msid-semantic: WMS",
		"a=ice-lite",
		"m=audio 40007 UDP/TLS/RTP/SAVPF 111",
		"c=IN IP4 157.240.13.146",
		"a=rtcp:9 IN IP4 0.0.0.0",
		"a=ice-ufrag:ufragBase",
		"a=ice-pwd:pwdBase1234567890",
		"a=fingerprint:sha-256 53:02:19:7B:D1:D1:04:7E:74:8D:F3:ED:C2:E9:98:2D:B9:38:C9:F2:76:5A:55:96:6D:B0:4D:FD:AF:0A:57:9F",
		"a=setup:passive",
		"a=mid:0",
		"a=extmap:4 urn:ietf:params:rtp-hdrext:sdes:mid",
		"a=recvonly",
		"a=rtcp-mux",
		"a=rtpmap:111 opus/48000/2",
		"m=video 40007 UDP/TLS/RTP/SAVPF 108 96",
		"c=IN IP4 157.240.13.146",
		"a=rtcp:9 IN IP4 0.0.0.0",
		"a=ice-ufrag:ufragBase",
		"a=ice-pwd:pwdBase1234567890",
		"a=fingerprint:sha-256 53:02:19:7B:D1:D1:04:7E:74:8D:F3:ED:C2:E9:98:2D:B9:38:C9:F2:76:5A:55:96:6D:B0:4D:FD:AF:0A:57:9F",
		"a=setup:passive",
		"a=mid:1",
		"a=extmap:4 urn:ietf:params:rtp-hdrext:sdes:mid",
		"a=sendonly",
		"a=rtcp-mux",
		"a=rtpmap:108 H264/90000",
		"a=fmtp:108 level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
		"a=rtpmap:96 VP8/90000",
		"m=application 40007 UDP/DTLS/SCTP webrtc-datachannel",
		"c=IN IP4 157.240.13.146",
		"a=ice-ufrag:ufragBase",
		"a=ice-pwd:pwdBase1234567890",
		"a=fingerprint:sha-256 53:02:19:7B:D1:D1:04:7E:74:8D:F3:ED:C2:E9:98:2D:B9:38:C9:F2:76:5A:55:96:6D:B0:4D:FD:AF:0A:57:9F",
		"a=setup:passive",
		"a=mid:2",
		"a=max-message-size:262144",
		"a=sctp-port:5000",
		"",
	}, "\r\n")

	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: joinAns}); err != nil {
		t.Fatalf("SetRemoteDescription(joinAns): %v", err)
	}

	updates := map[int32]string{
		1: strings.Join([]string{
			"m=video 40007 UDP/TLS/RTP/SAVPF 108 96",
			"c=IN IP4 157.240.13.146",
			"a=rtcp:9 IN IP4 0.0.0.0",
			"a=ice-ufrag:ufragBase",
			"a=ice-pwd:pwdBase1234567890",
			"a=fingerprint:sha-256 53:02:19:7B:D1:D1:04:7E:74:8D:F3:ED:C2:E9:98:2D:B9:38:C9:F2:76:5A:55:96:6D:B0:4D:FD:AF:0A:57:9F",
			"a=setup:passive",
			"a=mid:1",
			"a=extmap:4 urn:ietf:params:rtp-hdrext:sdes:mid",
			"a=inactive",
			"a=rtcp-mux",
			"a=rtpmap:108 H264/90000",
			"a=fmtp:108 level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
			"a=rtpmap:96 VP8/90000",
		}, "\r\n"),
		3: strings.Join([]string{
			"m=audio 40007 UDP/TLS/RTP/SAVPF 111",
			"c=IN IP4 157.240.13.146",
			"a=rtcp:9 IN IP4 0.0.0.0",
			"a=ice-ufrag:ufragBase",
			"a=ice-pwd:pwdBase1234567890",
			"a=fingerprint:sha-256 53:02:19:7B:D1:D1:04:7E:74:8D:F3:ED:C2:E9:98:2D:B9:38:C9:F2:76:5A:55:96:6D:B0:4D:FD:AF:0A:57:9F",
			"a=setup:passive",
			"a=mid:3",
			"a=extmap:4 urn:ietf:params:rtp-hdrext:sdes:mid",
			"a=sendonly",
			"a=msid:peer:ep track-3",
			"a=rtcp-mux",
			"a=rtpmap:111 opus/48000/2",
			"a=ssrc:2695545921 cname:peer:ep",
		}, "\r\n"),
	}

	merged := mergeRemoteSDPUpdate(joinAns, updates)
	if !strings.Contains(merged, "a=group:BUNDLE 0 1 2 3\r\n") {
		t.Fatalf("expected updated BUNDLE group in merged SDP:\n%s", merged)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: merged}); err != nil {
		t.Fatalf("SetRemoteDescription(merged Offer): %v", err)
	}
	reAns, err := pc.CreateAnswer(nil)
	if err != nil {
		t.Fatalf("CreateAnswer: %v", err)
	}
	if err := pc.SetLocalDescription(reAns); err != nil {
		t.Fatalf("SetLocalDescription(reAns): %v", err)
	}
	foundMid3 := false
	for _, tr := range pc.GetTransceivers() {
		if tr.Mid() == "3" && tr.Kind() == webrtc.RTPCodecTypeAudio {
			foundMid3 = true
		}
	}
	if !foundMid3 {
		t.Fatalf("expected audio transceiver mid=3 after renegotiation")
	}
}

func TestSummarizeVideoSDP(t *testing.T) {
	sdp := strings.Join([]string{
		"v=0",
		"m=audio 9 UDP/TLS/RTP/SAVPF 111",
		"a=mid:0",
		"a=rtpmap:111 opus/48000/2",
		"m=video 9 UDP/TLS/RTP/SAVPF 108 96",
		"a=mid:1",
		"a=sendonly",
		"a=rtpmap:108 H264/90000",
		"a=fmtp:108 profile-level-id=42e01f;packetization-mode=1",
		"a=rtcp-fb:108 nack",
		"a=ssrc:12345 cname:peer",
	}, "\r\n")

	got := summarizeVideoSDP(sdp)
	for _, want := range []string{"m=video 9 UDP/TLS/RTP/SAVPF 108 96", "a=mid:1", "a=sendonly", "a=rtpmap:108 H264/90000", "a=fmtp:108", "a=ssrc:12345"} {
		if !strings.Contains(got, want) {
			t.Fatalf("summarizeVideoSDP missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "opus/48000") || strings.Contains(got, "rtcp-fb") {
		t.Fatalf("summarizeVideoSDP included unexpected line: %q", got)
	}
}

func TestDuplicateRingAndConferenceStateEnded(t *testing.T) {
	mgr := newTestManager(t)
	mgr.mu.Lock()
	mgr.userID = 1001
	orig := &activeCallState{
		info: CallEvent{
			State:          "connected",
			Direction:      "incoming",
			CallType:       "voice",
			CallerID:       "2002",
			ConferenceName: "ROOM:777",
		},
		done: make(chan struct{}),
	}
	mgr.activeCall = orig
	mgr.mu.Unlock()

	mgr.handleRPRingRequest(&RTCMessage{
		Header: RTCHeader{ConferenceName: "ROOM:777", TransactionID: "tx1"},
		Ring:   &RTCRingRequest{CallerID: "2002", RingType: 0},
	})
	mgr.mu.RLock()
	stillActive := mgr.activeCall
	mgr.mu.RUnlock()
	if stillActive != orig {
		t.Fatalf("duplicate RingRequest replaced activeCall")
	}
	select {
	case <-orig.done:
		t.Fatalf("duplicate RingRequest closed activeCall.done")
	default:
	}

	mgr.handleRPConferenceStateRequest(&RTCMessage{
		Header:            RTCHeader{ConferenceName: "ROOM:777"},
		ConferenceVersion: 5,
		ParticipantStates: map[string]int32{"2002": 10},
	})
	mgr.mu.RLock()
	afterDrop := mgr.activeCall
	var lastCall *CallEvent
	for i := len(mgr.events) - 1; i >= 0; i-- {
		if mgr.events[i].Type == "call" && mgr.events[i].Call != nil {
			lastCall = mgr.events[i].Call
			break
		}
	}
	mgr.mu.RUnlock()
	if afterDrop != nil {
		t.Fatalf("expected activeCall cleared on peer state 10")
	}
	if lastCall == nil || lastCall.State != "ended" {
		t.Fatalf("expected ended call event, got %+v", lastCall)
	}

	disc := &activeCallState{
		info: CallEvent{
			State:          "connected",
			Direction:      "incoming",
			CallType:       "voice",
			CallerID:       "2002",
			ConferenceName: "ROOM:778",
		},
		done: make(chan struct{}),
	}
	mgr.mu.Lock()
	mgr.activeCall = disc
	mgr.mu.Unlock()
	mgr.handleRPConferenceStateRequest(&RTCMessage{
		Header:            RTCHeader{ConferenceName: "ROOM:778"},
		ConferenceVersion: 6,
		ParticipantStates: map[string]int32{"2002": 1},
	})
	mgr.mu.RLock()
	afterDisc := mgr.activeCall
	mgr.mu.RUnlock()
	if afterDisc != nil {
		t.Fatalf("expected activeCall cleared on peer state 1 (DISCONNECTED)")
	}

	fbCall := &activeCallState{
		info: CallEvent{
			State:          "connected",
			Direction:      "incoming",
			CallType:       "voice",
			CallerID:       "2002",
			ConferenceName: "ROOM:779",
			ServerInfoData: "srv1",
		},
		done: make(chan struct{}),
	}
	mgr.mu.Lock()
	mgr.activeCall = fbCall
	mgr.mu.Unlock()
	mgr.handleWAEvent(&events.FBCallEvent{
		EventType:      "ended",
		ServerInfoData: "srv1",
	})
	mgr.mu.RLock()
	afterFB := mgr.activeCall
	mgr.mu.RUnlock()
	if afterFB != nil {
		t.Fatalf("expected activeCall cleared on FBCallEvent ended")
	}

	ringing := &activeCallState{
		info: CallEvent{
			State:          "ringing",
			Direction:      "incoming",
			CallType:       "voice",
			CallerID:       "2002",
			ConferenceName: "ROOM:780",
		},
		done: make(chan struct{}),
	}
	mgr.mu.Lock()
	mgr.activeCall = ringing
	mgr.mu.Unlock()
	mgr.handleRPConferenceStateRequest(&RTCMessage{
		Header:            RTCHeader{ConferenceName: "ROOM:780"},
		ConferenceVersion: 1,
		ParticipantStates: map[string]int32{"1001": 1, "2002": 9},
	})
	mgr.mu.RLock()
	afterRing := mgr.activeCall
	mgr.mu.RUnlock()
	if afterRing != ringing {
		t.Fatalf("expected incoming ringing call preserved when selfSt==1")
	}
}

func TestReassembleH264FUA(t *testing.T) {
	if _, ok := reassembleH264FUA([][]byte{{0x65, 0x01, 0x02}}); ok {
		t.Fatalf("expected false for single-NAL packet without FU-A")
	}

	// FU-A fragments for NAL header (0x60 | 0x05) = 0x65 (IDR slice): ind=0x7c, hdr start=0x85, end=0x45.
	got, ok := reassembleH264FUA([][]byte{
		{0x7c, 0x85, 0xaa, 0xbb},
		{0x7c, 0x05, 0xcc},
		{0x7c, 0x45, 0xdd, 0xee},
	})
	if !ok {
		t.Fatalf("expected FU-A reassembly to succeed")
	}
	want := []byte{0x65, 0xaa, 0xbb, 0xcc, 0xdd, 0xee}
	if len(got) != len(want) {
		t.Fatalf("reassembled len = %d, want %d (%x)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("byte %d = 0x%02x, want 0x%02x", i, got[i], want[i])
		}
	}
}

func TestExtractH264NALsSTAPAAndFUA(t *testing.T) {
	// STAP-A containing SPS (0x67, 3 bytes) + PPS (0x68, 2 bytes), followed by single IDR (0x65) and FU-A P-frame (0x41).
	stapa := []byte{
		0x78,
		0x00, 0x03, 0x67, 0x42, 0xe0,
		0x00, 0x02, 0x68, 0xce,
	}
	pkts := [][]byte{
		stapa,
		{0x65, 0xaa, 0xbb},
		{0x5c, 0x81, 0x11, 0x22},
		{0x5c, 0x41, 0x33},
	}
	nals := extractH264NALs(pkts)
	if len(nals) != 4 {
		t.Fatalf("expected 4 NALs, got %d", len(nals))
	}
	if len(nals[0]) != 3 || nals[0][0] != 0x67 || len(nals[1]) != 2 || nals[1][0] != 0x68 {
		t.Fatalf("unexpected STAP-A SPS/PPS: %x %x", nals[0], nals[1])
	}
	if len(nals[2]) != 3 || nals[2][0] != 0x65 {
		t.Fatalf("unexpected single IDR: %x", nals[2])
	}
	if len(nals[3]) != 4 || nals[3][0] != 0x41 || nals[3][3] != 0x33 {
		t.Fatalf("unexpected FU-A reassembled NAL: %x", nals[3])
	}
}

func TestPacketizeH264NALsPreservesStartCodesInCiphertext(t *testing.T) {
	nal := make([]byte, 3000)
	nal[0] = 0x61
	nal[1] = 0xe0
	for i := 2; i < len(nal); i++ {
		nal[i] = byte((i*37 + 13) & 0xff)
	}
	copy(nal[400:403], []byte{0x00, 0x00, 0x01})
	copy(nal[1500:1504], []byte{0x00, 0x00, 0x00, 0x01})
	copy(nal[2400:2403], []byte{0x00, 0x00, 0x01})

	pkts := packetizeH264NALsToRTP([][]byte{nal}, 1180)
	if len(pkts) != 3 {
		t.Fatalf("expected 3 FU-A packets, got %d", len(pkts))
	}
	outNALs := extractH264NALs(pkts)
	if len(outNALs) != 1 {
		t.Fatalf("expected 1 reassembled NAL (must not split on embedded start codes), got %d", len(outNALs))
	}
	if len(outNALs[0]) != len(nal) {
		t.Fatalf("reassembled len = %d, want %d", len(outNALs[0]), len(nal))
	}
	for i := range nal {
		if outNALs[0][i] != nal[i] {
			t.Fatalf("byte %d mismatch: got 0x%02x want 0x%02x", i, outNALs[0][i], nal[i])
		}
	}
}

func TestContainsH264IDR(t *testing.T) {
	idrAU := []byte{
		0x00, 0x00, 0x00, 0x01, 0x67, 0x42, 0xe0,
		0x00, 0x00, 0x00, 0x01, 0x68, 0xce,
		0x00, 0x00, 0x00, 0x01, 0x65, 0xb8, 0x00,
	}
	if !containsH264IDR(idrAU) {
		t.Fatalf("expected true for IDR access unit")
	}
	pAU := []byte{0x00, 0x00, 0x00, 0x01, 0x61, 0xe0, 0x11, 0x22}
	if containsH264IDR(pAU) {
		t.Fatalf("expected false for P-frame access unit")
	}
}

func TestRTCSessionIDRotatesAcrossCalls(t *testing.T) {
	mgr := newTestManager(t)
	mgr.mu.Lock()
	mgr.rtcSessionID = "1111111111"
	mgr.mu.Unlock()

	ring1 := &RTCMessage{
		Header: RTCHeader{
			ConferenceName: "ROOM:1",
			TransactionID:  "tx-1",
		},
		Ring: &RTCRingRequest{CallerID: "2002"},
	}
	mgr.handleRPRingRequest(ring1)
	mgr.mu.RLock()
	s1 := mgr.rtcSessionID
	mgr.mu.RUnlock()
	if s1 == "" || s1 == "1111111111" {
		t.Fatalf("expected fresh rtcSessionID on new incoming call, got %q", s1)
	}

	// Duplicate RingRequest for active call must keep the same rtcSessionID.
	mgr.handleRPRingRequest(ring1)
	mgr.mu.RLock()
	s1Dup := mgr.rtcSessionID
	mgr.mu.RUnlock()
	if s1Dup != s1 {
		t.Fatalf("duplicate RingRequest rotated rtcSessionID: got %q want %q", s1Dup, s1)
	}

	if err := mgr.HangupCall(context.Background()); err != nil {
		t.Fatalf("HangupCall failed: %v", err)
	}
	mgr.mu.RLock()
	activeAfterHangup := mgr.activeCall
	s2 := mgr.rtcSessionID
	mgr.mu.RUnlock()
	if activeAfterHangup != nil {
		t.Fatalf("expected activeCall nil after HangupCall")
	}
	if s2 == "" || s2 == s1 {
		t.Fatalf("expected rtcSessionID rotated after HangupCall, got %q", s2)
	}

	mgr.handleRPRingRequest(&RTCMessage{
		Header: RTCHeader{
			ConferenceName: "ROOM:1",
			TransactionID:  "tx-2",
		},
		Ring: &RTCRingRequest{CallerID: "2002"},
	})
	mgr.mu.RLock()
	s3 := mgr.rtcSessionID
	mgr.mu.RUnlock()
	if s3 == "" || s3 == s1 || s3 == s2 {
		t.Fatalf("expected fresh rtcSessionID on second incoming call, got %q (s1=%q s2=%q)", s3, s1, s2)
	}

	mgr.handleRPDismissRequest(&RTCMessage{
		Header: RTCHeader{
			ConferenceName: "ROOM:1",
			TransactionID:  "tx-3",
		},
		Dismiss: &RTCDismissRequest{ReasonText: "Conference terminated"},
	})
	mgr.mu.RLock()
	activeAfterDismiss := mgr.activeCall
	s4 := mgr.rtcSessionID
	mgr.mu.RUnlock()
	if activeAfterDismiss != nil {
		t.Fatalf("expected activeCall nil after DismissRequest")
	}
	if s4 == "" || s4 == s3 {
		t.Fatalf("expected rtcSessionID rotated after DismissRequest, got %q", s4)
	}
}
