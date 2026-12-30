package client

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
)

const presenceStreamURL = "https://gateway.facebook.com/ws/streamcontroller"

var presenceStreamParams = json.RawMessage(`{"x-dgw-app-XRSS-method":"PresenceUnifiedJSON","x-dgw-app-xrs-body":"true","x-dgw-app-XRS-Accept-Ack":"RSAck","x-dgw-app-XRSS-http_referer":"https://web.facebook.com/messages/t"}`)

func encodeXRSInit(body []byte) []byte {
	out := make([]byte, 0, len(body)+12)
	out = append(out, 0x2c, 0x18)
	out = binary.AppendUvarint(out, uint64(len(body)))
	out = append(out, body...)
	out = append(out, 0x00, 0x00)
	return out
}

func encodeXRSAmendment(seq uint64, body []byte) []byte {
	out := make([]byte, 0, len(body)+16)
	out = append(out, 0x3c, 0x16)
	out = binary.AppendUvarint(out, seq*2)
	out = append(out, 0x18)
	out = binary.AppendUvarint(out, uint64(len(body)))
	out = append(out, body...)
	out = append(out, 0x00, 0x00)
	return out
}

func newMutationID() string {
	return uuid.NewString()
}

type presenceStreamUpdate struct {
	UserID                string `json:"userId"`
	PresenceStatus        int64  `json:"presenceStatus"`
	LastActiveTimeSeconds int64  `json:"lastActiveTimeSeconds"`
}

type presenceStreamPayload struct {
	PublishType     int                    `json:"publishType"`
	PresenceUpdates []presenceStreamUpdate `json:"presenceUpdates"`
}

func (m *Manager) connectPresenceStream() {
	m.presenceMu.Lock()
	defer m.presenceMu.Unlock()

	m.mu.Lock()
	cli := m.cli
	userID := m.userID
	loggedIn := m.loggedIn
	if !loggedIn || cli == nil || userID <= 0 || m.presenceSock != nil {
		m.mu.Unlock()
		return
	}
	origin := cli.GetEndpoint("base_url")
	dialOpts := *cli.GetHTTP().GetWebsocketDialer()
	ctx, cancel := context.WithCancel(context.Background())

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
				Parameters: presenceStreamParams,
				LogName:    "presence",
				FrameHandler: func(fCtx context.Context, frame []byte) error {
					return m.handlePresenceStreamFrameForSock(fCtx, s, frame)
				},
			})
			if err != nil {
				return err
			}
			var prevLoopCancel context.CancelFunc
			var loopCtx context.Context
			m.mu.Lock()
			streamSet := (m.presenceSock == s)
			visible := m.presenceVisible
			if streamSet {
				prevLoopCancel = m.presenceLoopCancel
				var loopCancel context.CancelFunc
				loopCtx, loopCancel = context.WithCancel(ctx)
				m.presenceLoopCancel = loopCancel
				m.presenceStream = stream
				m.presenceSeq.Store(0)
			}
			m.mu.Unlock()
			if prevLoopCancel != nil {
				prevLoopCancel()
			}
			if !streamSet {
				return nil
			}
			initBody, _ := json.Marshal(map[string]any{
				"appFamily":   1,
				"pollingMode": 1,
				"appId":       defaultFBAppID,
				"presenceReportingRequest": map[string]any{
					"capabilities": "10",
					"mutationId":   newMutationID(),
					"availability": 2,
				},
				"publishEncoding": 2,
			})
			if err := stream.SendData(sCtx, encodeXRSInit(initBody)); err != nil {
				m.logger.Warn().Err(err).Msg("PresenceUnifiedJSON init send failed")
				return err
			}
			m.logger.Info().Bool("visible", visible).Msg("StreamController presence stream established")
			established.Store(true)
			go m.runPresenceContactsLoop(loopCtx, s, stream, visible)
			return nil
		},
		Origin:         origin,
		WSURL:          presenceStreamURL,
		DialOpts:       dialOpts,
		Log:            m.logger.With().Str("socket", "presence").Logger(),
		Facebook:       true,
		LoggingID:      false,
		AppStreamGroup: "group1",
		AppID:          defaultFBAppID,
		UserID:         strconv.FormatInt(userID, 10),
	})

	m.presenceCancel = cancel
	m.presenceSock = sock
	m.mu.Unlock()

	go m.runPresenceStreamLoop(ctx, sock, &established)
}

func (m *Manager) runPresenceStreamLoop(ctx context.Context, sock *dgw.Socket, established *atomic.Bool) {
	backoff := 2 * time.Second
	for {
		start := time.Now()
		err := sock.Connect(ctx)
		wasEstablished := established != nil && established.Swap(false)
		m.mu.Lock()
		if m.presenceSock == sock {
			m.presenceStream = nil
		}
		m.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		if wasEstablished && time.Since(start) > 30*time.Second {
			backoff = 2 * time.Second
		}
		m.logger.Warn().Err(err).Dur("reconnect_in", backoff).Msg("StreamController presence disconnected")
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff *= 2
		if backoff > 60*time.Second {
			backoff = 60 * time.Second
		}
	}
}

func (m *Manager) collectPresenceContacts() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	seen := make(map[int64]struct{}, 100)
	out := make([]string, 0, 100)
	add := func(id int64) {
		if id <= 0 || id == m.userID || len(out) >= 100 {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		out = append(out, strconv.FormatInt(id, 10))
	}
	for _, th := range m.threads {
		if th == nil {
			continue
		}
		if th.ThreadType == 0 || table.ThreadType(th.ThreadType).IsOneToOne() {
			add(th.ID)
			for _, pid := range m.threadParticipants[th.ID] {
				add(pid)
			}
		}
	}
	for fbID := range m.waThreadMap {
		add(fbID)
	}
	for _, th := range m.threads {
		if th == nil || th.ThreadType == 0 || table.ThreadType(th.ThreadType).IsOneToOne() || th.ThreadType == 6 || th.ThreadType == 17 {
			continue
		}
		for _, pid := range m.threadParticipants[th.ID] {
			add(pid)
		}
	}
	return out
}

func (m *Manager) sendPresenceAmendment(ctx context.Context, sock *dgw.Socket, stream *dgw.PersistentStream, body []byte, expectedVisibility ...bool) (uint64, bool, error) {
	m.presenceSendMu.Lock()
	defer m.presenceSendMu.Unlock()

	m.mu.RLock()
	active := stream
	if stream != nil {
		if m.presenceSock != sock || m.presenceStream != stream {
			m.mu.RUnlock()
			return 0, false, nil
		}
	} else {
		active = m.presenceStream
	}
	if len(expectedVisibility) > 0 && m.presenceVisible != expectedVisibility[0] {
		m.mu.RUnlock()
		return 0, true, nil // newer toggle superseded this amendment
	}
	m.mu.RUnlock()
	if active == nil {
		return 0, false, nil
	}
	seq := m.presenceSeq.Add(1) - 1
	sendCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	err := active.SendData(sendCtx, encodeXRSAmendment(seq, body))
	cancel()
	return seq, true, err
}

func (m *Manager) runPresenceContactsLoop(ctx context.Context, sock *dgw.Socket, stream *dgw.PersistentStream, visible bool) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(500 * time.Millisecond):
	}
	send := func() bool {
		ids := m.collectPresenceContacts()
		if len(ids) == 0 {
			m.mu.RLock()
			active := m.presenceSock == sock && m.presenceStream == stream
			m.mu.RUnlock()
			return active
		}
		body, err := json.Marshal(map[string]any{
			"payload": map[string]any{
				"additionalContacts": map[string]any{
					"additionalContacts": ids,
				},
			},
		})
		if err != nil {
			return true
		}
		seq, ok, err := m.sendPresenceAmendment(ctx, sock, stream, body)
		if !ok {
			return false
		}
		if err != nil {
			m.logger.Warn().Err(err).Int("contacts", len(ids)).Msg("PresenceUnifiedJSON additionalContacts failed")
		} else {
			m.logger.Info().Int("contacts", len(ids)).Uint64("seq", seq).Msg("PresenceUnifiedJSON additionalContacts sent")
		}
		return true
	}
	m.mu.RLock()
	visible = m.presenceVisible
	m.mu.RUnlock()
	avail := 2
	if visible {
		avail = 1
	}
	if body, err := json.Marshal(map[string]any{
		"payload": map[string]any{
			"presenceReportingAmendment": map[string]any{
				"reportingArguments": map[string]any{
					"availability": avail,
					"foregrounded": visible,
					"mutationId":   newMutationID(),
					"capabilities": "10",
				},
			},
		},
	}); err == nil {
		if _, ok, err := m.sendPresenceAmendment(ctx, sock, stream, body, visible); !ok {
			return
		} else if err != nil {
			m.logger.Warn().Err(err).Bool("visible", visible).Msg("PresenceUnifiedJSON reportingAmendment failed")
		}
	}
	if !send() {
		return
	}
	lastSent := time.Now()
	ticker := time.NewTicker(90 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Keep 90s cadence while UI is active; stretch to 15m overnight/background to save battery.
			if !m.isUIActive() && time.Since(lastSent) < 15*time.Minute {
				continue
			}
			if !send() {
				return
			}
			lastSent = time.Now()
		}
	}
}

func (m *Manager) sendPresenceReportingAmendment(ctx context.Context, visible bool) {
	avail := 2
	if visible {
		avail = 1
	}
	body, err := json.Marshal(map[string]any{
		"payload": map[string]any{
			"presenceReportingAmendment": map[string]any{
				"reportingArguments": map[string]any{
					"availability": avail,
					"foregrounded": visible,
					"mutationId":   newMutationID(),
					"capabilities": "10",
				},
			},
		},
	})
	if err != nil {
		return
	}
	if _, ok, err := m.sendPresenceAmendment(ctx, nil, nil, body, visible); ok && err != nil {
		m.logger.Warn().Err(err).Bool("visible", visible).Msg("PresenceUnifiedJSON reportingAmendment failed")
	}
}

func (m *Manager) handlePresenceStreamFrame(ctx context.Context, frame []byte) error {
	return m.handlePresenceStreamFrameForSock(ctx, nil, frame)
}

func (m *Manager) handlePresenceStreamFrameForSock(_ context.Context, sock *dgw.Socket, frame []byte) error {
	start := bytes.IndexByte(frame, '{')
	end := bytes.LastIndexByte(frame, '}')
	if start < 0 || end <= start {
		m.logger.Debug().Int("len", len(frame)).Str("hex", fmt.Sprintf("%x", frame[:min(len(frame), 32)])).Msg("PresenceUnifiedJSON non-JSON frame")
		return nil
	}
	var payload presenceStreamPayload
	if err := json.Unmarshal(frame[start:end+1], &payload); err != nil {
		m.logger.Warn().Err(err).Int("len", len(frame)).Msg("PresenceUnifiedJSON JSON parse error")
		return nil
	}
	if len(payload.PresenceUpdates) == 0 {
		m.logger.Debug().Int("len", len(frame)).Int("publish_type", payload.PublishType).Msg("PresenceUnifiedJSON empty updates")
		return nil
	}
	onlineCount := 0
	withLastActive := 0
	m.mu.Lock()
	if sock != nil && (!m.loggedIn || m.presenceSock != sock) {
		m.mu.Unlock()
		return nil
	}
	for _, u := range payload.PresenceUpdates {
		uid, err := strconv.ParseInt(u.UserID, 10, 64)
		if err != nil || uid <= 0 {
			continue
		}
		online := u.PresenceStatus == 2
		lastMs := u.LastActiveTimeSeconds * 1000
		if online {
			onlineCount++
		}
		if lastMs > 0 {
			withLastActive++
		}
		m.applyContactPresenceLocked(uid, online, lastMs, true)
	}
	m.mu.Unlock()
	m.logger.Info().
		Int("publish_type", payload.PublishType).
		Int("total", len(payload.PresenceUpdates)).
		Int("online", onlineCount).
		Int("with_last_active", withLastActive).
		Msg("StreamController presence batch")
	return nil
}
