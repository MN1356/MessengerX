package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/go-querystring/query"
	"github.com/google/uuid"
	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
)

type activeCallState struct {
	info           CallEvent
	threadID       int64
	connectedAt    time.Time
	accepting      bool
	pc             *webrtc.PeerConnection
	keys           *RTCCallKeys
	e2ee           *callE2EESession
	sframe         *sframeKeyRing
	txSFrame       *sframeKeyRing
	txSFrameCtr    atomic.Uint64
	selfEndpointID string
	txChainKey     []byte
	sentE2eeEps    map[string]bool
	remoteSDP      string
	sdpMu          sync.Mutex
	audioTrack         *webrtc.TrackLocalStaticSample
	videoTrack         *webrtc.TrackLocalStaticRTP
	videoSender        *webrtc.RTPSender
	audioTrackID       string
	videoTrackID       string
	mediaVersion       int64
	mediaUpdateRetries int
	audioEnabled       bool
	videoEnabled       bool
	audioRxCh      chan []byte
	videoRxCh      chan []byte
	videoPLIFn     func()
	videoTxPLICh   chan struct{}
	done           chan struct{}
	closeOnce      sync.Once
	seq            int64
}

var rtcTxCounter atomic.Uint64

func nextRTCTxID() string {
	seq := rtcTxCounter.Add(1)
	base := uint64(time.Now().UnixNano()) + seq*104729
	return strconv.FormatUint(1000000000+(base%8999999999), 10)
}

func (a *activeCallState) closeDone() {
	if a == nil || a.done == nil {
		return
	}
	a.closeOnce.Do(func() {
		close(a.done)
	})
	p2p.forget(a)
}

// endActiveCall idempotently tears down active if it is still the current call and emits an "ended" event.
func (m *Manager) endActiveCall(active *activeCallState, reason string, sendHangup bool) {
	if active == nil {
		return
	}
	m.mu.Lock()
	if m.activeCall != active {
		m.mu.Unlock()
		return
	}
	m.activeCall = nil
	stream := m.rtcStream
	sessionID := m.rtcSessionID
	m.rtcSessionID = newRTCSessionID()
	userID := m.userID
	pc := active.pc
	seq := active.seq
	confName := active.info.ConferenceName
	srvInfo := active.info.ServerInfoData
	m.recordCompletedCallLocked(active)
	ended := active.info
	ended.State = "ended"
	ended.Reason = reason
	m.pushEventLocked(Event{Type: "call", Call: &ended})
	m.mu.Unlock()

	active.closeDone()
	if pc != nil {
		_ = pc.Close()
	}
	if sendHangup && stream != nil && confName != "" {
		selfUserID := ""
		if userID > 0 {
			selfUserID = strconv.FormatInt(userID, 10)
		}
		payload := EncodeHangupRequest(confName, srvInfo, nextRTCTxID(), sessionID, selfUserID, seq+1, 1)
		go m.sendRPSignalingPayload(stream, payload, "HangupRequest("+reason+")")
	}
}

// AcceptCall accepts the current incoming call by negotiating a WebRTC session with Meta's SFU.
func (m *Manager) AcceptCall(ctx context.Context) (*CallEvent, error) {
	m.mu.Lock()
	active := m.activeCall
	if active == nil {
		m.mu.Unlock()
		return nil, errors.New("no active incoming call")
	}
	if active.accepting || active.info.State == "connected" {
		m.mu.Unlock()
		return nil, errors.New("call already accepting or connected")
	}
	active.accepting = true
	info := active.info
	m.mu.Unlock()
	res, err := m.negotiateJoin(ctx, active, info, nil, false)
	if err != nil {
		m.endActiveCall(active, err.Error(), false)
		return nil, err
	}
	return res, nil
}

// StartCall initiates an outgoing 1-on-1 voice or video call to threadID via Meta RP signaling.
func (m *Manager) StartCall(ctx context.Context, threadID int64, callType string) (*CallEvent, error) {
	if threadID <= 0 {
		return nil, fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	ct := "voice"
	if strings.EqualFold(strings.TrimSpace(callType), "video") {
		ct = "video"
	}
	m.mu.Lock()
	if !m.loggedIn || m.cli == nil || m.userID <= 0 {
		m.mu.Unlock()
		return nil, ErrNotLoggedIn
	}
	if m.activeCall != nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("%w: a call is already active", ErrBadInput)
	}
	if m.rtcStream == nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("%w: signaling stream not ready", ErrNotConnected)
	}
	th := m.threads[threadID]
	if th != nil && th.ThreadType != 0 && !table.ThreadType(th.ThreadType).IsOneToOne() {
		m.mu.Unlock()
		return nil, fmt.Errorf("%w: group calls are not supported yet", ErrBadInput)
	}
	peerID := strconv.FormatInt(threadID, 10)
	peerName := m.contacts[threadID]
	if th != nil && th.Name != "" {
		peerName = th.Name
	}
	if peerName == "" {
		peerName = peerID
	}
	info := CallEvent{
		State:        "calling",
		Direction:    "outgoing",
		CallType:     ct,
		CallerID:     peerID,
		CallerName:   peerName,
		E2eeRequired: true,
	}
	m.rtcSessionID = newRTCSessionID()
	active := &activeCallState{info: info, threadID: threadID, seq: -1}
	m.activeCall = active
	m.pushEventLocked(Event{Type: "call", Call: &info})
	m.mu.Unlock()

	if turn := m.fetchTurnDiscovery(ctx); turn != nil {
		info.Turn = turn
	}
	res, err := m.negotiateJoin(ctx, active, info, []string{peerID}, true)
	if err != nil {
		m.mu.Lock()
		if m.activeCall == active {
			m.activeCall = nil
			ended := info
			ended.State = "ended"
			m.pushEventLocked(Event{Type: "call", Call: &ended})
		}
		m.mu.Unlock()
		active.closeDone()
		return nil, err
	}
	return res, nil
}

func (m *Manager) fetchTurnDiscovery(ctx context.Context) *RTCTurnInfo {
	m.mu.RLock()
	cli := m.cli
	m.mu.RUnlock()
	if cli == nil {
		return nil
	}
	baseURL := strings.TrimRight(cli.GetEndpoint("base_url"), "/")
	httpCli := cli.GetHTTP()
	if baseURL == "" || httpCli == nil {
		return nil
	}
	form, err := query.Values(httpCli.NewHTTPQuery())
	if err != nil {
		return nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	headers := httpCli.BuildHeaders(true, false)
	headers.Set("Referer", baseURL+"/")
	headers.Set("Origin", baseURL)
	url := baseURL + "/videocall/turndiscovery/?call_id=ZenonPlatform&version=1"
	_, body, err := httpCli.MakeRequest(reqCtx, url, "POST", headers, []byte(form.Encode()), types.FORM)
	if err != nil {
		m.logger.Warn().Err(err).Msg("TURN discovery request failed")
		return nil
	}
	body = bytes.TrimPrefix(body, httpclient.AntiJSPrefix)
	var resp struct {
		Payload struct {
			IP       string `json:"ip"`
			IP6      string `json:"ip_6"`
			UDPPort  string `json:"udp_port"`
			TCPPort  string `json:"tcp_port"`
			TLSPort  string `json:"tls_port"`
			Username string `json:"username"`
			Password string `json:"password"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || resp.Payload.IP == "" {
		return nil
	}
	udp, _ := strconv.Atoi(resp.Payload.UDPPort)
	tcp, _ := strconv.Atoi(resp.Payload.TCPPort)
	tlsPort, _ := strconv.Atoi(resp.Payload.TLSPort)
	return &RTCTurnInfo{
		IPv4:     resp.Payload.IP,
		IPv6:     resp.Payload.IP6,
		UDPPort:  int32(udp),
		TCPPort:  int32(tcp),
		TLSPort:  int32(tlsPort),
		Username: resp.Payload.Username,
		Password: resp.Payload.Password,
	}
}

func (m *Manager) buildPeerE2eeKeyPayloadsLocked(
	ctx context.Context,
	active *activeCallState,
	conferenceName, serverInfoData, sessionID, selfUserID string,
	bundles map[string][]byte,
) [][]byte {
	if active == nil || active.e2ee == nil || len(active.txChainKey) == 0 {
		return nil
	}
	if active.sentE2eeEps == nil {
		active.sentE2eeEps = make(map[string]bool)
	}
	var payloads [][]byte
	for peerEp, bundleBytes := range bundles {
		if strings.HasPrefix(peerEp, selfUserID+":") || active.sentE2eeEps[peerEp] {
			continue
		}
		recipientID := strings.SplitN(peerEp, ":", 2)[0]
		if recipientID == "" {
			continue
		}
		keyData, isPreKey, encErr := active.e2ee.EncryptE2eeKey(ctx, active.selfEndpointID, peerEp, bundleBytes, active.txChainKey)
		if encErr != nil {
			m.logger.Warn().Err(encErr).Str("peer_ep", peerEp).Msg("RP signaling: encrypt outgoing E2eeKey failed")
			continue
		}
		active.sentE2eeEps[peerEp] = true
		active.seq++
		dmTxID := nextRTCTxID()
		payload := EncodeE2eeKeyDataMessage(
			conferenceName,
			serverInfoData,
			dmTxID,
			sessionID,
			selfUserID,
			recipientID,
			active.seq,
			keyData,
		)
		payloads = append(payloads, payload)
		m.logger.Info().
			Str("peer_ep", peerEp).
			Bool("is_prekey", isPreKey).
			Str("tx_id", dmTxID).
			Msg("RP signaling: prepared outgoing E2eeKey")
	}
	return payloads
}

func (m *Manager) negotiateJoin(ctx context.Context, active *activeCallState, info CallEvent, usersToRing []string, outgoing bool) (*CallEvent, error) {
	m.mu.Lock()
	stream := m.rtcStream
	sessionID := m.rtcSessionID
	userID := m.userID
	if m.activeCall != active {
		m.mu.Unlock()
		return nil, errors.New("call was canceled")
	}
	if stream == nil {
		m.mu.Unlock()
		return nil, errors.New("rpsignaling stream not connected")
	}
	if userID <= 0 {
		m.mu.Unlock()
		return nil, ErrNotLoggedIn
	}
	oldPC := active.pc
	active.pc = nil
	active.seq++
	seq := active.seq
	selfUserID := strconv.FormatInt(userID, 10)
	deviceID := int32(1)
	if m.e2eeCli != nil && m.e2eeCli.Store != nil && m.e2eeCli.Store.ID != nil && m.e2eeCli.Store.ID.Device > 0 {
		deviceID = int32(m.e2eeCli.Store.ID.Device)
	}
	if m.rtcJoinWaiters == nil {
		m.rtcJoinWaiters = make(map[string]chan *RTCMessage)
	}
	m.mu.Unlock()

	if oldPC != nil {
		_ = oldPC.Close()
	}

	keys, err := GenerateCallKeys()
	if err != nil {
		return nil, fmt.Errorf("generate call keys: %w", err)
	}
	e2eeState := EncodeE2eeState(keys, deviceID)
	e2eeSess := newCallE2EESession(keys)
	sframe := newSFrameKeyRing()
	txSFrame := newSFrameKeyRing()
	txChainKey := make([]byte, sframeChainKeyLen)
	if _, err := rand.Read(txChainKey); err != nil {
		return nil, fmt.Errorf("generate tx sframe key: %w", err)
	}
	if err := txSFrame.SetChainKey(1, txChainKey); err != nil {
		return nil, fmt.Errorf("init tx sframe key: %w", err)
	}
	var cnameRaw [12]byte
	if _, err := rand.Read(cnameRaw[:]); err != nil {
		return nil, fmt.Errorf("generate stream id: %w", err)
	}
	streamID := base64.StdEncoding.EncodeToString(cnameRaw[:])
	selfEndpointID := selfUserID + ":" + streamID

	audioRxCh := make(chan []byte, 64)
	videoRxCh := make(chan []byte, 4)
	videoTxPLICh := make(chan struct{}, 1)
	done := make(chan struct{})
	m.mu.Lock()
	if m.activeCall == active {
		active.closeDone()
		active.keys = keys
		active.e2ee = e2eeSess
		active.sframe = sframe
		active.txSFrame = txSFrame
		active.txSFrameCtr.Store(0)
		active.selfEndpointID = selfEndpointID
		active.txChainKey = txChainKey
		active.sentE2eeEps = make(map[string]bool)
		active.audioRxCh = audioRxCh
		active.videoRxCh = videoRxCh
		active.videoTxPLICh = videoTxPLICh
		active.done = done
		active.closeOnce = sync.Once{}
	}
	m.mu.Unlock()

	sendVideo := info.CallType == "video"
	pc, trackID, audioTrack, videoTrackID, videoTrack, iceStartedCh, err := m.createOfferPeerConnection(info.Turn, streamID, sframe, audioRxCh, active, sendVideo)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if m.activeCall == active {
		active.audioTrackID = trackID
		active.videoTrackID = videoTrackID
		active.mediaVersion = 0
		active.audioEnabled = true
		active.videoEnabled = sendVideo
	}
	m.mu.Unlock()

	cleanupPC := true
	defer func() {
		if cleanupPC {
			_ = pc.Close()
		}
	}()

	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return nil, fmt.Errorf("create offer: %w", err)
	}
	gatherDone := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		return nil, fmt.Errorf("set local description: %w", err)
	}

	select {
	case <-gatherDone:
	case <-time.After(600 * time.Millisecond):
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	localSDP := offer.SDP
	if desc := pc.LocalDescription(); desc != nil && desc.SDP != "" {
		localSDP = desc.SDP
	}
	localSDP = m.injectLocalDtlsAuth(localSDP)

	txID := nextRTCTxID()
	ch := make(chan *RTCMessage, 1)
	m.mu.Lock()
	if m.activeCall != active {
		m.mu.Unlock()
		return nil, errors.New("call was canceled")
	}
	if m.rtcJoinWaiters == nil {
		m.rtcJoinWaiters = make(map[string]chan *RTCMessage)
	}
	m.rtcJoinWaiters[txID] = ch
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.rtcJoinWaiters, txID)
		m.mu.Unlock()
	}()

	payload := encodeJoinRequestWithMedia(
		info.ConferenceName,
		info.ServerInfoData,
		txID,
		sessionID,
		selfUserID,
		info.CallerID,
		trackID,
		localSDP,
		seq,
		e2eeState,
		usersToRing,
		videoTrackID,
		sendVideo,
	)

	sendCtx, cancelSend := context.WithTimeout(ctx, 5*time.Second)
	err = stream.SendData(sendCtx, payload)
	cancelSend()
	if err != nil {
		return nil, fmt.Errorf("send JoinRequest: %w", err)
	}
	m.logger.Info().
		Str("conference", info.ConferenceName).
		Bool("outgoing", outgoing).
		Str("tx_id", txID).
		Str("self_uid", selfUserID).
		Str("peer_id", info.CallerID).
		Strs("users_to_ring", usersToRing).
		Int("e2ee_len", len(e2eeState)).
		Bool("video", sendVideo).
		Int("ice_candidates", strings.Count(localSDP, "a=candidate:")).
		Int("sdp_len", len(localSDP)).
		Int("payload_len", len(payload)).
		Msg("RP signaling: sent JoinRequest")

	var resp *RTCMessage
	select {
	case resp = <-ch:
	case <-time.After(10 * time.Second):
		return nil, errors.New("timeout waiting for JoinResponse")
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	if resp == nil || resp.Header.StatusCode != 200 || (resp.JoinSDP == "" && resp.JoinRemoteOfferSDP == "" && resp.Header.ConferenceName == "") {
		code := int32(0)
		sdpLen := 0
		errMsg := ""
		if resp != nil {
			code = resp.Header.StatusCode
			sdpLen = len(resp.JoinSDP)
			errMsg = resp.Header.ErrorMessage
		}
		return nil, fmt.Errorf("JoinResponse failed (status=%d, sdp_len=%d, err=%q)", code, sdpLen, errMsg)
	}

	if resp.Header.ConferenceName != "" {
		info.ConferenceName = resp.Header.ConferenceName
	}
	if resp.Header.ServerInfoData != "" {
		info.ServerInfoData = resp.Header.ServerInfoData
	}

	if resp.JoinSDP != "" {
		var remoteCands []string
		for _, line := range strings.Split(resp.JoinSDP, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "a=candidate:") {
				remoteCands = append(remoteCands, strings.TrimPrefix(line, "a=candidate:"))
			}
		}
		m.logger.Info().Strs("remote_candidates", remoteCands).Msg("WebRTC JoinResponse candidates")

		if err := pc.SetRemoteDescription(webrtc.SessionDescription{
			Type: webrtc.SDPTypeAnswer,
			SDP:  resp.JoinSDP,
		}); err != nil {
			return nil, fmt.Errorf("set remote description: %w", err)
		}
	} else {
		m.logger.Info().
			Str("conference", info.ConferenceName).
			Int("remote_offer_len", len(resp.JoinRemoteOfferSDP)).
			Msg("WebRTC JoinResponse without SDP; waiting for ServerMediaUpdateRequest")
	}

	cleanupPC = false
	if outgoing {
		info.State = "calling"
	} else {
		info.State = "connected"
	}

	m.mu.Lock()
	if m.activeCall != active {
		m.mu.Unlock()
		_ = pc.Close()
		if info.ConferenceName != "" && stream != nil {
			hPayload := EncodeHangupRequest(info.ConferenceName, info.ServerInfoData, nextRTCTxID(), sessionID, selfUserID, seq+1, 1)
			go m.sendRPSignalingPayload(stream, hPayload, "HangupRequest(canceled)")
		}
		return nil, errors.New("call was canceled")
	}
	if !outgoing && active.connectedAt.IsZero() {
		active.connectedAt = time.Now()
	}
	if !active.connectedAt.IsZero() {
		info.ConnectedAt = active.connectedAt.Unix()
	}
	active.pc = pc
	active.audioTrack = audioTrack
	active.videoTrack = videoTrack
	active.info = info
	active.remoteSDP = resp.JoinSDP
	active.seq = seq + 1
	subSeq := active.seq
	e2eePayloads := m.buildPeerE2eeKeyPayloadsLocked(ctx, active, info.ConferenceName, info.ServerInfoData, sessionID, selfUserID, resp.PeerE2eeBundles)
	callCopy := info
	m.pushEventLocked(Event{Type: "call", Call: &callCopy})
	m.mu.Unlock()

	if resp.JoinSDP != "" {
		m.flushEarlyCandidates(active, pc, resp.JoinSDP)
	}

	subTxID := nextRTCTxID()
	subPayload := EncodeSubscriptionRequest(info.ConferenceName, info.ServerInfoData, subTxID, sessionID, selfUserID, subSeq)
	go m.sendRPSignalingPayload(stream, subPayload, "SubscriptionRequest")
	for _, kp := range e2eePayloads {
		go m.sendRPSignalingPayload(stream, kp, "DataMessageRequest(E2eeKey)")
	}

	if resp.JoinRemoteOfferSDP != "" {
		if resp.JoinSDP != "" {
			go m.applyJoinRemoteOffer(pc, resp.JoinSDP, resp.JoinRemoteOfferSDP, iceStartedCh, done)
		} else {
			go m.applyRemoteSDPUpdate(active, nil, resp.JoinRemoteOfferSDP)
		}
	}

	go func(c *webrtc.PeerConnection, stop <-chan struct{}) {
		select {
		case <-stop:
			return
		case <-time.After(4 * time.Second):
		}
		stats := c.GetStats()
		var outPkts uint32
		var outBytes uint64
		var inPkts uint32
		var inBytes uint64
		for _, s := range stats {
			switch st := s.(type) {
			case webrtc.OutboundRTPStreamStats:
				if st.Kind == "audio" {
					outPkts += st.PacketsSent
					outBytes += st.BytesSent
				}
			case webrtc.InboundRTPStreamStats:
				if st.Kind == "audio" {
					inPkts += st.PacketsReceived
					inBytes += st.BytesReceived
				}
			}
		}
		m.logger.Info().
			Uint32("out_pkts", outPkts).
			Uint64("out_bytes", outBytes).
			Uint32("in_pkts", inPkts).
			Uint64("in_bytes", inBytes).
			Msg("WebRTC 4s RTP stats")
	}(pc, done)

	m.logger.Info().
		Str("conference", info.ConferenceName).
		Bool("outgoing", outgoing).
		Int("answer_sdp_len", len(resp.JoinSDP)).
		Int("peer_e2ee_bundles", len(resp.PeerE2eeBundles)).
		Str("video_sdp", summarizeVideoSDP(resp.JoinSDP)).
		Msg("WebRTC JoinResponse applied")

	return &callCopy, nil
}

// HangupCall ends the active call and sends a HangupRequest over rpsignaling.
func (m *Manager) HangupCall(ctx context.Context) error {
	m.mu.Lock()
	active := m.activeCall
	m.activeCall = nil
	stream := m.rtcStream
	sessionID := m.rtcSessionID
	if active != nil {
		m.rtcSessionID = newRTCSessionID()
	}
	userID := m.userID
	var (
		pc       *webrtc.PeerConnection
		seq      int64
		confName string
		srvInfo  string
	)
	if active != nil {
		pc = active.pc
		seq = active.seq
		confName = active.info.ConferenceName
		srvInfo = active.info.ServerInfoData
		m.recordCompletedCallLocked(active)
		ended := active.info
		ended.State = "ended"
		m.pushEventLocked(Event{Type: "call", Call: &ended})
	}
	m.mu.Unlock()

	if active == nil {
		return nil
	}
	active.closeDone()
	if pc != nil {
		_ = pc.Close()
	}
	if stream != nil && confName != "" {
		txID := nextRTCTxID()
		selfUserID := ""
		if userID > 0 {
			selfUserID = strconv.FormatInt(userID, 10)
		}
		payload := EncodeHangupRequest(
			confName,
			srvInfo,
			txID,
			sessionID,
			selfUserID,
			seq+1,
			1,
		)
		sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := stream.SendData(sendCtx, payload)
		cancel()
		if err != nil {
			return fmt.Errorf("send HangupRequest: %w", err)
		}
		m.logger.Info().Str("conference", active.info.ConferenceName).Msg("RP signaling: sent HangupRequest")
	}
	return nil
}

func (m *Manager) createOfferPeerConnection(turn *RTCTurnInfo, streamID string, sframe *sframeKeyRing, audioRxCh chan []byte, active *activeCallState, sendVideo bool) (*webrtc.PeerConnection, string, *webrtc.TrackLocalStaticSample, string, *webrtc.TrackLocalStaticRTP, <-chan struct{}, error) {
	me := &webrtc.MediaEngine{}
	if err := me.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:    webrtc.MimeTypeOpus,
			ClockRate:   48000,
			Channels:    2,
			SDPFmtpLine: "minptime=10;useinbandfec=1",
		},
		PayloadType: 111,
	}, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, "", nil, "", nil, nil, err
	}
	if err := me.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:    webrtc.MimeTypeH264,
			ClockRate:   90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
		},
		PayloadType: 108,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, "", nil, "", nil, nil, err
	}
	if err := me.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:  webrtc.MimeTypeVP8,
			ClockRate: 90000,
		},
		PayloadType: 96,
	}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, "", nil, "", nil, nil, err
	}

	if err := me.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: "urn:ietf:params:rtp-hdrext:sdes:mid"}, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, "", nil, "", nil, nil, err
	}
	if err := me.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: "urn:ietf:params:rtp-hdrext:sdes:mid"}, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, "", nil, "", nil, nil, err
	}
	if GFDIncoming && active != nil && active.info.Direction != "outgoing" {
		if err := me.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: gfdURI}, webrtc.RTPCodecTypeVideo); err != nil {
			return nil, "", nil, "", nil, nil, err
		}
	}

	cfg := webrtc.Configuration{}
	outgoingCall := active != nil && active.info.Direction == "outgoing"
	if outgoingCall {
		if turn == nil || turn.IPv4 == "" {
			turn = p2p.recentRelay()
		}
		cfg.ICEServers = append(cfg.ICEServers, webrtc.ICEServer{URLs: []string{FacebookSTUN}})
	}
	if turn != nil && turn.IPv4 != "" {
		var turnURLs []string
		if turn.UDPPort > 0 {
			turnURLs = append(turnURLs, fmt.Sprintf("turn:%s:%d?transport=udp", turn.IPv4, turn.UDPPort))
		}
		if turn.TCPPort > 0 {
			turnURLs = append(turnURLs, fmt.Sprintf("turn:%s:%d?transport=tcp", turn.IPv4, turn.TCPPort))
		}
		if len(turnURLs) > 0 {
			cfg.ICEServers = append(cfg.ICEServers, webrtc.ICEServer{
				URLs:       turnURLs,
				Username:   turn.Username,
				Credential: turn.Password,
			})
		}
	}

	se := webrtc.SettingEngine{}
	se.SetNetworkTypes([]webrtc.NetworkType{
		webrtc.NetworkTypeUDP4,
		webrtc.NetworkTypeTCP4,
	})
	se.SetSTUNGatherTimeout(500 * time.Millisecond)
	se.SetHostAcceptanceMinWait(0)
	se.SetSrflxAcceptanceMinWait(100 * time.Millisecond)
	se.SetPrflxAcceptanceMinWait(100 * time.Millisecond)
	se.SetRelayAcceptanceMinWait(300 * time.Millisecond)
	ir := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(me, ir); err != nil {
		return nil, "", nil, "", nil, nil, fmt.Errorf("register interceptors: %w", err)
	}
	api := webrtc.NewAPI(
		webrtc.WithMediaEngine(me),
		webrtc.WithSettingEngine(se),
		webrtc.WithInterceptorRegistry(ir),
	)
	pc, err := api.NewPeerConnection(cfg)
	if err != nil {
		return nil, "", nil, "", nil, nil, fmt.Errorf("new peer connection: %w", err)
	}

	trackID := uuid.NewString()
	audioTrack, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2},
		trackID,
		streamID,
	)
	if err != nil {
		_ = pc.Close()
		return nil, "", nil, "", nil, nil, fmt.Errorf("create local audio track: %w", err)
	}
	audioSender, err := pc.AddTrack(audioTrack)
	if err != nil {
		_ = pc.Close()
		return nil, "", nil, "", nil, nil, fmt.Errorf("add local audio track: %w", err)
	}
	go func(s *webrtc.RTPSender) {
		for {
			if _, _, rtcpErr := s.ReadRTCP(); rtcpErr != nil {
				return
			}
		}
	}(audioSender)
	_ = sendVideo
	videoTrackID := uuid.NewString()
	videoTrack, err := webrtc.NewTrackLocalStaticRTP(
		webrtc.RTPCodecCapability{
			MimeType:    webrtc.MimeTypeH264,
			ClockRate:   90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f",
		},
		videoTrackID,
		streamID,
	)
	if err != nil {
		_ = pc.Close()
		return nil, "", nil, "", nil, nil, fmt.Errorf("create local video track: %w", err)
	}
	videoSender, err := pc.AddTrack(videoTrack)
	if err != nil {
		_ = pc.Close()
		return nil, "", nil, "", nil, nil, fmt.Errorf("add local video track: %w", err)
	}
	if active != nil {
		active.videoSender = videoSender
	}
	go func(s *webrtc.RTPSender, st *activeCallState) {
		for {
			pkts, _, rtcpErr := s.ReadRTCP()
			if rtcpErr != nil {
				return
			}
			for _, pkt := range pkts {
				switch pkt.(type) {
				case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
					if st != nil && st.videoTxPLICh != nil {
						select {
						case st.videoTxPLICh <- struct{}{}:
						default:
						}
					}
				}
			}
		}
	}(videoSender, active)
	if _, err := pc.CreateDataChannel("data", nil); err != nil {
		_ = pc.Close()
		return nil, "", nil, "", nil, nil, fmt.Errorf("create data channel: %w", err)
	}

	iceStartedCh := make(chan struct{})
	var iceStartedOnce sync.Once
	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		if state != webrtc.ICEConnectionStateNew {
			iceStartedOnce.Do(func() { close(iceStartedCh) })
		}
		ev := m.logger.Info().Str("ice_state", state.String())
		if state == webrtc.ICEConnectionStateConnected || state == webrtc.ICEConnectionStateCompleted {
			if sctp := pc.SCTP(); sctp != nil {
				if dtls := sctp.Transport(); dtls != nil {
					if iceTr := dtls.ICETransport(); iceTr != nil {
						if pair, err := iceTr.GetSelectedCandidatePair(); err == nil && pair != nil {
							ev = ev.Str("selected_pair", pair.String())
						}
					}
				}
			}
		}
		ev.Msg("WebRTC ICE state")
		if state == webrtc.ICEConnectionStateFailed {
			go m.endActiveCall(active, "ice_failed", true)
		}
	})

	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		m.logger.Info().Str("conn_state", state.String()).Msg("WebRTC connection state")
		switch state {
		case webrtc.PeerConnectionStateFailed:
			go m.endActiveCall(active, "connection_failed", true)
		case webrtc.PeerConnectionStateClosed:
			go m.endActiveCall(active, "connection_closed", false)
		case webrtc.PeerConnectionStateDisconnected:
			go func() {
				m.mu.RLock()
				done := active.done
				m.mu.RUnlock()
				timer := time.NewTimer(10 * time.Second)
				defer timer.Stop()
				select {
				case <-done:
					return
				case <-timer.C:
				}
				cur := pc.ConnectionState()
				if cur == webrtc.PeerConnectionStateDisconnected || cur == webrtc.PeerConnectionStateFailed {
					m.endActiveCall(active, "connection_lost", true)
				}
			}()
		}
	})

	pc.OnICEGatheringStateChange(func(state webrtc.ICEGatheringState) {
		m.logger.Info().Str("gather_state", state.String()).Msg("WebRTC ICE gathering state")
	})

	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil {
			m.logger.Info().
				Str("typ", c.Typ.String()).
				Str("proto", c.Protocol.String()).
				Str("addr", c.Address).
				Uint16("port", c.Port).
				Msg("WebRTC local ICE candidate")
		}
	})

	pc.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		codec := track.Codec()
		if track.Kind() == webrtc.RTPCodecTypeVideo {
			m.probeVideoTrack(active, track, pc, sframe)
			return
		}
		m.logger.Info().
			Str("kind", track.Kind().String()).
			Str("mime", codec.MimeType).
			Uint8("pt", uint8(track.PayloadType())).
			Uint32("ssrc", uint32(track.SSRC())).
			Msg("WebRTC remote track")

		var okCount atomic.Uint64
		var errCount atomic.Uint64
		for {
			pkt, _, readErr := track.ReadRTP()
			if readErr != nil {
				if !errors.Is(readErr, io.EOF) {
					m.logger.Debug().Err(readErr).Str("kind", track.Kind().String()).Msg("WebRTC track read ended")
				}
				return
			}
			if sframe == nil {
				continue
			}
			opus, kid, ctr, decErr := sframe.DecryptFrame(pkt.Payload)
			if decErr != nil {
				en := errCount.Add(1)
				if en <= 4 || en%100 == 0 {
					m.logger.Debug().
						Err(decErr).
						Uint64("err_count", en).
						Uint16("seq", pkt.SequenceNumber).
						Int("payload_len", len(pkt.Payload)).
						Msg("WebRTC SFrame decrypt skipped")
				}
				continue
			}
			n := okCount.Add(1)
			if n <= 4 {
				preview := opus
				if len(preview) > 16 {
					preview = preview[:16]
				}
				var toc byte
				if len(opus) > 0 {
					toc = opus[0]
				}
				m.logger.Info().
					Uint64("n", n).
					Uint64("kid", kid).
					Uint64("ctr", ctr).
					Int("opus_len", len(opus)).
					Uint8("opus_toc", toc).
					Str("opus_hex_prefix", hex.EncodeToString(preview)).
					Msg("WebRTC SFrame decrypted")
			} else if n%100 == 0 {
				m.logger.Info().
					Uint64("ok_count", n).
					Uint64("err_count", errCount.Load()).
					Uint64("kid", kid).
					Uint64("ctr", ctr).
					Int("opus_len", len(opus)).
					Msg("WebRTC SFrame progress")
			}
			if audioRxCh != nil && len(opus) > 0 {
				select {
				case audioRxCh <- opus:
				default:
					// Drop oldest frame so live playback stays real-time if consumer is slow.
					select {
					case <-audioRxCh:
					default:
					}
					select {
					case audioRxCh <- opus:
					default:
					}
				}
			}
		}
	})

	return pc, trackID, audioTrack, videoTrackID, videoTrack, iceStartedCh, nil
}

func (m *Manager) applyJoinRemoteOffer(pc *webrtc.PeerConnection, joinSDP, remoteOffer string, iceStartedCh <-chan struct{}, stop <-chan struct{}) {
	select {
	case <-stop:
		return
	case <-iceStartedCh:
	case <-time.After(200 * time.Millisecond):
	}
	select {
	case <-stop:
		return
	default:
	}
	remoteOfferSDP, rewritten := matchSDPICEParams(joinSDP, remoteOffer)
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  remoteOfferSDP,
	}); err != nil {
		m.logger.Warn().Err(err).Int("remote_offer_len", len(remoteOfferSDP)).Msg("WebRTC JoinResponse remote offer SetRemoteDescription failed")
		return
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		m.logger.Warn().Err(err).Msg("WebRTC JoinResponse remote offer CreateAnswer failed")
		return
	}
	if err := pc.SetLocalDescription(ans); err != nil {
		m.logger.Warn().Err(err).Msg("WebRTC JoinResponse remote offer SetLocalDescription failed")
		return
	}
	var txDirs []string
	for _, tr := range pc.GetTransceivers() {
		txDirs = append(txDirs, fmt.Sprintf("%s:%s", tr.Mid(), tr.Direction().String()))
	}
	m.logger.Info().
		Int("remote_offer_len", len(remoteOfferSDP)).
		Bool("ice_creds_rewritten", rewritten).
		Strs("transceivers", txDirs).
		Str("video_sdp", summarizeVideoSDP(remoteOfferSDP)).
		Msg("WebRTC JoinResponse remote offer applied")
}

func (m *Manager) applyRemoteSDPUpdate(active *activeCallState, updates map[int32]string, fullOffer string) {
	if active == nil || (len(updates) == 0 && fullOffer == "") {
		return
	}
	active.sdpMu.Lock()
	defer active.sdpMu.Unlock()

	select {
	case <-active.done:
		return
	default:
	}

	m.mu.RLock()
	pc := active.pc
	baseSDP := active.remoteSDP
	m.mu.RUnlock()
	if pc == nil || (baseSDP == "" && fullOffer == "") {
		return
	}

	if baseSDP == "" && pc.SignalingState() == webrtc.SignalingStateHaveLocalOffer {
		if err := pc.SetRemoteDescription(webrtc.SessionDescription{
			Type: webrtc.SDPTypeAnswer,
			SDP:  fullOffer,
		}); err != nil {
			m.logger.Warn().Err(err).Int("sdp_len", len(fullOffer)).Msg("WebRTC deferred SDP answer SetRemoteDescription failed")
			return
		}
		m.mu.Lock()
		if m.activeCall == active {
			active.remoteSDP = fullOffer
		}
		m.mu.Unlock()
		m.logger.Info().
			Int("sdp_len", len(fullOffer)).
			Str("video_sdp", summarizeVideoSDP(fullOffer)).
			Msg("WebRTC deferred SDP answer applied")
		return
	}

	offerSDP := fullOffer
	if offerSDP == "" {
		offerSDP = mergeRemoteSDPUpdate(baseSDP, updates)
	}
	remoteOfferSDP := offerSDP
	rewritten := false
	if baseSDP != "" {
		remoteOfferSDP, rewritten = matchSDPICEParams(baseSDP, offerSDP)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  remoteOfferSDP,
	}); err != nil {
		m.logger.Warn().Err(err).Int("remote_offer_len", len(remoteOfferSDP)).Msg("WebRTC media update SetRemoteDescription failed")
		return
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		m.logger.Warn().Err(err).Msg("WebRTC media update CreateAnswer failed")
		return
	}
	if err := pc.SetLocalDescription(ans); err != nil {
		m.logger.Warn().Err(err).Msg("WebRTC media update SetLocalDescription failed")
		return
	}

	m.mu.Lock()
	if m.activeCall == active {
		active.remoteSDP = remoteOfferSDP
	}
	m.mu.Unlock()

	var txDirs []string
	for _, tr := range pc.GetTransceivers() {
		txDirs = append(txDirs, fmt.Sprintf("%s:%s", tr.Mid(), tr.Direction().String()))
	}
	m.logger.Info().
		Int("updates", len(updates)).
		Int("remote_offer_len", len(remoteOfferSDP)).
		Bool("ice_creds_rewritten", rewritten).
		Strs("transceivers", txDirs).
		Str("video_sdp", summarizeVideoSDP(remoteOfferSDP)).
		Msg("WebRTC media update applied")
}

// mergeRemoteSDPUpdate merges per-MID m-section updates (from ServerMediaUpdateRequest) onto baseSDP
// and updates a=group:BUNDLE so Pion can add or modify incoming audio/video tracks without full SDP resend.
func mergeRemoteSDPUpdate(baseSDP string, updates map[int32]string) string {
	normBase := strings.ReplaceAll(baseSDP, "\r\n", "\n")
	lines := strings.Split(normBase, "\n")

	var sessionLines []string
	type mediaSection struct {
		mid   int32
		lines []string
	}
	var sections []mediaSection
	inMedia := false
	for _, line := range lines {
		if strings.HasPrefix(line, "m=") {
			inMedia = true
			sections = append(sections, mediaSection{mid: int32(len(sections)), lines: []string{line}})
			continue
		}
		if !inMedia {
			sessionLines = append(sessionLines, line)
		} else if len(sections) > 0 {
			if line == "" && len(sections[len(sections)-1].lines) > 0 {
				continue
			}
			sec := &sections[len(sections)-1]
			sec.lines = append(sec.lines, line)
			if strings.HasPrefix(line, "a=mid:") {
				if id, err := strconv.Atoi(strings.TrimPrefix(line, "a=mid:")); err == nil {
					sec.mid = int32(id)
				}
			}
		}
	}

	secByMid := make(map[int32][]string, len(sections)+len(updates))
	var mids []int32
	for _, sec := range sections {
		if _, exists := secByMid[sec.mid]; !exists {
			mids = append(mids, sec.mid)
		}
		secByMid[sec.mid] = sec.lines
	}
	for mid, rawSec := range updates {
		secLines := strings.Split(strings.TrimSpace(strings.ReplaceAll(rawSec, "\r\n", "\n")), "\n")
		if _, exists := secByMid[mid]; !exists {
			mids = append(mids, mid)
		}
		secByMid[mid] = secLines
	}

	// Sort mids ascending so media order stays deterministic (0, 1, 2, 3...).
	for i := 1; i < len(mids); i++ {
		for j := i; j > 0 && mids[j-1] > mids[j]; j-- {
			mids[j-1], mids[j] = mids[j], mids[j-1]
		}
	}

	midStrs := make([]string, 0, len(mids))
	for _, id := range mids {
		midStrs = append(midStrs, strconv.Itoa(int(id)))
	}
	bundleLine := "a=group:BUNDLE " + strings.Join(midStrs, " ")
	replacedBundle := false
	for i, l := range sessionLines {
		if strings.HasPrefix(l, "a=group:BUNDLE") {
			sessionLines[i] = bundleLine
			replacedBundle = true
			break
		}
	}
	if !replacedBundle {
		sessionLines = append(sessionLines, bundleLine)
	}

	var out []string
	for _, l := range sessionLines {
		if l != "" {
			out = append(out, l)
		}
	}
	for _, id := range mids {
		for _, l := range secByMid[id] {
			if l != "" {
				out = append(out, l)
			}
		}
	}
	return strings.Join(out, "\r\n") + "\r\n"
}

// matchSDPICEParams aligns a=ice-ufrag and a=ice-pwd lines in targetSDP with baseSDP
// so renegotiating the SFU's bundled remote offer does not trigger an unintended ICE restart.
func matchSDPICEParams(baseSDP, targetSDP string) (string, bool) {
	var baseUfrag, basePwd string
	for _, line := range strings.Split(baseSDP, "\n") {
		trimmed := strings.TrimSuffix(line, "\r")
		if baseUfrag == "" && strings.HasPrefix(trimmed, "a=ice-ufrag:") {
			baseUfrag = strings.TrimPrefix(trimmed, "a=ice-ufrag:")
		} else if basePwd == "" && strings.HasPrefix(trimmed, "a=ice-pwd:") {
			basePwd = strings.TrimPrefix(trimmed, "a=ice-pwd:")
		}
		if baseUfrag != "" && basePwd != "" {
			break
		}
	}
	if baseUfrag == "" || basePwd == "" {
		return targetSDP, false
	}

	lines := strings.Split(targetSDP, "\n")
	changed := false
	for i, line := range lines {
		hasCR := strings.HasSuffix(line, "\r")
		trimmed := strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(trimmed, "a=ice-ufrag:") {
			val := strings.TrimPrefix(trimmed, "a=ice-ufrag:")
			if val != baseUfrag {
				trimmed = "a=ice-ufrag:" + baseUfrag
				changed = true
			}
		} else if strings.HasPrefix(trimmed, "a=ice-pwd:") {
			val := strings.TrimPrefix(trimmed, "a=ice-pwd:")
			if val != basePwd {
				trimmed = "a=ice-pwd:" + basePwd
				changed = true
			}
		}
		if hasCR {
			lines[i] = trimmed + "\r"
		} else {
			lines[i] = trimmed
		}
	}
	if !changed {
		return targetSDP, false
	}
	return strings.Join(lines, "\n"), true
}

// StreamCallAudioRx writes length-prefixed decrypted Opus frames ([uint16_be][opus]) for the active call.
func (m *Manager) StreamCallAudioRx(ctx context.Context, w io.Writer, flush func()) error {
	m.mu.RLock()
	active := m.activeCall
	var ch chan []byte
	var done chan struct{}
	if active != nil {
		ch = active.audioRxCh
		done = active.done
	}
	m.mu.RUnlock()
	if active == nil || ch == nil || done == nil {
		return errors.New("no active call audio stream")
	}
	if flush != nil {
		flush()
	}
	var hdr [2]byte
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			return nil
		case frame := <-ch:
			if len(frame) == 0 || len(frame) > 65535 {
				continue
			}
			binary.BigEndian.PutUint16(hdr[:], uint16(len(frame)))
			if _, err := w.Write(hdr[:]); err != nil {
				return err
			}
			if _, err := w.Write(frame); err != nil {
				return err
			}
			if flush != nil {
				flush()
			}
		}
	}
}

// StreamCallVideoRx writes length-prefixed decrypted Annex-B H.264 access units ([uint32_be][annexb]) for the active call.
func (m *Manager) StreamCallVideoRx(ctx context.Context, w io.Writer, flush func()) error {
	m.mu.RLock()
	active := m.activeCall
	var ch chan []byte
	var done chan struct{}
	var pliFn func()
	if active != nil {
		ch = active.videoRxCh
		done = active.done
		pliFn = active.videoPLIFn
	}
	m.mu.RUnlock()
	if active == nil || ch == nil || done == nil {
		return errors.New("no active call video stream")
	}
	if pliFn != nil {
		pliFn()
		time.AfterFunc(800*time.Millisecond, pliFn)
	}
	if flush != nil {
		flush()
	}
	var hdr [4]byte
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			return nil
		case frame := <-ch:
			if len(frame) == 0 || len(frame) > 1<<20 {
				continue
			}
			binary.BigEndian.PutUint32(hdr[:], uint32(len(frame)))
			if _, err := w.Write(hdr[:]); err != nil {
				return err
			}
			if _, err := w.Write(frame); err != nil {
				return err
			}
			if flush != nil {
				flush()
			}
		}
	}
}

// WriteCallAudioTx reads length-prefixed Opus frames ([uint16_be][opus]), SFrame-encrypts each
// frame with the active call TX keyring, and writes it onto the outbound WebRTC audio track.
func (m *Manager) WriteCallAudioTx(ctx context.Context, r io.Reader) error {
	m.mu.RLock()
	active := m.activeCall
	var txSFrame *sframeKeyRing
	var track *webrtc.TrackLocalStaticSample
	var done chan struct{}
	if active != nil {
		txSFrame = active.txSFrame
		track = active.audioTrack
		done = active.done
	}
	m.mu.RUnlock()
	if active == nil || txSFrame == nil || track == nil || done == nil {
		return errors.New("no active call audio tx track")
	}

	var hdr [2]byte
	buf := make([]byte, 4096)
	var sent uint64
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			return nil
		default:
		}
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		n := int(binary.BigEndian.Uint16(hdr[:]))
		if n <= 0 || n > len(buf) {
			return fmt.Errorf("invalid tx opus frame length %d", n)
		}
		if _, err := io.ReadFull(r, buf[:n]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}

		ctr := active.txSFrameCtr.Add(1)
		encrypted, err := txSFrame.EncryptFrame(buf[:n], 1, ctr)
		if err != nil {
			return fmt.Errorf("sframe encrypt tx: %w", err)
		}
		if err := track.WriteSample(media.Sample{
			Data:     encrypted,
			Duration: 20 * time.Millisecond,
		}); err != nil {
			m.logger.Warn().Err(err).Uint64("sent", sent).Msg("WebRTC audio TX WriteSample error")
			return err
		}
		sent++
		if sent <= 3 || sent%250 == 0 {
			m.logger.Info().
				Uint64("sent", sent).
				Uint64("ctr", ctr).
				Int("opus_len", n).
				Int("enc_len", len(encrypted)).
				Msg("WebRTC audio TX sent")
		}
	}
}

func splitAnnexBNALs(annexB []byte) [][]byte {
	var starts []int
	var scLens []int
	for i := 0; i+2 < len(annexB); {
		if annexB[i] == 0 && annexB[i+1] == 0 {
			if i+3 < len(annexB) && annexB[i+2] == 0 && annexB[i+3] == 1 {
				starts = append(starts, i)
				scLens = append(scLens, 4)
				i += 4
				continue
			}
			if annexB[i+2] == 1 {
				starts = append(starts, i)
				scLens = append(scLens, 3)
				i += 3
				continue
			}
		}
		i++
	}
	if len(starts) == 0 {
		if len(annexB) == 0 {
			return nil
		}
		return [][]byte{annexB}
	}
	var out [][]byte
	for idx := range starts {
		begin := starts[idx] + scLens[idx]
		end := len(annexB)
		if idx+1 < len(starts) {
			end = starts[idx+1]
		}
		if end > begin {
			out = append(out, annexB[begin:end])
		}
	}
	return out
}

func encryptAnnexBVideoNALs(txSFrame *sframeKeyRing, kid uint64, nextCtr func() uint64, annexB []byte) ([][]byte, error) {
	nals := splitAnnexBNALs(annexB)
	if len(nals) == 0 {
		return nil, errors.New("empty annex-b access unit")
	}
	outNALs := make([][]byte, 0, len(nals))
	var preNALs [][]byte
	for _, nal := range nals {
		if len(nal) == 0 {
			continue
		}
		nt := nal[0] & 0x1f
		if nt == 7 {
			nal = webrtcRewriteSPS(nal)
		}
		if (nt == 1 || nt == 5) && len(nal) >= 3 && txSFrame != nil {
			nal = normalizeH264SliceHeader(nal)
			ctr := nextCtr()
			aadPrefix := make([]byte, 0, 64)
			for _, pre := range preNALs {
				aadPrefix = append(aadPrefix, 0x00, 0x00, 0x01)
				aadPrefix = append(aadPrefix, pre...)
			}
			aadPrefix = append(aadPrefix, 0x00, 0x00, 0x01)
			aadPrefix = append(aadPrefix, nal[:2]...)
			encNal, err := txSFrame.EncryptFrameWithPrefixAAD(nal, 2, aadPrefix, kid, ctr)
			if err != nil {
				return nil, err
			}
			outNALs = append(outNALs, encNal)
			continue
		}
		if nt == 7 || nt == 8 || nt == 6 {
			preNALs = append(preNALs, nal)
		}
		outNALs = append(outNALs, nal)
	}
	return outNALs, nil
}

func encryptAnnexBVideoAccessUnit(txSFrame *sframeKeyRing, kid uint64, nextCtr func() uint64, annexB []byte) ([]byte, error) {
	nals, err := encryptAnnexBVideoNALs(txSFrame, kid, nextCtr, annexB)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	for _, nal := range nals {
		out.Write([]byte{0x00, 0x00, 0x00, 0x01})
		out.Write(nal)
	}
	return out.Bytes(), nil
}

// packetizeH264NALsToRTP fragments individual NAL units per RFC 6184 without scanning encrypted bytes for Annex-B start codes.
func packetizeH264NALsToRTP(nals [][]byte, maxPayload int) [][]byte {
	if maxPayload < 12 {
		maxPayload = 1180
	}
	var pkts [][]byte
	for _, nal := range nals {
		if len(nal) == 0 {
			continue
		}
		if len(nal) <= maxPayload {
			p := make([]byte, len(nal))
			copy(p, nal)
			pkts = append(pkts, p)
			continue
		}
		fuIndicator := (nal[0] & 0xe0) | 28
		nalType := nal[0] & 0x1f
		body := nal[1:]
		chunkMax := maxPayload - 2
		for off := 0; off < len(body); off += chunkMax {
			end := off + chunkMax
			if end > len(body) {
				end = len(body)
			}
			fuHdr := nalType
			if off == 0 {
				fuHdr |= 0x80
			}
			if end == len(body) {
				fuHdr |= 0x40
			}
			p := make([]byte, 2+(end-off))
			p[0] = fuIndicator
			p[1] = fuHdr
			copy(p[2:], body[off:end])
			pkts = append(pkts, p)
		}
	}
	return pkts
}

func containsH264IDR(annexB []byte) bool {
	for _, nal := range splitAnnexBNALs(annexB) {
		if len(nal) > 0 && (nal[0]&0x1f) == 5 {
			return true
		}
	}
	return false
}

// WriteCallVideoTx reads length-prefixed Annex-B H.264 access units ([uint32_be][annexb]),
// SFrame-encrypts VCL NALs with Meta's H.264 layout, and packetizes them as RFC 6184 RTP onto active.videoTrack.
func (m *Manager) WriteCallVideoTx(ctx context.Context, r io.Reader) error {
	m.mu.RLock()
	active := m.activeCall
	var txSFrame *sframeKeyRing
	var track *webrtc.TrackLocalStaticRTP
	var done chan struct{}
	var pliCh chan struct{}
	if active != nil {
		txSFrame = active.txSFrame
		track = active.videoTrack
		done = active.done
		pliCh = active.videoTxPLICh
	}
	m.mu.RUnlock()
	if active == nil || txSFrame == nil || track == nil || done == nil {
		return errors.New("no active call video tx track")
	}

	var hdr [4]byte
	buf := make([]byte, 512*1024)
	var sent uint64
	var rtpSeq uint16
	var rtpTS uint32
	var lastSampleAt time.Time
	var lastKeyAU []byte
	var firstKeyAt time.Time
	var lastPLISentAt time.Time
	startupResendDone := false
	gfdID := 0
	gfdChecked := false
	var gfdFrame uint16
	gfdW, gfdH := 0, 0

	sendAU := func(raw []byte, stepDur time.Duration) error {
		var lastCtr uint64
		nals, err := encryptAnnexBVideoNALs(txSFrame, 1, func() uint64 {
			lastCtr = active.txSFrameCtr.Add(1)
			return lastCtr
		}, raw)
		if err != nil {
			return fmt.Errorf("sframe encrypt video tx: %w", err)
		}
		payloads := packetizeH264NALsToRTP(nals, 1180)
		if !gfdChecked && active.videoSender != nil {
			gfdChecked = true
			for _, e := range active.videoSender.GetParameters().HeaderExtensions {
				if e.URI == gfdURI {
					gfdID = e.ID
					break
				}
			}
		}
		isKey := containsH264IDR(raw)
		if gfdID > 0 && isKey && gfdW == 0 {
			for _, nal := range splitAnnexBNALs(raw) {
				if len(nal) > 0 && nal[0]&0x1f == 7 {
					gfdW, gfdH = h264SPSResolution(nal)
					break
				}
			}
		}
		gfdFrame++
		if !lastSampleAt.IsZero() {
			rtpTS += uint32(stepDur.Nanoseconds() * 90000 / int64(time.Second))
		}
		lastSampleAt = time.Now()
		for i, payload := range payloads {
			pkt := &rtp.Packet{
				Header: rtp.Header{
					Version:        2,
					SequenceNumber: rtpSeq,
					Timestamp:      rtpTS,
					Marker:         i == len(payloads)-1,
				},
				Payload: payload,
			}
			if gfdID > 0 {
				_ = pkt.Header.SetExtension(uint8(gfdID), gfdBytes(i == 0, i == len(payloads)-1, isKey, gfdFrame, gfdW, gfdH))
			}
			rtpSeq++
			if err := track.WriteRTP(pkt); err != nil {
				m.logger.Warn().Err(err).Uint64("sent", sent).Msg("WebRTC video TX WriteRTP error")
				return err
			}
		}
		sent++
		if sent <= 3 || sent%100 == 0 {
			m.logger.Info().
				Uint64("sent", sent).
				Uint64("ctr", lastCtr).
				Int("raw_len", len(raw)).
				Int("nals", len(nals)).
				Int("pkts", len(payloads)).
				Msg("WebRTC video TX sent")
		}
		return nil
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-done:
			return nil
		default:
		}
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		n := int(binary.BigEndian.Uint32(hdr[:]))
		if n <= 0 || n > len(buf) {
			return fmt.Errorf("invalid tx video frame length %d", n)
		}
		if _, err := io.ReadFull(r, buf[:n]); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}

		raw := buf[:n]
		if containsH264IDR(raw) {
			lastKeyAU = append(lastKeyAU[:0], raw...)
			if firstKeyAt.IsZero() {
				firstKeyAt = time.Now()
			}
		}

		now := time.Now()
		dur := 66 * time.Millisecond
		if !lastSampleAt.IsZero() {
			dur = now.Sub(lastSampleAt)
			if dur < 25*time.Millisecond {
				dur = 25 * time.Millisecond
			} else if dur > 200*time.Millisecond {
				dur = 200 * time.Millisecond
			}
		}
		if err := sendAU(raw, dur); err != nil {
			return err
		}

		if pliCh != nil {
			select {
			case <-pliCh:
				if len(lastKeyAU) > 0 && time.Since(lastPLISentAt) >= 250*time.Millisecond {
					lastPLISentAt = time.Now()
					if err := sendAU(lastKeyAU, 33*time.Millisecond); err != nil {
						return err
					}
					m.logger.Info().Msg("WebRTC video TX PLI keyframe resend")
				}
			default:
			}
		}
		if !startupResendDone && len(lastKeyAU) > 0 && !firstKeyAt.IsZero() && time.Since(firstKeyAt) >= 350*time.Millisecond {
			startupResendDone = true
			if err := sendAU(lastKeyAU, 33*time.Millisecond); err != nil {
				return err
			}
			m.logger.Info().Msg("WebRTC video TX startup IDR resend")
		}
	}
}

func summarizeVideoSDP(sdp string) string {
	var out []string
	inVideo := false
	for _, raw := range strings.Split(sdp, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "m=") {
			inVideo = strings.HasPrefix(line, "m=video")
			if inVideo {
				out = append(out, line)
			}
			continue
		}
		if !inVideo {
			continue
		}
		if strings.HasPrefix(line, "a=mid:") ||
			strings.HasPrefix(line, "a=rtpmap:") ||
			strings.HasPrefix(line, "a=fmtp:") ||
			strings.HasPrefix(line, "a=ssrc:") ||
			line == "a=sendonly" ||
			line == "a=sendrecv" ||
			line == "a=recvonly" ||
			line == "a=inactive" {
			out = append(out, line)
		}
	}
	res := strings.Join(out, " | ")
	if len(res) > 420 {
		return res[:420] + "..."
	}
	return res
}

// reassembleH264FUA reassembles RFC 6184 Type-28 FU-A packet payloads into a single NAL payload.
func reassembleH264FUA(pkts [][]byte) ([]byte, bool) {
	if len(pkts) == 0 {
		return nil, false
	}
	hasFUA := false
	for _, p := range pkts {
		if len(p) >= 2 && (p[0]&0x1f) == 28 {
			hasFUA = true
			break
		}
	}
	if !hasFUA {
		return nil, false
	}
	var out bytes.Buffer
	for _, p := range pkts {
		if len(p) >= 2 && (p[0]&0x1f) == 28 {
			fuInd := p[0]
			fuHdr := p[1]
			startBit := (fuHdr & 0x80) != 0
			if startBit {
				nalHdr := (fuInd & 0xe0) | (fuHdr & 0x1f)
				out.WriteByte(nalHdr)
			}
			out.Write(p[2:])
		} else {
			out.Write(p)
		}
	}
	return out.Bytes(), true
}

func sliceHex(b []byte, limit int, fromEnd bool) string {
	if len(b) == 0 {
		return ""
	}
	if len(b) > limit {
		if fromEnd {
			b = b[len(b)-limit:]
		} else {
			b = b[:limit]
		}
	}
	return hex.EncodeToString(b)
}

// extractH264NALs extracts individual H.264 NAL units from an RTP access unit (single NAL, STAP-A 24, FU-A 28).
func extractH264NALs(pkts [][]byte) [][]byte {
	var nals [][]byte
	var fuaBuf bytes.Buffer
	inFU := false
	for _, p := range pkts {
		if len(p) == 0 {
			continue
		}
		nalType := p[0] & 0x1f
		switch nalType {
		case 28: // FU-A
			if len(p) < 2 {
				continue
			}
			ind := p[0]
			hdr := p[1]
			start := (hdr & 0x80) != 0
			end := (hdr & 0x40) != 0
			if start {
				fuaBuf.Reset()
				fuaBuf.WriteByte((ind & 0xe0) | (hdr & 0x1f))
				fuaBuf.Write(p[2:])
				inFU = true
			} else if inFU {
				fuaBuf.Write(p[2:])
			}
			if inFU && end {
				cp := make([]byte, fuaBuf.Len())
				copy(cp, fuaBuf.Bytes())
				nals = append(nals, cp)
				fuaBuf.Reset()
				inFU = false
			}
		case 24: // STAP-A
			fuaBuf.Reset()
			inFU = false
			off := 1
			for off+2 <= len(p) {
				nlen := int(binary.BigEndian.Uint16(p[off : off+2]))
				off += 2
				if nlen <= 0 || off+nlen > len(p) {
					break
				}
				cp := make([]byte, nlen)
				copy(cp, p[off:off+nlen])
				nals = append(nals, cp)
				off += nlen
			}
		default:
			fuaBuf.Reset()
			inFU = false
			cp := make([]byte, len(p))
			copy(cp, p)
			nals = append(nals, cp)
		}
	}
	return nals
}

func decryptMetaVideoNAL(sframe *sframeKeyRing, nal []byte, preNALs [][]byte) ([]byte, string, bool) {
	if sframe == nil || len(nal) == 0 {
		return nal, "", true
	}
	nalType := nal[0] & 0x1f
	if !sframe.HasKey() {
		if nalType == 1 || nalType == 5 {
			return nil, "", false
		}
		return nal, "", true
	}
	if nalType == 1 {
		if plain, _, _, err := sframe.decryptFrameAdvanced(nal, 2, 8, 7, false); err == nil {
			return plain, "", true
		}
		if plain, _, _, err := sframe.decryptFrameAdvanced(nal, 2, 8, 7, true); err == nil {
			return plain, "p:unesc", true
		}
		if plain, _, _, err := sframe.decryptFrameAdvanced(nal, 1, 8, 7, false); err == nil {
			return plain, "p:len1", true
		}
		if plain, _, _, err := sframe.decryptFrameAdvanced(nal, 0, 8, 0, false); err == nil {
			return plain, "p:aad0", true
		}
		return nil, "", false
	}
	if nalType == 5 {
		if plain, _, _, err := sframe.decryptFrameAdvanced(nal, 2, 8, 7, false); err == nil {
			return plain, "idr:p2_aad7", true
		}
		if plain, _, _, err := sframe.decryptFrameAdvanced(nal, 2, 8, 7, true); err == nil {
			return plain, "idr:p2_aad7_unesc", true
		}
		type preparedCandidate struct {
			prefix []byte
			body   []byte
			unesc  bool
			entry  *sframeKeyEntry
			kid    uint64
			ctr    uint64
			tlen   int
		}
		prepareBodies := func(pLen int) []preparedCandidate {
			if pLen < 0 || pLen >= len(nal) {
				return nil
			}
			prefix := nal[:pLen]
			rawBody := nal[pLen:]
			var out []preparedCandidate
			tryBody := func(body []byte, unesc bool) {
				kid, ctr, tlen, err := parseSFrameTrailer(body)
				if err != nil {
					return
				}
				entry, err := sframe.getEntry(kid)
				if err != nil {
					return
				}
				out = append(out, preparedCandidate{
					prefix: prefix,
					body:   body,
					unesc:  unesc,
					entry:  entry,
					kid:    kid,
					ctr:    ctr,
					tlen:   tlen,
				})
			}
			tryBody(rawBody, false)
			unescBody := unescapeH264RBSP(rawBody)
			if len(unescBody) != len(rawBody) {
				tryBody(unescBody, true)
			}
			return out
		}
		if len(preNALs) > 0 {
			sc3 := []byte{0x00, 0x00, 0x01}
			sc4 := []byte{0x00, 0x00, 0x00, 0x01}
			for _, pLen := range []int{2, 1, 3, 4} {
				cands := prepareBodies(pLen)
				if len(cands) == 0 {
					continue
				}
				var p3, p4, pMix []byte
				for _, pre := range preNALs {
					p3 = append(p3, sc3...)
					p3 = append(p3, pre...)
					p4 = append(p4, sc4...)
					p4 = append(p4, pre...)
					pMix = append(pMix, sc4...)
					pMix = append(pMix, pre...)
				}
				p3 = append(p3, sc3...)
				p3 = append(p3, nal[:pLen]...)
				p4 = append(p4, sc4...)
				p4 = append(p4, nal[:pLen]...)
				pMix = append(pMix, sc3...)
				pMix = append(pMix, nal[:pLen]...)
				for idx, aadPrefix := range [][]byte{p3, p4, pMix} {
					for _, tf := range []bool{true, false} {
						for _, cand := range cands {
							for _, tl := range []int{8, 10, 16} {
								if plain, _, _, err := decryptPreparedWithPrefixAAD(cand.prefix, cand.body, cand.entry, cand.kid, cand.ctr, cand.tlen, tl, aadPrefix, tf); err == nil {
									return plain, fmt.Sprintf("idr:au%d_p%d_tl%d_tf%v_u%v", idx, pLen, tl, tf, cand.unesc), true
								}
							}
						}
					}
				}
			}
		}
		for _, pLen := range []int{0, 1, 2, 3, 4, 5, 6} {
			cands := prepareBodies(pLen)
			for _, cand := range cands {
				for _, tl := range []int{8, 10, 16} {
					for _, am := range []int{7, 5, 4, 6, 8, 9, 10, 11, 12, 0, 1, 2, 3} {
						if pLen == 0 && (am == 1 || am == 2 || am == 9) {
							continue
						}
						if plain, _, _, err := decryptPreparedAdvanced(cand.prefix, cand.body, cand.entry, cand.kid, cand.ctr, cand.tlen, tl, am); err == nil {
							return plain, fmt.Sprintf("idr:p%d_tl%d_am%d_u%v", pLen, tl, am, cand.unesc), true
						}
					}
				}
			}
		}
		return nil, "", false
	}
	if nalType == 7 || nalType == 8 || nalType == 6 {
		if plain, _, _, err := sframe.decryptFrameAdvanced(nal, 2, 8, 7, false); err == nil {
			return plain, "", true
		}
		if plain, _, _, err := sframe.decryptFrameAdvanced(nal, 0, 8, 0, false); err == nil {
			return plain, "", true
		}
		return nal, "", true
	}
	if plain, _, _, err := sframe.decryptFrameAdvanced(nal, 2, 8, 7, false); err == nil {
		return plain, "", true
	}
	return nal, "", true
}

func (m *Manager) probeVideoTrack(active *activeCallState, track *webrtc.TrackRemote, pc *webrtc.PeerConnection, sframe *sframeKeyRing) {
	codec := track.Codec()
	ssrc := uint32(track.SSRC())
	m.logger.Info().
		Str("mime", codec.MimeType).
		Uint8("pt", uint8(track.PayloadType())).
		Uint32("ssrc", ssrc).
		Str("id", track.ID()).
		Str("stream_id", track.StreamID()).
		Str("rid", track.RID()).
		Msg("WebRTC remote video track")

	sendPLI := func() {
		if pc == nil || ssrc == 0 {
			return
		}
		_ = pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: ssrc}})
	}
	if active != nil {
		m.mu.Lock()
		if m.activeCall == active {
			active.videoPLIFn = sendPLI
		}
		m.mu.Unlock()
	}
	sendPLI()

	const maxFrameBuf = 512 * 1024
	const maxFramePkts = 128

	var frameCount uint64
	var okCount uint64
	var missCount uint64
	var loggedSPS bool
	var loggedIDR bool
	var lastMissPLI time.Time
	jitter := newVideoJitter()

	for {
		pkt, _, readErr := track.ReadRTP()
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				m.logger.Debug().Err(readErr).Msg("WebRTC video track read ended")
			}
			return
		}
		if len(pkt.Payload) == 0 || len(pkt.Payload) > maxFrameBuf {
			continue
		}
		cp := make([]byte, len(pkt.Payload))
		copy(cp, pkt.Payload)
		frames, wantKey := jitter.push(rxPkt{
			seq:     pkt.SequenceNumber,
			ts:      pkt.Timestamp,
			marker:  pkt.Marker,
			payload: cp,
		}, time.Now())
		if wantKey && time.Since(lastMissPLI) >= 800*time.Millisecond {
			lastMissPLI = time.Now()
			sendPLI()
		}
		for _, jf := range frames {
			frameCount++
			pkts := jf.pkts
			if len(pkts) > maxFramePkts {
				pkts = pkts[:maxFramePkts]
			}
			nals := extractH264NALs(pkts)
			var au bytes.Buffer
			var preNALs [][]byte
			hasSPS := false
			hasPPS := false
			hasIDR := false
			for _, nal := range nals {
				decNal, decMode, ok := decryptMetaVideoNAL(sframe, nal, preNALs)
				if !ok || len(decNal) == 0 {
					missCount++
					if time.Since(lastMissPLI) >= 800*time.Millisecond {
						lastMissPLI = time.Now()
						sendPLI()
					}
					if missCount <= 5 {
						m.logger.Warn().
							Uint64("frame", frameCount).
							Uint8("nal_hdr", nal[0]).
							Int("len", len(nal)).
							Int("pre_nals", len(preNALs)).
							Str("hex_prefix", sliceHex(nal, 16, false)).
							Str("hex_suffix", sliceHex(nal, 16, true)).
							Msg("WebRTC video NAL SFrame decrypt failed")
					}
					continue
				}
				nt := decNal[0] & 0x1f
				if nt == 7 {
					hasSPS = true
					preNALs = append(preNALs, decNal)
				} else if nt == 8 {
					hasPPS = true
					preNALs = append(preNALs, decNal)
				} else if nt == 6 {
					preNALs = append(preNALs, decNal)
				} else if nt == 5 {
					hasIDR = true
					if decMode != "" && !loggedIDR {
						m.logger.Info().Str("idr_mode", decMode).Int("pre_nals", len(preNALs)).Int("len", len(decNal)).Msg("WebRTC video IDR SFrame OK")
					}
				}
				au.Write([]byte{0x00, 0x00, 0x00, 0x01})
				au.Write(decNal)
			}
			if au.Len() > 0 {
				okCount++
				if (hasSPS && !loggedSPS) || (hasIDR && !loggedIDR) || okCount == 1 || (okCount%100) == 0 {
					if hasSPS {
						loggedSPS = true
					}
					if hasIDR {
						loggedIDR = true
					}
					m.logger.Info().
						Uint64("ok", okCount).
						Uint64("miss", missCount).
						Int("nals", len(nals)).
						Int("au_len", au.Len()).
						Bool("sps", hasSPS).
						Bool("pps", hasPPS).
						Bool("idr", hasIDR).
						Msg("WebRTC video Annex-B frame")
				}
				if active != nil && active.videoRxCh != nil {
					out := make([]byte, au.Len())
					copy(out, au.Bytes())
					select {
					case active.videoRxCh <- out:
					default:
						select {
						case <-active.videoRxCh:
						default:
						}
						select {
						case active.videoRxCh <- out:
						default:
						}
					}
				}
			} else if frameCount <= 3 {
				sendPLI()
			}
		}
	}
}

// SetCallMediaState reports microphone/camera enable transitions to Meta's SFU via ClientMediaUpdateRequest.
func (m *Manager) SetCallMediaState(_ context.Context, audioEnabled, videoEnabled *bool) error {
	m.mu.Lock()
	active := m.activeCall
	stream := m.rtcStream
	sessionID := m.rtcSessionID
	selfUserID := ""
	if m.userID > 0 {
		selfUserID = strconv.FormatInt(m.userID, 10)
	}
	if active == nil || stream == nil {
		m.mu.Unlock()
		return nil
	}
	if audioEnabled != nil {
		active.audioEnabled = *audioEnabled
	}
	if videoEnabled != nil {
		active.videoEnabled = *videoEnabled
		if *videoEnabled && active.info.CallType != "video" {
			active.info.CallType = "video"
		}
	}
	if active.mediaVersion < 0 {
		active.mediaVersion = 0
	}
	active.mediaUpdateRetries = 0
	fromVer := active.mediaVersion
	toVer := fromVer + 1
	active.mediaVersion = toVer
	active.seq++
	seq := active.seq
	confName := active.info.ConferenceName
	srvInfo := active.info.ServerInfoData
	audioID := active.audioTrackID
	videoID := active.videoTrackID
	aEn := active.audioEnabled
	vEn := active.videoEnabled
	m.mu.Unlock()

	if audioID == "" && videoID == "" {
		return nil
	}
	m.logger.Info().
		Int64("from_ver", fromVer).
		Int64("to_ver", toVer).
		Bool("audio_enabled", aEn).
		Bool("video_enabled", vEn).
		Msg("RP signaling: sending ClientMediaUpdateRequest")
	payload := EncodeClientMediaUpdateRequest(
		confName,
		srvInfo,
		nextRTCTxID(),
		sessionID,
		selfUserID,
		seq,
		fromVer,
		toVer,
		audioID,
		aEn,
		videoID,
		vEn,
	)
	m.sendRPSignalingPayload(stream, payload, "ClientMediaUpdateRequest")
	return nil
}

// Avoid unused import error if dgw helper types are referenced later.
var _ *dgw.PersistentStream
