package client

// Adapted from MessX Lite v20 (p2p.go, AGPL-3.0): P2P outgoing call signaling support.
// Handles Meta's provisional answer (ServerMediaUpdateRequest field 9, a=inactive),
// final answer (field 6), and trickle IceCandidateRequest (body 6) + STUN discovery.

import (
	"strings"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"
)

// FacebookSTUN is the STUN server Messenger web uses (ZenonPeerConnectionConfig).
const FacebookSTUN = "stun:stun.fbsbx.com:3478"

type p2pState struct {
	mu          sync.Mutex
	provisional map[*activeCallState]bool
	early       map[*activeCallState][]RTCIceCandidate
	relay       *RTCTurnInfo
	relayAt     time.Time
}

var p2p = &p2pState{
	provisional: map[*activeCallState]bool{},
	early:       map[*activeCallState][]RTCIceCandidate{},
}

func (p *p2pState) rememberRelay(t *RTCTurnInfo) {
	if t == nil || t.IPv4 == "" {
		return
	}
	p.mu.Lock()
	p.relay, p.relayAt = t, time.Now()
	p.mu.Unlock()
}

// recentRelay returns the last TURN relay offered by Meta if it is still recent.
func (p *p2pState) recentRelay() *RTCTurnInfo {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.relay != nil && time.Since(p.relayAt) < 6*time.Hour {
		return p.relay
	}
	return nil
}

func (p *p2pState) forget(a *activeCallState) {
	p.mu.Lock()
	delete(p.provisional, a)
	delete(p.early, a)
	p.mu.Unlock()
}

// activateProvisional opens a=inactive media lines in a provisional answer to a=sendrecv
// so ICE checks and media flow immediately once the callee picks up.
func activateProvisional(sdp string) string {
	lines := strings.Split(sdp, "\n")
	for i, l := range lines {
		if strings.TrimRight(l, "\r") == "a=inactive" {
			lines[i] = strings.Replace(l, "a=inactive", "a=sendrecv", 1)
		}
	}
	return strings.Join(lines, "\n")
}

func sdpICEUfrag(sdp string) string {
	for _, l := range strings.Split(sdp, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.HasPrefix(l, "a=ice-ufrag:") {
			return strings.TrimPrefix(l, "a=ice-ufrag:")
		}
	}
	return ""
}

func candidateUfrag(c string) string {
	f := strings.Fields(c)
	for i := 0; i+1 < len(f); i++ {
		if f[i] == "ufrag" {
			return f[i+1]
		}
	}
	return ""
}

func addRemoteCandidates(pc *webrtc.PeerConnection, remoteSDP string, cands []RTCIceCandidate) (added, old, refused int) {
	uf := sdpICEUfrag(remoteSDP)
	for _, c := range cands {
		if cu := candidateUfrag(c.Candidate); cu != "" && uf != "" && cu != uf {
			old++
			continue
		}
		mid := c.Mid
		idx := uint16(c.MLineIndex)
		init := webrtc.ICECandidateInit{Candidate: c.Candidate, SDPMLineIndex: &idx}
		if mid != "" {
			init.SDPMid = &mid
		}
		if err := pc.AddICECandidate(init); err != nil {
			refused++
			continue
		}
		added++
	}
	return
}

// handleRPIceCandidateRequest ACKs trickle ICE candidates (body 6) and feeds them to WebRTC.
func (m *Manager) handleRPIceCandidateRequest(msg *RTCMessage) {
	stream, sessionID, seq := m.nextRTCOutgoingSeq()
	if stream != nil {
		go m.sendRPSignalingPayload(stream, EncodeIceCandidateResponse(msg.Header, sessionID, seq), "IceCandidateResponse")
	}
	if len(msg.IceCandidates) == 0 {
		return
	}
	m.mu.Lock()
	a := m.activeCall
	if a == nil || (a.info.ConferenceName != "" && a.info.ConferenceName != msg.Header.ConferenceName) ||
		(a.info.ServerInfoData != "" && msg.Header.ServerInfoData != "" && a.info.ServerInfoData != msg.Header.ServerInfoData) {
		m.mu.Unlock()
		return
	}
	pc, remote := a.pc, a.remoteSDP
	if pc == nil || remote == "" {
		m.mu.Unlock()
		p2p.mu.Lock()
		if len(p2p.early[a]) < 64 {
			p2p.early[a] = append(p2p.early[a], msg.IceCandidates...)
		}
		p2p.mu.Unlock()
		m.logger.Info().Int("count", len(msg.IceCandidates)).Msg("WebRTC P2P buffered early ICE candidates")
		return
	}
	m.mu.Unlock()
	added, old, refused := addRemoteCandidates(pc, remote, msg.IceCandidates)
	m.logger.Info().Int("added", added).Int("old", old).Int("refused", refused).Msg("WebRTC P2P remote ICE candidates processed")
}

// flushEarlyCandidates feeds buffered ICE candidates once remoteSDP is applied.
func (m *Manager) flushEarlyCandidates(a *activeCallState, pc *webrtc.PeerConnection, remote string) {
	if a == nil || pc == nil || remote == "" {
		return
	}
	p2p.mu.Lock()
	cands := p2p.early[a]
	delete(p2p.early, a)
	p2p.mu.Unlock()
	if len(cands) == 0 {
		return
	}
	added, old, refused := addRemoteCandidates(pc, remote, cands)
	m.logger.Info().Int("added", added).Int("old", old).Int("refused", refused).Msg("WebRTC P2P flushed early ICE candidates")
}

// handleLateAnswer applies provisional (field 9) and final (field 6) P2P SDP answers.
func (m *Manager) handleLateAnswer(a *activeCallState, msg *RTCMessage) bool {
	if a == nil || msg == nil || (msg.SMUAnswer == "" && msg.SMUPrAnswer == "") {
		return false
	}
	p2p.mu.Lock()
	prov := p2p.provisional[a]
	p2p.mu.Unlock()

	if msg.SMUAnswer == "" {
		m.mu.RLock()
		pc := a.pc
		remote := a.remoteSDP
		m.mu.RUnlock()
		if pc != nil && remote == "" && pc.SignalingState() == webrtc.SignalingStateHaveLocalOffer {
			sdp := activateProvisional(msg.SMUPrAnswer)
			if err := pc.SetRemoteDescription(webrtc.SessionDescription{
				Type: webrtc.SDPTypeAnswer,
				SDP:  sdp,
			}); err != nil {
				m.logger.Warn().Err(err).Msg("WebRTC P2P provisional answer SetRemoteDescription failed")
				return true
			}
			m.mu.Lock()
			if m.activeCall == a {
				a.remoteSDP = sdp
			}
			m.mu.Unlock()
			p2p.mu.Lock()
			p2p.provisional[a] = true
			p2p.mu.Unlock()
			m.logger.Info().Int("sdp_len", len(sdp)).Msg("WebRTC P2P provisional answer applied")
			m.flushEarlyCandidates(a, pc, sdp)
		}
		return true
	}

	m.mu.RLock()
	pc := a.pc
	remote := a.remoteSDP
	m.mu.RUnlock()
	if pc != nil && remote == "" && pc.SignalingState() == webrtc.SignalingStateHaveLocalOffer {
		if err := pc.SetRemoteDescription(webrtc.SessionDescription{
			Type: webrtc.SDPTypeAnswer,
			SDP:  msg.SMUAnswer,
		}); err != nil {
			m.logger.Warn().Err(err).Msg("WebRTC P2P final answer SetRemoteDescription failed")
			return true
		}
		m.mu.Lock()
		if m.activeCall == a {
			a.remoteSDP = msg.SMUAnswer
		}
		m.mu.Unlock()
		m.flushEarlyCandidates(a, pc, msg.SMUAnswer)
	}

	same := sdpICEUfrag(msg.SMUAnswer) == sdpICEUfrag(remote)
	if prov {
		p2p.mu.Lock()
		delete(p2p.provisional, a)
		p2p.mu.Unlock()
	}
	m.logger.Info().Bool("same_ufrag", same).Bool("was_provisional", prov).Msg("WebRTC P2P final answer received")
	m.mu.Lock()
	if m.activeCall == a && a.info.Direction == "outgoing" && a.info.State != "connected" {
		a.info.State = "connected"
		if a.connectedAt.IsZero() {
			a.connectedAt = time.Now()
		}
		a.info.ConnectedAt = a.connectedAt.Unix()
		ev := a.info
		m.pushEventLocked(Event{Type: "call", Call: &ev})
	}
	m.mu.Unlock()
	return true
}
