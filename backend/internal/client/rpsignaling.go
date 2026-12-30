package client

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
)

const (
	defaultFBAppID = "2220391788200892"
	rpSignalingURL = "https://gateway.facebook.com/ws/rpsignaling"
)

// CallEvent represents an incoming, outgoing, or updated Multiway call state emitted on /events.
type CallEvent struct {
	State          string       `json:"state"`
	Direction      string       `json:"direction,omitempty"`
	CallType       string       `json:"call_type"`
	CallerID         string       `json:"caller_id,omitempty"`
	CallerName       string       `json:"caller_name,omitempty"`
	CallerNickname   string       `json:"caller_nickname,omitempty"`
	CallerAvatarPath string       `json:"caller_avatar_path,omitempty"`
	ConferenceName   string       `json:"conference_name,omitempty"`
	ServerInfoData string       `json:"server_info_data,omitempty"`
	TransactionID  string       `json:"transaction_id,omitempty"`
	Reason         string       `json:"reason,omitempty"`
	E2eeRequired     bool         `json:"e2ee_required"`
	ConnectedAt      int64        `json:"connected_at,omitempty"`
	Turn             *RTCTurnInfo `json:"turn,omitempty"`
}

var rtcSessionCounter atomic.Uint64

func newRTCSessionID() string {
	seq := rtcSessionCounter.Add(1)
	base := uint64(time.Now().UnixNano()) + seq*104729
	return strconv.FormatUint(1000000000+(base%8999999999), 10)
}

func (m *Manager) connectRPSignaling() {
	m.rtcMu.Lock()
	defer m.rtcMu.Unlock()

	m.mu.Lock()
	cli := m.cli
	userID := m.userID
	loggedIn := m.loggedIn
	if !loggedIn || cli == nil || userID <= 0 || m.rtcSock != nil {
		m.mu.Unlock()
		return
	}
	origin := cli.GetEndpoint("base_url")
	dialOpts := *cli.GetHTTP().GetWebsocketDialer()
	ctx, cancel := context.WithCancel(context.Background())
	sessionID := newRTCSessionID()

	var established atomic.Bool
	var sock *dgw.Socket
	sock = dgw.NewSocket(dgw.SocketOptions{
		GetCookies: func() string {
			m.mu.RLock()
			c := m.cli
			m.mu.RUnlock()
			if c == nil || c.GetCookies() == nil {
				return ""
			}
			return c.GetCookies().String()
		},
		OnConnect: func(sCtx context.Context, s *dgw.Socket, _ func(error)) error {
			stream, err := s.EstablishStream(sCtx, dgw.StreamInit{
				Parameters:   json.RawMessage("{}"),
				LogName:      "rpsignaling",
				FrameHandler: m.handleRPSignalingFrame,
			})
			if err != nil {
				return err
			}
			m.mu.Lock()
			streamSet := (m.rtcSock == s)
			if streamSet {
				m.rtcStream = stream
				if m.activeCall == nil {
					m.rtcSessionID = newRTCSessionID()
				}
			}
			m.mu.Unlock()
			established.Store(true)
			m.logger.Info().Bool("rtc_stream_set", streamSet).Msg("RP signaling stream established")
			return nil
		},
		Origin:         origin,
		WSURL:          rpSignalingURL,
		DialOpts:       dialOpts,
		Log:            m.logger.With().Str("socket", "rpsignaling").Logger(),
		Facebook:       true,
		LoggingID:      true,
		AppStreamGroup: "group1",
		ExtraQuery:     map[string]string{"x-dgw-app-useUnifiedStream": "true"},
		AppID:          defaultFBAppID,
		UserID:         strconv.FormatInt(userID, 10),
	})

	m.rtcCancel = cancel
	m.rtcSock = sock
	m.rtcSessionID = sessionID
	m.mu.Unlock()

	go m.runRPSignalingLoop(ctx, sock, &established)
}

func (m *Manager) runRPSignalingLoop(ctx context.Context, sock *dgw.Socket, established *atomic.Bool) {
	backoff := 1 * time.Second
	for {
		start := time.Now()
		err := sock.Connect(ctx)
		wasEstablished := established != nil && established.Swap(false)
		var staleCall *activeCallState
		m.mu.Lock()
		if m.rtcSock == sock {
			m.rtcStream = nil
			if m.activeCall != nil {
				st := m.activeCall.info.State
				if st == "calling" || st == "ringing" || st == "ringing_out" {
					staleCall = m.activeCall
				}
			}
		}
		m.mu.Unlock()
		if staleCall != nil {
			m.endActiveCall(staleCall, "signaling_disconnected", false)
		}
		if ctx.Err() != nil {
			return
		}
		// Only reset backoff if the signaling stream actually connected and stayed up;
		// a 20s offline DNS/TCP dial timeout must keep backing off.
		if wasEstablished && time.Since(start) > 15*time.Second {
			backoff = 1 * time.Second
		}
		m.logger.Warn().Err(err).Dur("reconnect_in", backoff).Msg("RP signaling disconnected, reconnecting")
		select {
		case <-ctx.Done():
			return
		case <-m.rtcWake:
			backoff = 1 * time.Second
			continue
		case <-time.After(backoff):
		}
		if backoff < 60*time.Second {
			backoff *= 2
			if backoff > 60*time.Second {
				backoff = 60 * time.Second
			}
		}
	}
}

func (m *Manager) handleRPSignalingFrame(_ context.Context, frame []byte) error {
	msg, err := DecodeSignalingMessage(frame)
	if err != nil {
		m.logger.Warn().Int("len", len(frame)).Err(err).Msg("RP signaling: failed to decode frame")
		return nil
	}

	ev := m.logger.Info().
		Int32("hdr_type", msg.Header.Type).
		Int16("body_type", msg.BodyType).
		Int32("status", msg.Header.StatusCode).
		Int16("resp_code", msg.Header.ResponseStatusCode).
		Str("err_msg", msg.Header.ErrorMessage).
		Str("conference", msg.Header.ConferenceName).
		Str("tx_id", msg.Header.TransactionID).
		Int64("seq", msg.Header.Seq)
	if msg.BodyType == 0 || (msg.BodyType == 16 && msg.Header.StatusCode != 200) || (msg.BodyType == 2 && msg.JoinSDP == "") {
		if len(msg.Header.ExtraMap) > 0 {
			ev = ev.Interface("extra", msg.Header.ExtraMap)
		}
		preview := frame
		if len(preview) > 512 {
			preview = preview[:512]
		}
		ev = ev.Str("raw_hex", hex.EncodeToString(preview))
	}
	ev.Msg("RP signaling received")

	if msg.Header.TransactionID != "" {
		m.mu.Lock()
		ch := m.rtcJoinWaiters[msg.Header.TransactionID]
		m.mu.Unlock()
		if ch != nil && (msg.BodyType == 2 || msg.Header.StatusCode >= 300) {
			m.handleRPJoinResponse(msg, ch)
		}
	}

	switch {
	case msg.BodyType == 3:
		m.handleRPServerMediaUpdateRequest(msg)
	case msg.BodyType == 6:
		m.handleRPIceCandidateRequest(msg)
	case msg.BodyType == 8 && msg.Ring != nil:
		m.handleRPRingRequest(msg)
	case msg.BodyType == 10 && msg.Dismiss != nil:
		m.handleRPDismissRequest(msg)
	case msg.BodyType == 11:
		m.handleRPConferenceStateRequest(msg)
	case msg.BodyType == 16:
		m.handleRPClientMediaUpdateResponse(msg)
	case msg.BodyType == 17:
		m.handleRPDataMessageRequest(msg)
	case msg.BodyType == 32:
		m.handleRPNotifyRequest(msg)
	}
	return nil
}

func (m *Manager) nextRTCOutgoingSeq() (stream *dgw.PersistentStream, sessionID string, seq int64) {
	m.mu.Lock()
	stream = m.rtcStream
	sessionID = m.rtcSessionID
	seq = 1
	if m.activeCall != nil {
		m.activeCall.seq++
		seq = m.activeCall.seq
	}
	m.mu.Unlock()
	return stream, sessionID, seq
}

func isParticipantEnded(st int32) bool {
	return (st >= 1 && st <= 5) || st >= 10
}

func (m *Manager) handleRPConferenceStateRequest(msg *RTCMessage) {
	stream, sessionID, seq := m.nextRTCOutgoingSeq()
	if stream != nil {
		ack := EncodeConferenceStateResponse(msg.Header, sessionID, seq, msg.ConferenceVersion)
		go m.sendRPSignalingPayload(stream, ack, "ConferenceStateResponse")
	}

	var activeConf, direction, callerID, prevState, nextState string
	var dropCall *activeCallState
	m.mu.Lock()
	active := m.activeCall
	if active != nil {
		activeConf = active.info.ConferenceName
		direction = active.info.Direction
		callerID = active.info.CallerID
		prevState = active.info.State
		if len(msg.ParticipantStates) > 0 && active.info.ConferenceName == msg.Header.ConferenceName {
			selfKey := ""
			if m.userID > 0 {
				selfKey = strconv.FormatInt(m.userID, 10)
			}
			peerSt, hasPeer := msg.ParticipantStates[active.info.CallerID]
			selfSt, hasSelf := msg.ParticipantStates[selfKey]
			// On incoming calls before connected, self is not yet in the conference so selfSt can be 1..5.
			peerEnded := hasPeer && isParticipantEnded(peerSt)
			selfEnded := hasSelf && active.info.State == "connected" && isParticipantEnded(selfSt)
			if peerEnded || selfEnded {
				dropCall = active
				nextState = "ended"
			} else if active.info.Direction == "outgoing" && hasPeer {
				if (peerSt == 8 || peerSt == 9) && active.info.State != "connected" {
					nextState = "connected"
					if active.connectedAt.IsZero() {
						active.connectedAt = time.Now()
					}
					active.info.ConnectedAt = active.connectedAt.Unix()
				} else if (peerSt == 6 || peerSt == 7) && active.info.State == "calling" {
					nextState = "ringing_out"
				}
				if nextState != "" {
					active.info.State = nextState
					evCopy := active.info
					m.pushEventLocked(Event{Type: "call", Call: &evCopy})
				}
			}
		}
	}
	m.mu.Unlock()
	if dropCall != nil {
		m.endActiveCall(dropCall, "peer_disconnected", false)
	}

	m.logger.Info().
		Str("conference", msg.Header.ConferenceName).
		Int64("version", msg.ConferenceVersion).
		Interface("participants", msg.ParticipantStates).
		Str("active_conf", activeConf).
		Str("direction", direction).
		Str("caller_id", callerID).
		Str("state", prevState).
		Str("next_state", nextState).
		Msg("RP signaling: ConferenceStateRequest")
}

func (m *Manager) handleRPServerMediaUpdateRequest(msg *RTCMessage) {
	stream, sessionID, seq := m.nextRTCOutgoingSeq()
	if stream != nil {
		ack := EncodeServerMediaUpdateResponse(msg.Header, sessionID, seq, msg.ServerMediaUpdateVersion)
		go m.sendRPSignalingPayload(stream, ack, "ServerMediaUpdateResponse")
	}

	if msg.SMUAnswer != "" || msg.SMUPrAnswer != "" {
		m.mu.RLock()
		ansCall := m.activeCall
		if ansCall != nil && ansCall.info.ConferenceName != msg.Header.ConferenceName {
			ansCall = nil
		}
		m.mu.RUnlock()
		if m.handleLateAnswer(ansCall, msg) && len(msg.PeerE2eeBundles) == 0 && len(msg.MediaUpdates) == 0 && msg.JoinRemoteOfferSDP == "" {
			return
		}
	}

	if len(msg.PeerE2eeBundles) == 0 && len(msg.MediaUpdates) == 0 && msg.JoinRemoteOfferSDP == "" {
		return
	}
	m.mu.Lock()
	active := m.activeCall
	var (
		e2eeMsgs   [][]byte
		userID     = m.userID
		confName   = msg.Header.ConferenceName
		srvInfo    = msg.Header.ServerInfoData
		streamRef  = m.rtcStream
		sessID     = m.rtcSessionID
		hasUpdate  bool
	)
	if active != nil && active.info.ConferenceName == confName {
		hasUpdate = len(msg.MediaUpdates) > 0 || msg.JoinRemoteOfferSDP != ""
		if len(msg.PeerE2eeBundles) > 0 && active.e2ee != nil && userID > 0 {
			if srvInfo == "" {
				srvInfo = active.info.ServerInfoData
			}
			selfUserID := strconv.FormatInt(userID, 10)
			e2eeMsgs = m.buildPeerE2eeKeyPayloadsLocked(context.Background(), active, confName, srvInfo, sessID, selfUserID, msg.PeerE2eeBundles)
		}
	}
	m.mu.Unlock()

	if hasUpdate {
		go m.applyRemoteSDPUpdate(active, msg.MediaUpdates, msg.JoinRemoteOfferSDP)
	}
	if streamRef != nil {
		for _, payload := range e2eeMsgs {
			go m.sendRPSignalingPayload(streamRef, payload, "DataMessageRequest(E2eeKey)")
		}
	}
}

func (m *Manager) handleRPClientMediaUpdateResponse(msg *RTCMessage) {
	if msg == nil {
		return
	}
	m.mu.Lock()
	active := m.activeCall
	stream := m.rtcStream
	sessionID := m.rtcSessionID
	selfUserID := ""
	if m.userID > 0 {
		selfUserID = strconv.FormatInt(m.userID, 10)
	}
	if active == nil || active.info.ConferenceName != msg.Header.ConferenceName {
		m.mu.Unlock()
		return
	}
	if msg.Header.StatusCode == 200 {
		if msg.HasClientMediaUpdateVersion && msg.ClientMediaUpdateVersion > active.mediaVersion {
			active.mediaVersion = msg.ClientMediaUpdateVersion
		}
		active.mediaUpdateRetries = 0
		m.mu.Unlock()
		return
	}
	if msg.Header.StatusCode != 409 || active.mediaUpdateRetries >= 2 {
		m.mu.Unlock()
		return
	}
	serverVer := int64(0)
	if msg.HasClientMediaUpdateVersion {
		serverVer = msg.ClientMediaUpdateVersion
	}
	active.mediaUpdateRetries++
	retry := active.mediaUpdateRetries
	fromVer := serverVer
	toVer := serverVer + 1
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
		return
	}
	m.logger.Info().
		Int64("from_ver", fromVer).
		Int64("to_ver", toVer).
		Int("retry", retry).
		Bool("audio_enabled", aEn).
		Bool("video_enabled", vEn).
		Msg("RP signaling: retrying ClientMediaUpdateRequest after 409")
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
	if stream != nil {
		go m.sendRPSignalingPayload(stream, payload, "ClientMediaUpdateRequest")
	}
}

func (m *Manager) handleRPDataMessageRequest(msg *RTCMessage) {
	preview := msg.DataPayload
	if len(preview) > 40 {
		preview = preview[:40]
	}
	m.logger.Info().
		Str("topic", msg.DataTopic).
		Int("payload_len", len(msg.DataPayload)).
		Str("payload_hex_prefix", hex.EncodeToString(preview)).
		Msg("RP signaling: DataMessageRequest")

	if msg.DataTopic == "E2eeKey" && len(msg.DataPayload) > 0 {
		m.mu.RLock()
		var e2ee *callE2EESession
		var sframe *sframeKeyRing
		var selfEp string
		var confName string
		var srvInfo string
		if m.activeCall != nil {
			e2ee = m.activeCall.e2ee
			sframe = m.activeCall.sframe
			selfEp = m.activeCall.selfEndpointID
			confName = m.activeCall.info.ConferenceName
			srvInfo = m.activeCall.info.ServerInfoData
		}
		selfUserID := ""
		if m.userID > 0 {
			selfUserID = strconv.FormatInt(m.userID, 10)
		}
		m.mu.RUnlock()
		if e2ee != nil {
			sender, kind, pt, err := e2ee.DecryptE2eeKey(context.Background(), msg.DataPayload)
			if err != nil {
				m.logger.Warn().Err(err).Str("sender", sender).Str("kind", kind).Msg("RP signaling: E2eeKey decrypt failed")
			} else {
				m.logger.Info().
					Str("sender", sender).
					Str("kind", kind).
					Int("pt_len", len(pt)).
					Str("pt_hex", hex.EncodeToString(pt)).
					Msg("RP signaling: E2eeKey DECRYPTED")
				if sframe != nil && len(pt) == sframeChainKeyLen {
					var keyErr error
					if kind == "signal" {
						_, keyErr = sframe.SetNextChainKey(pt)
					} else {
						keyErr = sframe.SetChainKey(1, pt)
					}
					if keyErr != nil {
						m.logger.Warn().Err(keyErr).Msg("RP signaling: set SFrame chain key failed")
					} else {
						m.mu.Lock()
						if m.activeCall != nil && m.activeCall.info.Direction == "outgoing" && m.activeCall.info.State != "connected" {
							m.activeCall.info.State = "connected"
							if m.activeCall.connectedAt.IsZero() {
								m.activeCall.connectedAt = time.Now()
							}
							m.activeCall.info.ConnectedAt = m.activeCall.connectedAt.Unix()
							evCopy := m.activeCall.info
							m.pushEventLocked(Event{Type: "call", Call: &evCopy})
						}
						m.mu.Unlock()
						if sender != "" && selfEp != "" && selfUserID != "" {
							recipientID := strings.SplitN(sender, ":", 2)[0]
							if recipientID != "" && recipientID != selfUserID {
								if ackData, ackErr := e2ee.EncryptE2eeAck(context.Background(), selfEp, sender); ackErr == nil {
									if srvInfo == "" {
										srvInfo = msg.Header.ServerInfoData
									}
									ackStream, ackSess, ackSeq := m.nextRTCOutgoingSeq()
									if ackStream != nil {
										ackPkt := EncodeE2eeKeyDataMessage(confName, srvInfo, nextRTCTxID(), ackSess, selfUserID, recipientID, ackSeq, ackData)
										go m.sendRPSignalingPayload(ackStream, ackPkt, "DataMessageRequest(E2eeKey ack)")
									}
								} else {
									m.logger.Warn().Err(ackErr).Str("sender", sender).Msg("RP signaling: encrypt E2eeKey ack failed")
								}
							}
						}
					}
				}
			}
		}
	}

	stream, sessionID, seq := m.nextRTCOutgoingSeq()
	if stream != nil {
		ack := EncodeDataMessageResponse(msg.Header, sessionID, seq)
		go m.sendRPSignalingPayload(stream, ack, "DataMessageResponse")
	}
}

func (m *Manager) handleRPNotifyRequest(msg *RTCMessage) {
	m.logger.Info().
		Str("topic", msg.NotifyTopic).
		Int32("version", msg.NotifyVersion).
		Msg("RP signaling: NotifyRequest")

	stream, sessionID, seq := m.nextRTCOutgoingSeq()
	if stream != nil {
		ack := EncodeNotifyResponse(msg.Header, sessionID, seq, msg.NotifyTopic, msg.NotifyVersion)
		go m.sendRPSignalingPayload(stream, ack, "NotifyResponse")
	}
}

func (m *Manager) handleRPJoinResponse(msg *RTCMessage, ch chan *RTCMessage) {
	m.logger.Info().
		Int32("status", msg.Header.StatusCode).
		Str("err_msg", msg.Header.ErrorMessage).
		Str("tx_id", msg.Header.TransactionID).
		Int("sdp_len", len(msg.JoinSDP)).
		Int("remote_offer_len", len(msg.JoinRemoteOfferSDP)).
		Msg("RP signaling: JoinResponse")

	select {
	case ch <- msg:
	default:
	}
}

func (m *Manager) resolveCallerNameLocked(cid int64) string {
	if cid <= 0 {
		return ""
	}
	if name := strings.TrimSpace(m.contacts[cid]); name != "" {
		return name
	}
	if mapped := m.mapThreadKeyLocked(cid); mapped != 0 && mapped != cid {
		if name := strings.TrimSpace(m.contacts[mapped]); name != "" {
			return name
		}
		if th := m.threads[mapped]; th != nil && th.Name != "" && !strings.HasPrefix(th.Name, "Thread ") {
			return th.Name
		}
	}
	for k, v := range m.waThreadMap {
		if v == cid {
			if name := strings.TrimSpace(m.contacts[k]); name != "" {
				return name
			}
			if th := m.threads[k]; th != nil && th.Name != "" && !strings.HasPrefix(th.Name, "Thread ") {
				return th.Name
			}
		}
	}
	if th := m.threads[cid]; th != nil && th.Name != "" && !strings.HasPrefix(th.Name, "Thread ") {
		return th.Name
	}
	return ""
}

func (m *Manager) resolveCallerMetaLocked(cid int64) (nickname, avatarPath string) {
	if cid <= 0 {
		return "", ""
	}
	seen := make(map[int64]bool, 4)
	var keys []int64
	addKey := func(k int64) {
		if k > 0 && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	addKey(cid)
	if mapped := m.mapThreadKeyLocked(cid); mapped != 0 {
		addKey(mapped)
	}
	for k, v := range m.waThreadMap {
		if v == cid {
			addKey(k)
		}
	}
	for _, k := range keys {
		if th := m.threads[k]; th != nil {
			if nickname == "" {
				if n := strings.TrimSpace(m.resolvePeerNicknameLocked(th)); n != "" {
					nickname = n
				} else if n := strings.TrimSpace(th.PeerNickname); n != "" {
					nickname = n
				}
			}
			if avatarPath == "" && th.AvatarPath != "" && !strings.Contains(th.AvatarPath, "grp_mock_") {
				avatarPath = th.AvatarPath
			}
		}
		if nickname == "" {
			if nicks := m.threadNicknames[k]; len(nicks) > 0 {
				if n := strings.TrimSpace(nicks[cid]); n != "" {
					nickname = n
				} else if n := strings.TrimSpace(nicks[k]); n != "" {
					nickname = n
				}
			}
		}
		if nickname != "" && avatarPath != "" {
			break
		}
	}
	return nickname, avatarPath
}

func (m *Manager) handleRPRingRequest(msg *RTCMessage) {
	callType := "voice"
	if msg.Ring.RingType == 1 || msg.Ring.RingType == 3 {
		callType = "video"
	}

	m.mu.Lock()
	callerID, _ := strconv.ParseInt(msg.Ring.CallerID, 10, 64)
	callerName := m.resolveCallerNameLocked(callerID)
	callerNickname, callerAvatarPath := m.resolveCallerMetaLocked(callerID)
	cli := m.cli
	confName := msg.Header.ConferenceName
	sessionID := m.rtcSessionID
	selfUserID := ""
	if m.userID > 0 {
		selfUserID = strconv.FormatInt(m.userID, 10)
	}
	stream := m.rtcStream
	callEvt := CallEvent{
		State:            "ringing",
		Direction:        "incoming",
		CallType:         callType,
		CallerID:         msg.Ring.CallerID,
		CallerName:       callerName,
		CallerNickname:   callerNickname,
		CallerAvatarPath: callerAvatarPath,
		ConferenceName:   confName,
		ServerInfoData:   msg.Header.ServerInfoData,
		TransactionID:    msg.Header.TransactionID,
		E2eeRequired:     msg.Ring.E2eeRequired,
		Turn:             msg.Ring.Turn,
	}
	var oldPC interface{ Close() error }
	if m.activeCall != nil && m.activeCall.info.ConferenceName == confName && confName != "" {
		m.mu.Unlock()
		m.logger.Info().Str("conference", confName).Msg("RP signaling: ignoring duplicate RingRequest for active call")
		if stream != nil {
			ack := EncodeRingResponse(msg.Header, sessionID, selfUserID)
			go m.sendRPSignalingPayload(stream, ack, "RingResponse")
		}
		return
	}
	if m.activeCall != nil {
		oldPC = m.activeCall.pc
		m.activeCall.closeDone()
	}
	p2p.rememberRelay(msg.Ring.Turn)
	tid := m.mapThreadKeyLocked(callerID)
	if tid == 0 {
		tid = callerID
	}
	m.rtcSessionID = newRTCSessionID()
	sessionID = m.rtcSessionID
	m.activeCall = &activeCallState{info: callEvt, threadID: tid, seq: 0}
	m.pushEventLocked(Event{
		Type: "call",
		Call: &callEvt,
	})
	m.mu.Unlock()
	if oldPC != nil {
		_ = oldPC.Close()
	}

	if callerName == "" && callerID > 0 && cli != nil {
		go func(id int64, conference string) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			resp, err := cli.ExecuteTasks(ctx, &socket.GetContactsFullTask{ContactID: id})
			if err != nil || resp == nil {
				return
			}
			m.mu.Lock()
			m.ingestTableLocked(resp, false)
			name := m.resolveCallerNameLocked(id)
			nick, avPath := m.resolveCallerMetaLocked(id)
			if (name != "" || nick != "" || avPath != "") && m.activeCall != nil && m.activeCall.info.ConferenceName == conference {
				changed := false
				if name != "" && name != m.activeCall.info.CallerName {
					m.activeCall.info.CallerName = name
					changed = true
				}
				if nick != "" && nick != m.activeCall.info.CallerNickname {
					m.activeCall.info.CallerNickname = nick
					changed = true
				}
				if avPath != "" && avPath != m.activeCall.info.CallerAvatarPath {
					m.activeCall.info.CallerAvatarPath = avPath
					changed = true
				}
				if changed {
					updatedEvt := m.activeCall.info
					m.pushEventLocked(Event{
						Type: "call",
						Call: &updatedEvt,
					})
				}
			}
			m.mu.Unlock()
		}(callerID, confName)
	}

	ev := m.logger.Info().
		Str("caller_id", msg.Ring.CallerID).
		Str("caller_name", callerName).
		Str("call_type", callType).
		Int32("ring_type", msg.Ring.RingType).
		Str("conference", msg.Header.ConferenceName).
		Int32("e2ee_mode", msg.Ring.E2eeMode).
		Bool("e2ee_required", msg.Ring.E2eeRequired).
		Bool("has_stream", stream != nil).
		Str("session_id", sessionID)
	if msg.Ring.Turn != nil {
		ev = ev.Str("turn_ipv4", msg.Ring.Turn.IPv4).Int32("turn_udp_port", msg.Ring.Turn.UDPPort)
	}
	ev.Msg("RP signaling: RingRequest")

	if stream != nil {
		ack := EncodeRingResponse(msg.Header, sessionID, selfUserID)
		go m.sendRPSignalingPayload(stream, ack, "RingResponse")
	} else {
		m.logger.Warn().Str("msg", "RingResponse").Msg("RP signaling: stream nil, cannot send")
	}
}

func (m *Manager) handleRPDismissRequest(msg *RTCMessage) {
	m.mu.Lock()
	sessionID := m.rtcSessionID
	stream := m.rtcStream
	var oldPC interface{ Close() error }
	if m.activeCall != nil && m.activeCall.info.ConferenceName == msg.Header.ConferenceName {
		m.recordCompletedCallLocked(m.activeCall)
		m.activeCall.closeDone()
		if m.activeCall.pc != nil {
			oldPC = m.activeCall.pc
		}
		m.activeCall = nil
		m.rtcSessionID = newRTCSessionID()
	}
	m.pushEventLocked(Event{
		Type: "call",
		Call: &CallEvent{
			State:          "dismissed",
			ConferenceName: msg.Header.ConferenceName,
			ServerInfoData: msg.Header.ServerInfoData,
			TransactionID:  msg.Header.TransactionID,
			Reason:         msg.Dismiss.ReasonText,
		},
	})
	m.mu.Unlock()
	if oldPC != nil {
		_ = oldPC.Close()
	}

	m.logger.Info().
		Str("conference", msg.Header.ConferenceName).
		Int32("reason", msg.Dismiss.Reason).
		Str("reason_text", msg.Dismiss.ReasonText).
		Bool("has_stream", stream != nil).
		Str("session_id", sessionID).
		Msg("RP signaling: DismissRequest")

	if stream != nil {
		ack := EncodeDismissAck(msg.Header, sessionID)
		go m.sendRPSignalingPayload(stream, ack, "DismissAck")
	} else {
		m.logger.Warn().Str("msg", "DismissAck").Msg("RP signaling: stream nil, cannot send")
	}
}

func (m *Manager) sendRPSignalingPayload(stream *dgw.PersistentStream, payload []byte, label string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := stream.SendData(ctx, payload); err != nil {
		m.logger.Warn().Err(err).Str("msg", label).Msg("RP signaling: send failed")
		return
	}
	m.logger.Info().Str("msg", label).Msg("RP signaling: sent")
}
