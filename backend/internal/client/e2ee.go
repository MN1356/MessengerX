package client

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-meta/pkg/messagix"
	"go.mau.fi/mautrix-meta/pkg/messagix/methods"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/whatsmeow"
	armadillo "go.mau.fi/whatsmeow/proto"
	"go.mau.fi/whatsmeow/proto/waArmadilloApplication"
	"go.mau.fi/whatsmeow/proto/waArmadilloXMA"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waConsumerApplication"
	"go.mau.fi/whatsmeow/proto/waMediaTransport"
	"go.mau.fi/whatsmeow/proto/waMsgApplication"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
)

func isRetryableE2EESendErr(parentCtx context.Context, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, whatsmeow.ErrMessageTimedOut) ||
		errors.Is(err, whatsmeow.ErrNotConnected) ||
		errors.Is(err, whatsmeow.ErrIQTimedOut) {
		return true
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "timed out waiting for message send response") ||
		strings.Contains(msg, "websocket not connected") ||
		strings.Contains(msg, "not connected") ||
		strings.Contains(msg, "use of closed network connection") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "eof") {
		return true
	}
	if errors.Is(err, context.DeadlineExceeded) && (parentCtx == nil || parentCtx.Err() == nil) {
		return true
	}
	return false
}

func (m *Manager) waitForE2EE(ctx context.Context, gen uint64, timeout time.Duration) (*whatsmeow.Client, error) {
	deadline := time.After(timeout)
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()

	triggeredConnect := false
	for {
		m.mu.RLock()
		if m.sessionGen != gen || !m.loggedIn {
			m.mu.RUnlock()
			return nil, ErrNotLoggedIn
		}
		e2ee := m.e2eeCli
		ready := m.e2eeConnected
		status := m.e2eeStatus
		loggedIn := m.loggedIn
		cli := m.cli
		m.mu.RUnlock()

		if e2ee != nil && ready && e2ee.IsConnected() {
			return e2ee, nil
		}
		if loggedIn && cli != nil && !triggeredConnect {
			if e2ee == nil {
				triggeredConnect = true
				go m.connectE2EE()
			} else if !e2ee.IsConnected() &&
				status != "connecting" &&
				status != "reconnecting" &&
				status != "registering" &&
				status != "re-registering" {
				triggeredConnect = true
				go m.reconnectE2EEForSession(gen)
			}
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline:
			return nil, fmt.Errorf("%w: E2EE connection not ready", ErrNotConnected)
		case <-ticker.C:
		}
	}
}

func (m *Manager) sendFBMessageWithRetry(
	ctx context.Context,
	chatJID waTypes.JID,
	waMsg armadillo.RealMessageApplicationSub,
	appMeta *waMsgApplication.MessageApplication_Metadata,
	extra whatsmeow.SendRequestExtra,
) (whatsmeow.SendResponse, error) {
	m.mu.RLock()
	gen := m.sessionGen
	m.mu.RUnlock()
	return m.sendFBMessageForSession(ctx, gen, chatJID, waMsg, appMeta, extra)
}

func (m *Manager) sendFBMessageForSession(
	ctx context.Context,
	gen uint64,
	chatJID waTypes.JID,
	waMsg armadillo.RealMessageApplicationSub,
	appMeta *waMsgApplication.MessageApplication_Metadata,
	extra whatsmeow.SendRequestExtra,
) (whatsmeow.SendResponse, error) {
	e2ee, err := m.waitForE2EE(ctx, gen, 8*time.Second)
	if err != nil {
		return whatsmeow.SendResponse{}, err
	}
	attemptCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	resp, sendErr := e2ee.SendFBMessage(attemptCtx, chatJID, waMsg, appMeta, extra)
	cancel()
	if sendErr == nil || !isRetryableE2EESendErr(ctx, sendErr) {
		return resp, sendErr
	}

	m.logger.Warn().
		Err(sendErr).
		Stringer("chat_jid", chatJID).
		Str("msg_id", extra.ID).
		Msg("E2EE send timed out or disconnected, reconnecting and retrying once")
	m.reconnectE2EEForSession(gen)

	e2ee2, waitErr := m.waitForE2EE(ctx, gen, 12*time.Second)
	if waitErr != nil {
		return whatsmeow.SendResponse{}, sendErr
	}
	retryCtx, cancel2 := context.WithTimeout(ctx, 12*time.Second)
	defer cancel2()
	return e2ee2.SendFBMessage(retryCtx, chatJID, waMsg, appMeta, extra)
}

// Messenger Armadillo stanza IDs reserve bits 17..21 for the sender platform;
// Web E2EE devices must leave them zero or Messenger Android can fail with
// "Waiting for this message" while iOS/Web still decrypt normally.
const webStanzaIDPlatformBits int64 = 0x1f << 17

func makeWAMessageID(otid int64) string {
	return strconv.FormatInt(otid&^webStanzaIDPlatformBits, 10)
}

func newWAMessageID() string {
	return makeWAMessageID(methods.GenerateEpochID())
}

func (m *Manager) sendE2EE(
	ctx context.Context,
	th *Thread,
	userID int64,
	userName string,
	text string,
	replyToID string,
	replySenderID int64,
	replySender string,
	replyText string,
) (*Message, error) {
	server := waTypes.MessengerServer
	if th.ThreadType == int64(table.ENCRYPTED_OVER_WA_GROUP) {
		server = waTypes.GroupServer
	}
	chatJID := waTypes.JID{
		User:   strconv.FormatInt(th.ID, 10),
		Server: server,
	}
	msgID := newWAMessageID()
	waMsg := &waConsumerApplication.ConsumerApplication{
		Payload: &waConsumerApplication.ConsumerApplication_Payload{
			Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
				Content: &waConsumerApplication.ConsumerApplication_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content_MessageText{
						MessageText: &waCommon.MessageText{
							Text: proto.String(text),
						},
					},
				},
			},
		},
	}
	appMeta := &waMsgApplication.MessageApplication_Metadata{}
	if replyToID != "" {
		qm := &waMsgApplication.MessageApplication_Metadata_QuotedMessage{
			StanzaID:  proto.String(replyToID),
			RemoteJID: proto.String(chatJID.String()),
		}
		if replySenderID > 0 {
			pcp := waTypes.JID{
				User:   strconv.FormatInt(replySenderID, 10),
				Server: waTypes.MessengerServer,
			}
			qm.Participant = proto.String(pcp.String())
		}
		appMeta.QuotedMessage = qm
	}
	m.logger.Info().Stringer("chat_jid", chatJID).Int64("thread_type", th.ThreadType).Msg("Sending E2EE message")
	resp, err := m.sendFBMessageWithRetry(ctx, chatJID, waMsg, appMeta, whatsmeow.SendRequestExtra{
		ID: msgID,
	})
	if err != nil {
		m.logger.Err(err).Stringer("chat_jid", chatJID).Msg("SendFBMessage failed")
		return nil, fmt.Errorf("send E2EE message (%s): %w", chatJID.String(), err)
	}
	ts := resp.Timestamp.UnixMilli()
	if ts <= 0 {
		ts = time.Now().UnixMilli()
	}
	msg := &Message{
		ID:            msgID,
		ThreadID:      th.ID,
		SenderID:      userID,
		SenderName:    userName,
		Text:          text,
		ReplyToID:     replyToID,
		ReplyToSender: replySender,
		ReplyToText:   replyText,
		TimestampMs:   ts,
		IsSelf:        true,
	}
	m.mu.Lock()
	m.upsertMessageLocked(msg, false)
	m.mu.Unlock()
	m.schedulePersistCacheSnapshot()

	out := *msg
	return &out, nil
}

func (m *Manager) setE2EEState(connected bool, status string) {
	m.mu.Lock()
	m.e2eeConnected = connected
	m.e2eeStatus = status
	m.mu.Unlock()
	m.publishStatusLockedOut()
}

func (m *Manager) setE2EEStateForSession(gen uint64, connected bool, status string) {
	m.mu.Lock()
	if m.sessionGen != gen || !m.loggedIn {
		m.mu.Unlock()
		return
	}
	m.e2eeConnected = connected
	m.e2eeStatus = status
	m.mu.Unlock()
	m.publishStatusLockedOut()
}

// ReconnectE2EE disconnects any existing E2EE client and restarts E2EE registration/connection.
func (m *Manager) ReconnectE2EE() {
	m.mu.RLock()
	gen := m.sessionGen
	m.mu.RUnlock()
	m.reconnectE2EEForSession(gen)
}

func (m *Manager) reconnectE2EEForSession(gen uint64) {
	m.mu.Lock()
	if m.sessionGen != gen || !m.loggedIn {
		m.mu.Unlock()
		return
	}
	e2ee := m.e2eeCli
	m.e2eeCli = nil
	m.e2eeConnected = false
	m.e2eeStatus = "reconnecting"
	m.waMediaMu.Lock()
	m.waMediaGen++
	m.waMediaQueues = make(map[int64][]*events.FBMessage)
	m.waJournalPaths = nil
	m.waJournalQueued = nil
	m.waMediaMu.Unlock()
	m.mu.Unlock()
	if e2ee != nil {
		e2ee.Disconnect()
	}
	m.publishStatusLockedOut()
	go m.connectE2EE()
}

func (m *Manager) connectE2EE() {
	m.e2eeMu.Lock()
	defer m.e2eeMu.Unlock()

	m.mu.RLock()
	gen := m.sessionGen
	cli := m.cli
	userID := m.userID
	existing := m.e2eeCli
	loggedIn := m.loggedIn
	baseCtx := m.connCtx
	m.mu.RUnlock()

	if !loggedIn || cli == nil || existing != nil || userID == 0 {
		return
	}
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	ctx := context.Background()
	waLogger := waLog.Zerolog(m.logger.With().Str("component", "whatsmeow").Logger())
	dev, isNew, err := m.waStore.LoadOrCreateDevice(waLogger)
	if err != nil {
		m.logger.Err(err).Msg("Failed to load or create E2EE device")
		m.setE2EEStateForSession(gen, false, "error: store: "+err.Error())
		return
	}
	if dev.FacebookUUID == uuid.Nil {
		dev.FacebookUUID = uuid.New()
	}
	cli.SetDevice(dev)

	if isNew || dev.ID == nil || dev.ID.IsEmpty() {
		m.logger.Info().Msg("Registering new E2EE device")
		m.setE2EEStateForSession(gen, false, "registering")
		regCtx, cancel := context.WithTimeout(baseCtx, 20*time.Second)
		err = cli.RegisterE2EE(regCtx, userID)
		cancel()
		if err != nil {
			m.logger.Err(err).Msg("Failed to register E2EE device")
			m.setE2EEStateForSession(gen, false, "error: register: "+err.Error())
			return
		}
		m.mu.RLock()
		stillCurrent := m.sessionGen == gen && m.cli == cli && m.loggedIn
		m.mu.RUnlock()
		if !stillCurrent {
			return
		}
		if err = dev.Save(ctx); err != nil {
			m.logger.Err(err).Msg("Failed to save E2EE device")
			m.setE2EEStateForSession(gen, false, "error: save device: "+err.Error())
			return
		}
	}

	cli.E2EELogger = newWACallProbeLogger(m.logger)
	e2eeCli, err := cli.PrepareE2EEClient()
	if err != nil {
		m.logger.Err(err).Msg("Failed to prepare E2EE client")
		m.setE2EEStateForSession(gen, false, "error: prepare: "+err.Error())
		return
	}
	e2eeCli.SetMediaHTTPClient(progressHTTPClient())
	e2eeCli.UseRetryMessageStore = true
	e2eeCli.SynchronousAck = true
	e2eeCli.EnableDecryptedEventBuffer = true
	e2eeCli.AddEventHandlerWithSuccessStatus(func(raw any) bool {
		if evt, ok := raw.(*events.FBMessage); ok {
			return m.acceptWAJournal(evt, e2eeCli)
		}
		m.mu.RLock()
		current := m.e2eeCli == e2eeCli && m.loggedIn
		m.mu.RUnlock()
		if !current {
			return false
		}
		if _, ok := raw.(*events.Connected); ok {
			m.replayWAJournal(e2eeCli)
		}
		m.handleWAEvent(raw)
		return true
	})

	m.mu.Lock()
	if m.sessionGen != gen || m.cli != cli || !m.loggedIn {
		m.mu.Unlock()
		return
	}
	m.e2eeCli = e2eeCli
	m.e2eeStatus = "connecting"
	m.mu.Unlock()
	m.publishStatusLockedOut()

	if err = e2eeCli.Connect(); err != nil {
		m.logger.Err(err).Msg("Failed to connect E2EE socket")
		m.mu.Lock()
		if m.e2eeCli == e2eeCli && m.sessionGen == gen {
			m.e2eeCli = nil
		}
		m.mu.Unlock()
		m.setE2EEStateForSession(gen, false, "error: connect: "+err.Error())
	}
}

var presenceSubscribeDelay = 250 * time.Millisecond

func (m *Manager) handleWAEvent(rawEvt any) {
	if SyncTraceEnabled() {
		ev := m.logger.Info().Type("event", rawEvt)
		if p, ok := rawEvt.(*events.OfflineSyncPreview); ok {
			ev.Int("total", p.Total).Int("messages", p.Messages).Int("receipts", p.Receipts).Int("notifications", p.Notifications)
		}
		ev.Msg("[SYNC_TRACE] WA dispatch")
	}
	switch evt := rawEvt.(type) {
	case *events.Connected:
		m.mu.Lock()
		m.e2eeConnected = true
		m.e2eeStatus = "connected"
		m.e2eeResetTried = false
		m.presenceSubscribed = make(map[int64]bool)
		e2ee := m.e2eeCli
		visible := m.presenceVisible
		m.mu.Unlock()
		m.logger.Info().Bool("visible", visible).Msg("E2EE socket connected, syncing presence")
		if e2ee != nil {
			go func(vis bool) {
				m.presenceReportMu.Lock()
				defer m.presenceReportMu.Unlock()
				m.mu.RLock()
				if m.e2eeCli != e2ee || !m.loggedIn {
					m.mu.RUnlock()
					return
				}
				vis = m.presenceVisible
				m.mu.RUnlock()
				pres := waTypes.PresenceAvailable
				if !vis {
					pres = waTypes.PresenceUnavailable
				}
				if err := e2ee.SendPresence(context.Background(), pres); err != nil {
					m.logger.Warn().Err(err).Msg("Failed to send E2EE presence")
				}
			}(visible)
		}
		m.publishStatusLockedOut()
	case *events.OfflineSyncCompleted:
		m.logger.Info().Int("count", evt.Count).Msg("E2EE offline sync completed")
	case *events.UndecryptableMessage:
		m.logger.Warn().
			Stringer("chat", evt.Info.Chat).
			Stringer("sender", evt.Info.Sender).
			Str("id", evt.Info.ID).
			Bool("unavailable", evt.IsUnavailable).
			Str("unavailable_type", string(evt.UnavailableType)).
			Msg("E2EE undecryptable message")
		m.handleUndecryptableWAMessage(evt)
	case *events.Disconnected:
		m.logger.Warn().Msg("E2EE socket disconnected")
		m.setE2EEState(false, "disconnected")
	case *events.CATRefreshError:
		errText := "CAT refresh failed"
		if evt.Error != nil {
			errText = evt.Error.Error()
		}
		m.logger.Warn().Str("err", errText).Msg("E2EE CATRefreshError")
		m.setE2EEState(false, "error: CAT: "+errText)
	case *events.LoggedOut:
		desc := evt.PermanentDisconnectDescription()
		m.logger.Warn().Str("reason", desc).Msg("E2EE LoggedOut")
		m.setE2EEState(false, "error: logged out: "+desc)
	case *events.ConnectFailure:
		desc := evt.PermanentDisconnectDescription()
		m.mu.Lock()
		m.e2eeConnected = false
		m.e2eeStatus = "error: E2EE session expired — reconnect in Settings (" + desc + ")"
		m.mu.Unlock()
		m.logger.Warn().Str("reason", desc).Msg("E2EE ConnectFailure (auto re-registration disabled)")
		m.publishStatusLockedOut()
	case *events.FBMessage:
		m.logger.Info().
			Stringer("chat", evt.Info.Chat).
			Stringer("sender", evt.Info.Sender).
			Str("id", evt.Info.ID).
			Type("msg_type", evt.Message).
			Msg("E2EE FBMessage received")
		if m.waMediaSem != nil && m.enqueueWAEvent(evt, waEventMayDownloadMedia(evt)) {
			// queued in per-thread FIFO order behind any in-flight media
		} else {
			m.ingestWAMessage(evt)
		}
	default:
		if callEvt, ok := rawEvt.(*events.FBCallEvent); ok {
			m.logWACallEvent(rawEvt)
			m.ingestWACallEvent(callEvt)
			if strings.EqualFold(strings.TrimSpace(callEvt.EventType), "started") &&
				strings.Contains(strings.ToLower(callEvt.CallType), "video") &&
				callEvt.ServerInfoData != "" {
				var upgradedConf string
				m.mu.Lock()
				if m.activeCall != nil && m.activeCall.info.ServerInfoData == callEvt.ServerInfoData && m.activeCall.info.CallType != "video" {
					m.activeCall.info.CallType = "video"
					upgradedConf = m.activeCall.info.ConferenceName
					updatedEvt := m.activeCall.info
					m.pushEventLocked(Event{
						Type: "call",
						Call: &updatedEvt,
					})
				}
				m.mu.Unlock()
				if upgradedConf != "" {
					m.logger.Info().
						Str("conference", upgradedConf).
						Str("server_info_data", callEvt.ServerInfoData).
						Msg("Upgraded active call to video from FBCallEvent")
				}
			}
			evType := strings.ToLower(strings.TrimSpace(callEvt.EventType))
			if (evType == "ended" || evType == "missed" || evType == "rejected") && callEvt.ServerInfoData != "" {
				var drop *activeCallState
				m.mu.RLock()
				if m.activeCall != nil && m.activeCall.info.ServerInfoData == callEvt.ServerInfoData {
					drop = m.activeCall
				}
				m.mu.RUnlock()
				if drop != nil {
					m.endActiveCall(drop, "remote_"+evType, false)
				}
			}
			return
		}
		if m.logWACallEvent(rawEvt) {
			return
		}
		switch evt := rawEvt.(type) {
		case *events.ChatPresence:
			tid, _ := strconv.ParseInt(evt.Chat.User, 10, 64)
			sid, _ := strconv.ParseInt(evt.Sender.User, 10, 64)
			if tid > 0 {
				m.mu.Lock()
				if sid != m.userID {
					m.pushEventLocked(Event{
						Type:     "typing",
						ThreadID: tid,
						Typing: &TypingEvent{
							ThreadID:   tid,
							SenderID:   sid,
							SenderName: m.contacts[sid],
							IsTyping:   evt.State == waTypes.ChatPresenceComposing,
						},
					})
				}
				m.mu.Unlock()
			}
		case *events.Presence:
			cid, _ := strconv.ParseInt(evt.From.User, 10, 64)
			if cid > 0 {
				var lastMs int64
				if !evt.LastSeen.IsZero() {
					lastMs = evt.LastSeen.UnixMilli()
				}
				m.logger.Info().Int64("contact_id", cid).Bool("online", !evt.Unavailable).Int64("last_ms", lastMs).Msg("E2EE presence update")
				m.mu.Lock()
				m.applyContactPresenceLocked(cid, !evt.Unavailable, lastMs, true)
				m.mu.Unlock()
			}
		case *events.Receipt:
			tid, _ := strconv.ParseInt(evt.Chat.User, 10, 64)
			if tid > 0 && !evt.IsFromMe {
				tsMs := evt.Timestamp.UnixMilli()
				if tsMs <= 0 {
					tsMs = time.Now().UnixMilli()
				}
				m.mu.Lock()
				key := m.mapThreadKeyLocked(tid)
				if th, ok := m.threads[key]; ok && th != nil {
					changed := false
					switch evt.Type {
					case waTypes.ReceiptTypeRead, waTypes.ReceiptTypePlayed:
						if tsMs > th.ReadWatermarkMs {
							th.ReadWatermarkMs = tsMs
							changed = true
						}
						if tsMs > th.DeliveredWatermarkMs {
							th.DeliveredWatermarkMs = tsMs
						}
						senderID, _ := strconv.ParseInt(evt.Sender.User, 10, 64)
						if senderID > 0 {
							if m.threadReadMs[key] == nil {
								m.threadReadMs[key] = make(map[int64]int64)
							}
							if tsMs > m.threadReadMs[key][senderID] {
								m.threadReadMs[key][senderID] = tsMs
							}
						}
					case waTypes.ReceiptTypeDelivered:
						if tsMs > th.DeliveredWatermarkMs {
							th.DeliveredWatermarkMs = tsMs
							changed = true
						}
					}
					if changed {
						cp := *th
						m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
					}
				}
				m.mu.Unlock()
			}
		case *events.KeepAliveTimeout:
			m.logger.Warn().Int("error_count", evt.ErrorCount).Time("last_success", evt.LastSuccess).Msg("E2EE keepalive timeout")
			stalled := evt.ErrorCount >= 2 || (evt.ErrorCount >= 1 && !evt.LastSuccess.IsZero() && time.Since(evt.LastSuccess) >= 45*time.Second)
			if stalled {
				m.logger.Warn().Int("error_count", evt.ErrorCount).Msg("E2EE keepalive stalled, forcing reconnect")
				go m.ReconnectE2EE()
			}
		case *events.KeepAliveRestored:
			m.logger.Info().Msg("E2EE keepalive restored")
		case *events.Message, *events.HistorySync, *events.OfflineSyncPreview:
			m.logger.Info().Type("event_type", rawEvt).Msg("[MSG_TRACE] E2EE unhandled event")
		default:
			m.logger.Info().Type("event_type", rawEvt).Msg("WA call probe: unhandled E2EE event")
		}
	}
}

type waExtractedContent struct {
	text        string
	kind        string
	callType    string
	callMissed  bool
	fileName        string
	fileSize        int64
	fileMime        string
	filePath        string
	audioDurationMs int64
	imagePath       string
	linkURL     string
	linkTitle       string
	linkDesc        string
	linkImgPath     string
	replyToID       string
	replyToSenderID int64
}

func (w waExtractedContent) isEmpty() bool {
	return w.text == "" &&
		w.kind == "" &&
		w.filePath == "" &&
		w.fileName == "" &&
		w.imagePath == "" &&
		w.linkURL == "" &&
		w.linkTitle == ""
}

func (m *Manager) ingestWACallEvent(evt *events.FBCallEvent) {
	if evt == nil {
		return
	}
	evType := strings.ToLower(strings.TrimSpace(evt.EventType))
	isMissed := strings.Contains(evType, "miss") ||
		strings.Contains(evType, "cancel") ||
		strings.Contains(evType, "declin") ||
		strings.Contains(evType, "reject")
	isEnded := isMissed ||
		strings.Contains(evType, "end") ||
		strings.Contains(evType, "terminat") ||
		evt.Duration > 0
	if !isEnded {
		return
	}
	durMs := int64(0)
	if !isMissed && evt.Duration > 0 {
		durMs = evt.Duration.Milliseconds()
	}

	threadID, err := strconv.ParseInt(evt.Chat.User, 10, 64)
	if err != nil || threadID <= 0 {
		return
	}
	senderID, _ := strconv.ParseInt(evt.Actor.User, 10, 64)
	if senderID == 0 {
		senderID, _ = strconv.ParseInt(evt.From.User, 10, 64)
	}
	ts := evt.Timestamp.UnixMilli()
	if ts <= 0 {
		ts = time.Now().UnixMilli()
	}
	msgID := ""
	if evt.ParentID != "" {
		msgID = "call-" + evt.ParentID
	} else if evt.ID != "" {
		msgID = "call-" + evt.ID
	} else {
		msgID = fmt.Sprintf("call-%d-%d", threadID, ts)
	}

	isVideo := strings.Contains(strings.ToLower(evt.CallType), "video")
	callType := "audio"
	if isVideo {
		callType = "video"
	}
	summary := formatCallSummary(isVideo, isMissed, false, durMs)
	tt := table.ENCRYPTED_OVER_WA_ONE_TO_ONE
	if evt.Chat.Server == waTypes.GroupServer {
		tt = table.ENCRYPTED_OVER_WA_GROUP
	}

	m.mu.Lock()
	isSelf := senderID != 0 && senderID == m.userID
	senderName := m.resolveSenderNameLocked(senderID, isSelf, "")
	m.upsertThreadLocked(threadID, "", summary, ts, 0, false, tt, m.contactAvatars[threadID], false)
	callMsg := &Message{
		ID:          msgID,
		ThreadID:    threadID,
		SenderID:    senderID,
		SenderName:  senderName,
		Text:        summary,
		Kind:        "call",
		CallType:    callType,
		CallMissed:  isMissed,
		TimestampMs: ts,
		IsSelf:      isSelf,
	}
	m.upsertMessageLocked(callMsg, true)
	if callMsg.Text != summary {
		m.refreshThreadSnippetFromMsgLocked(callMsg, true)
	}
	m.mu.Unlock()
	m.schedulePersistCacheSnapshot()
}

func (m *Manager) handleUndecryptableWAMessage(evt *events.UndecryptableMessage) {
	if evt == nil || evt.Info.ID == "" {
		return
	}
	rawThreadID, err := strconv.ParseInt(evt.Info.Chat.User, 10, 64)
	if err != nil || rawThreadID <= 0 {
		m.logger.Warn().Stringer("chat", evt.Info.Chat).Str("msg_id", evt.Info.ID).Msg("[MSG_TRACE] E2EE undecryptable skipped: invalid chat")
		return
	}
	senderID, _ := strconv.ParseInt(evt.Info.Sender.User, 10, 64)
	ts := evt.Info.Timestamp.UnixMilli()
	if ts <= 0 {
		ts = time.Now().UnixMilli()
	}
	tt := table.ENCRYPTED_OVER_WA_ONE_TO_ONE
	if evt.Info.Chat.Server == waTypes.GroupServer {
		tt = table.ENCRYPTED_OVER_WA_GROUP
	}
	const placeholderText = "[Message could not be decrypted]"

	m.mu.Lock()
	threadID := m.mapThreadKeyLocked(rawThreadID)
	inserted := false
	shouldRecover := false
	if _, exists := m.msgSeen[threadID][evt.Info.ID]; !exists {
		isSelf := evt.Info.IsFromMe || (senderID != 0 && senderID == m.userID)
		notify := !isSelf && ts > 0 && time.Now().UnixMilli()-ts <= (10*time.Minute).Milliseconds()
		if th := m.threads[threadID]; th != nil && !isSelf {
			notify = notify && !messageReadByWatermark(ts, th.SelfReadWatermarkMs, true) && ts > th.EvictedMessageThroughMs
		}
		var nextUnread int64
		hasUnread := false
		if notify {
			nextUnread = 1
			if th := m.threads[threadID]; th != nil && th.UnreadCount > 0 {
				nextUnread = th.UnreadCount + 1
			}
			hasUnread = true
		}
		msg := &Message{
			ID:          evt.Info.ID,
			ThreadID:    threadID,
			SenderID:    senderID,
			SenderName:  m.resolveSenderNameLocked(senderID, isSelf, evt.Info.PushName),
			Text:        placeholderText,
			TimestampMs: ts,
			IsSelf:      isSelf,
		}
		m.upsertThreadLocked(threadID, "", placeholderText, ts, nextUnread, hasUnread, tt, m.contactAvatars[threadID], false)
		m.upsertMessageLocked(msg, true, notify)
		inserted = true
	}
	if m.historyDevice != nil && m.historyDevice.ID != "" {
		if m.e2eeRecoveryPending == nil {
			m.e2eeRecoveryPending = make(map[int64]bool)
		}
		if !m.e2eeRecoveryPending[threadID] {
			m.e2eeRecoveryPending[threadID] = true
			shouldRecover = true
		}
	}
	hasHistoryDev := (m.historyDevice != nil && m.historyDevice.ID != "")
	gen := m.sessionGen
	m.mu.Unlock()
	m.logger.Info().
		Int64("raw_tid", rawThreadID).
		Int64("tid", threadID).
		Str("msg_id", evt.Info.ID).
		Bool("inserted", inserted).
		Bool("should_recover", shouldRecover).
		Bool("has_history_dev", hasHistoryDev).
		Msg("[MSG_TRACE] E2EE undecryptable handled")

	if inserted {
		m.schedulePersistCacheSnapshot()
	}
	if shouldRecover {
		time.AfterFunc(4*time.Second, func() {
			m.mu.Lock()
			if m.sessionGen != gen || !m.loggedIn {
				m.mu.Unlock()
				return
			}
			delete(m.e2eeRecoveryPending, threadID)
			m.mu.Unlock()
			m.refreshEncryptedLatest(threadID)
		})
	}
}

func (m *Manager) enqueueWAMediaMessage(evt *events.FBMessage) {
	m.enqueueWAEvent(evt, true)
}

func (m *Manager) enqueueWAEvent(evt *events.FBMessage, forceQueue bool) bool {
	if evt == nil {
		return false
	}
	tid, _ := strconv.ParseInt(evt.Info.Chat.User, 10, 64)
	m.waMediaMu.Lock()
	if m.waMediaQueues == nil {
		m.waMediaQueues = make(map[int64][]*events.FBMessage)
	}
	qLen := len(m.waMediaQueues[tid])
	if !forceQueue && qLen == 0 {
		m.waMediaMu.Unlock()
		return false
	}
	wasEmpty := qLen == 0
	m.waMediaQueues[tid] = append(m.waMediaQueues[tid], evt)
	gen := m.waMediaGen
	m.waMediaMu.Unlock()
	if wasEmpty {
		go m.drainWAMediaQueue(tid, gen)
	}
	return true
}

func (m *Manager) drainWAMediaQueue(tid int64, gen uint64) {
	for {
		m.waMediaMu.Lock()
		if m.waMediaGen != gen {
			m.waMediaMu.Unlock()
			return
		}
		q := m.waMediaQueues[tid]
		if len(q) == 0 {
			delete(m.waMediaQueues, tid)
			m.waMediaMu.Unlock()
			return
		}
		evt := q[0]
		path := m.waJournalPaths[evt]
		m.waMediaMu.Unlock()

		m.waMediaSem <- struct{}{}
		m.mu.RLock()
		m.waMediaMu.Lock()
		current := m.waMediaGen == gen && m.loggedIn
		session, uid, e2ee, cli := m.sessionGen, m.userID, m.e2eeCli, m.cli
		m.waMediaMu.Unlock()
		m.mu.RUnlock()
		if !current {
			<-m.waMediaSem
			return
		}
		var started time.Time
		if SyncTraceEnabled() {
			started = time.Now()
			m.logger.Info().Str("ref", syncRef(evt.Info.ID)).Uint64("session", session).Bool("journal", path != "").Msg("[SYNC_TRACE] WA processing")
		}
		decoded := evt
		if path != "" {
			raw, err := os.ReadFile(path)
			if err == nil {
				decoded, err = decodeWAJournal(raw)
			}
			if err != nil {
				m.logger.Warn().Msg("Pending E2EE record could not be decoded; retaining on disk")
				decoded = nil
			}
		}
		processed := decoded != nil && (path == "" || e2ee != nil || cli == nil) && m.ingestWAMessageForSession(decoded, session, uid, e2ee)
		if SyncTraceEnabled() {
			m.logger.Info().Str("ref", syncRef(evt.Info.ID)).Bool("decoded", decoded != nil).Bool("processed", processed).
				Int64("elapsed_ms", time.Since(started).Milliseconds()).Msg("[SYNC_TRACE] WA processing end")
		}
		if processed && path != "" {
			flush := false
			m.mu.Lock()
			if m.sessionGen == session && m.userID == uid && m.loggedIn {
				if m.waJournalDone == nil {
					m.waJournalDone = make(map[string]struct{})
				}
				m.waJournalDone[path] = struct{}{}
				flush = len(m.waJournalDone)%32 == 0
			}
			m.mu.Unlock()
			m.schedulePersistCacheSnapshot()
			if flush {
				go m.persistCacheSnapshot()
			}
		}
		<-m.waMediaSem

		m.waMediaMu.Lock()
		if m.waMediaGen != gen {
			m.waMediaMu.Unlock()
			return
		}
		delete(m.waJournalPaths, evt)
		if path != "" {
			delete(m.waJournalQueued, path)
		}
		q = m.waMediaQueues[tid]
		if len(q) <= 1 {
			delete(m.waMediaQueues, tid)
			m.waMediaMu.Unlock()
			if path != "" && decoded != nil && !processed {
				m.retryWAJournalAfterReconnect(session, uid, e2ee)
			}
			return
		}
		q[0] = nil
		m.waMediaQueues[tid] = q[1:]
		m.waMediaMu.Unlock()
		if path != "" && decoded != nil && !processed {
			m.retryWAJournalAfterReconnect(session, uid, e2ee)
		}
	}
}

func waEventMayDownloadMedia(evt *events.FBMessage) bool {
	if evt == nil {
		return false
	}
	ca, ok := evt.Message.(*waConsumerApplication.ConsumerApplication)
	if !ok {
		return true
	}
	payload := ca.GetPayload()
	if payload == nil {
		return false
	}
	if appData := payload.GetApplicationData(); appData != nil && appData.GetRevoke() != nil {
		return false
	}
	content := payload.GetContent()
	if content == nil {
		return false
	}
	switch content.GetContent().(type) {
	case *waConsumerApplication.ConsumerApplication_Content_MessageText,
		*waConsumerApplication.ConsumerApplication_Content_StatusTextMessage,
		*waConsumerApplication.ConsumerApplication_Content_ReactionMessage,
		*waConsumerApplication.ConsumerApplication_Content_EditMessage:
		return false
	default:
		return true
	}
}

func (m *Manager) ingestWAMessage(evt *events.FBMessage) {
	m.mu.RLock()
	gen, uid, e2ee := m.sessionGen, m.userID, m.e2eeCli
	m.mu.RUnlock()
	m.ingestWAMessageForSession(evt, gen, uid, e2ee)
}

func (m *Manager) ingestWAMessageForSession(evt *events.FBMessage, gen uint64, expectedUID int64, e2ee *whatsmeow.Client) bool {
	valid := func() bool { return m.sessionGen == gen && m.userID == expectedUID && m.e2eeCli == e2ee && m.loggedIn }
	if evt == nil {
		return false
	}
	rawThreadID, err := strconv.ParseInt(evt.Info.Chat.User, 10, 64)
	if err != nil || rawThreadID <= 0 {
		m.logger.Warn().Stringer("chat", evt.Info.Chat).Str("msg_id", evt.Info.ID).Msg("[MSG_TRACE] E2EE skipped: invalid chat")
		return true
	}
	m.mu.RLock()
	if !valid() {
		m.mu.RUnlock()
		return false
	}
	threadID := m.mapThreadKeyLocked(rawThreadID)
	m.mu.RUnlock()
	senderID, _ := strconv.ParseInt(evt.Info.Sender.User, 10, 64)

	if ca, ok := evt.Message.(*waConsumerApplication.ConsumerApplication); ok {
		if appData := ca.GetPayload().GetApplicationData(); appData != nil && appData.GetRevoke() != nil {
			targetID := appData.GetRevoke().GetKey().GetID()
			if targetID != "" {
				m.mu.Lock()
				if !valid() {
					m.mu.Unlock()
					return false
				}
				changed := m.markMessageUnsentLocked(threadID, targetID, true)
				m.mu.Unlock()
				if changed {
					m.schedulePersistCacheSnapshot()
				}
			}
			return true
		}
		if content := ca.GetPayload().GetContent(); content != nil {
			if reaction := content.GetReactionMessage(); reaction != nil {
				targetID := reaction.GetKey().GetID()
				if targetID != "" {
					actor := evt.Info.Sender.User
					if actor == "" && senderID != 0 {
						actor = strconv.FormatInt(senderID, 10)
					}
					m.mu.Lock()
					if !valid() {
						m.mu.Unlock()
						return false
					}
					changed := m.applyReactionLocked(threadID, targetID, actor, reaction.GetText(), true)
					m.mu.Unlock()
					if changed {
						m.schedulePersistCacheSnapshot()
					}
				}
				return true
			}
			if edit := content.GetEditMessage(); edit != nil {
				targetID := edit.GetKey().GetID()
				newText := strings.TrimSpace(edit.GetMessage().GetText())
				if targetID != "" && newText != "" {
					m.mu.Lock()
					if !valid() {
						m.mu.Unlock()
						return false
					}
					editedAtMs := edit.GetTimestampMS()
					if editedAtMs <= 0 {
						editedAtMs = evt.Info.Timestamp.UnixMilli()
					}
					changed := m.applyMessageEditLocked(threadID, targetID, newText, 0, editedAtMs, true)
					m.mu.Unlock()
					if changed {
						m.schedulePersistCacheSnapshot()
					}
				}
				return true
			}
		}
	}

	ts := evt.Info.Timestamp.UnixMilli()
	if ts <= 0 {
		ts = time.Now().UnixMilli()
	}
	msgID := evt.Info.ID
	if msgID == "" {
		msgID = fmt.Sprintf("wa.%d.%d", threadID, ts)
	}

	m.mu.RLock()
	if !valid() {
		m.mu.RUnlock()
		return false
	}
	cli := m.cli
	m.mu.RUnlock()

	ctx := m.downloadContext(context.Background(), gen, threadID, msgID)
	wa := m.extractWAContent(ctx, cli, e2ee, evt, nil, msgID)
	if wa.isEmpty() {
		m.logger.Warn().
			Int64("raw_tid", rawThreadID).
			Int64("tid", threadID).
			Str("msg_id", msgID).
			Int64("sender_id", senderID).
			Type("msg_type", evt.Message).
			Bool("is_from_me", evt.Info.IsFromMe).
			Int64("ts_ms", ts).
			Msg("[MSG_TRACE] E2EE dropped empty content")
		return true
	}

	msg := &Message{
		ID:            msgID,
		ThreadID:      threadID,
		SenderID:      senderID,
		Text:          wa.text,
		Kind:          wa.kind,
		CallType:      wa.callType,
		CallMissed:    wa.callMissed,
		FileName:        wa.fileName,
		FileSize:        wa.fileSize,
		FileMime:        wa.fileMime,
		FilePath:        wa.filePath,
		AudioDurationMs: wa.audioDurationMs,
		ImagePath:       wa.imagePath,
		LinkURL:       wa.linkURL,
		LinkTitle:     wa.linkTitle,
		LinkDesc:      wa.linkDesc,
		LinkImagePath: wa.linkImgPath,
		TimestampMs:   ts,
	}
	snippet := messageSnippet(msg)

	tt := table.ENCRYPTED_OVER_WA_ONE_TO_ONE
	if evt.Info.Chat.Server == waTypes.GroupServer {
		tt = table.ENCRYPTED_OVER_WA_GROUP
	}

	m.mu.Lock()
	if !valid() {
		m.mu.Unlock()
		return false
	}
	isSelf := evt.Info.IsFromMe || (senderID != 0 && senderID == m.userID)
	msg.IsSelf = isSelf
	msg.SenderName = m.resolveSenderNameLocked(senderID, isSelf, evt.Info.PushName)
	if wa.replyToID != "" {
		msg.ReplyToID, msg.ReplyToSender, msg.ReplyToText = m.resolveReplyFieldsLocked(threadID, wa.replyToID, wa.replyToSenderID, "", 0, "")
	}
	alreadySeen := false
	if seen := m.msgSeen[threadID]; seen != nil {
		_, alreadySeen = seen[msg.ID]
	}
	var nextUnread int64
	hasUnread := false
	notify := !alreadySeen && !isSelf
	if th := m.threads[threadID]; th != nil && !isSelf {
		notify = notify && !messageReadByWatermark(ts, th.SelfReadWatermarkMs, true) && ts > th.EvictedMessageThroughMs
	}
	if !alreadySeen {
		if isSelf {
			nextUnread = 0
			hasUnread = true
		} else if notify {
			nextUnread = 1
			if th := m.threads[threadID]; th != nil && th.UnreadCount > 0 {
				nextUnread = th.UnreadCount + 1
			}
			hasUnread = true
		}
	}
	m.upsertThreadLocked(threadID, "", snippet, ts, nextUnread, hasUnread, tt, m.contactAvatars[threadID], false)
	if SyncTraceEnabled() {
		m.logger.Info().Str("ref", syncRef(evt.Info.ID)).Str("message_ref", syncRef(msg.ID)).
			Str("chat_ref", syncRef(strconv.FormatInt(threadID, 10))).Bool("group", tt == table.ENCRYPTED_OVER_WA_GROUP).
			Bool("self", isSelf).Bool("seen", alreadySeen).Bool("notify", notify).
			Int64("age_ms", time.Now().UnixMilli()-ts).Msg("[SYNC_TRACE] WA delivery decision")
	}
	m.upsertMessageLocked(msg, true, notify)
	m.mu.Unlock()
	m.logger.Info().
		Int64("raw_tid", rawThreadID).
		Int64("tid", threadID).
		Str("msg_id", msgID).
		Int64("sender_id", senderID).
		Str("kind", msg.Kind).
		Int64("ts_ms", ts).
		Int("text_len", len(msg.Text)).
		Bool("has_img", msg.ImagePath != "").
		Bool("has_file", msg.FilePath != "").
		Bool("has_link", msg.LinkURL != "").
		Msg("[MSG_TRACE] E2EE ingested")
	m.schedulePersistCacheSnapshot()
	return true
}

type ravenImageDecoder interface {
	DecodeImageMessage() (*waMediaTransport.ImageTransport, error)
}

type ravenVideoDecoder interface {
	DecodeVideoMessage() (*waMediaTransport.VideoTransport, error)
}

func (m *Manager) downloadImageTransport(
	ctx context.Context,
	e2ee *whatsmeow.Client,
	imgT *waMediaTransport.ImageTransport,
	archivePaths map[string]string,
	cacheKey string,
) string {
	if imgT == nil {
		return ""
	}
	tr := imgT.GetIntegral().GetTransport()
	return m.downloadWAMedia(ctx, e2ee, tr, archivePaths, tr.GetAncillary().GetMimetype(), cacheKey)
}

func (m *Manager) extractExtPreviewImage(
	ctx context.Context,
	e2ee *whatsmeow.Client,
	ext *waArmadilloXMA.ExtendedContentMessage,
	archivePaths map[string]string,
	msgID string,
) string {
	if ext == nil {
		return ""
	}
	candidates := make([]*waCommon.SubProtocol, 0, len(ext.GetPreviews())+1)
	candidates = append(candidates, ext.GetPreviews()...)
	if hdr := ext.GetHeaderImage(); hdr != nil {
		candidates = append(candidates, hdr)
	}
	for _, rawPreview := range candidates {
		if rawPreview == nil || len(rawPreview.GetPayload()) == 0 {
			continue
		}
		var imgT waMediaTransport.ImageTransport
		if err := proto.Unmarshal(rawPreview.GetPayload(), &imgT); err == nil {
			if p := m.downloadImageTransport(ctx, e2ee, &imgT, archivePaths, "wa-xma-"+msgID); p != "" {
				return p
			}
		}
		var vidT waMediaTransport.VideoTransport
		if err := proto.Unmarshal(rawPreview.GetPayload(), &vidT); err == nil {
			if tr := vidT.GetIntegral().GetTransport(); tr != nil {
				if th := tr.GetAncillary().GetThumbnail(); th != nil && len(th.GetJPEGThumbnail()) > 0 {
					thumbKey := "wa-xma-thumb-" + msgID
					if cached := findCachedMedia(m.mediaDir(), thumbKey); cached != "" {
						return cached
					}
					if saved, sErr := writeMediaAtomic(m.mediaDir(), mediaFileBase(thumbKey)+".jpg", th.GetJPEGThumbnail()); sErr == nil {
						return saved
					}
				}
			}
		}
	}
	return ""
}

func (m *Manager) extractWAContent(
	ctx context.Context,
	cli *messagix.Client,
	e2ee *whatsmeow.Client,
	evt *events.FBMessage,
	archivePaths map[string]string,
	msgID string,
) waExtractedContent {
	var res waExtractedContent
	if evt != nil && evt.FBApplication != nil {
		if qm := evt.FBApplication.GetMetadata().GetQuotedMessage(); qm != nil && qm.GetStanzaID() != "" {
			res.replyToID = qm.GetStanzaID()
			if p := qm.GetParticipant(); p != "" {
				if pcp, err := waTypes.ParseJID(p); err == nil {
					res.replyToSenderID, _ = strconv.ParseInt(pcp.User, 10, 64)
				}
			}
		}
	}
	switch msg := evt.Message.(type) {
	case *waConsumerApplication.ConsumerApplication:
		payload := msg.GetPayload()
		content := payload.GetContent()
		if content == nil {
			if appData := payload.GetApplicationData(); appData != nil && appData.GetRevoke() != nil {
				res.text = "[unsent]"
			}
			return res
		}
		switch c := content.GetContent().(type) {
		case *waConsumerApplication.ConsumerApplication_Content_MessageText:
			res.text = c.MessageText.GetText()
			res.linkURL = extractFirstHTTPURL(res.text)
		case *waConsumerApplication.ConsumerApplication_Content_ExtendedTextMessage:
			et := c.ExtendedTextMessage
			if et != nil {
				res.text = et.GetText().GetText()
				res.linkURL = firstValidHTTPURL(et.GetCanonicalURL(), et.GetMatchedText(), res.text)
				res.linkTitle = strings.TrimSpace(et.GetTitle())
				res.linkDesc = strings.TrimSpace(et.GetDescription())
				if thumb, err := et.DecodeThumbnail(); err == nil && thumb != nil {
					res.linkImgPath = m.downloadImageTransport(ctx, e2ee, thumb, archivePaths, "wa-etthumb-"+msgID)
				}
			}
		case *waConsumerApplication.ConsumerApplication_Content_StatusTextMessage:
			if st := c.StatusTextMessage.GetText(); st != nil {
				res.text = st.GetText().GetText()
				res.linkURL = firstValidHTTPURL(st.GetCanonicalURL(), st.GetMatchedText(), res.text)
				res.linkTitle = strings.TrimSpace(st.GetTitle())
				res.linkDesc = strings.TrimSpace(st.GetDescription())
			}
		case *waConsumerApplication.ConsumerApplication_Content_ImageMessage:
			if c.ImageMessage != nil {
				res.text = c.ImageMessage.GetCaption().GetText()
				if imgT, err := c.ImageMessage.Decode(); err == nil {
					res.imagePath = m.downloadImageTransport(ctx, e2ee, imgT, archivePaths, "wa-img-"+msgID)
					if strings.HasSuffix(strings.ToLower(res.imagePath), ".gif") || (imgT != nil && strings.EqualFold(imgT.GetIntegral().GetTransport().GetAncillary().GetMimetype(), "image/gif")) {
						res.kind = "gif"
					}
				}
			}
			if res.imagePath == "" && res.text == "" {
				res.text = "[E2EE image]"
			}
		case *waConsumerApplication.ConsumerApplication_Content_ViewOnceMessage:
			if c.ViewOnceMessage != nil {
				switch vo := c.ViewOnceMessage.GetViewOnceContent().(type) {
				case *waConsumerApplication.ConsumerApplication_ViewOnceMessage_ImageMessage:
					if imgT, err := vo.ImageMessage.Decode(); err == nil {
						res.imagePath = m.downloadImageTransport(ctx, e2ee, imgT, archivePaths, "wa-vo-"+msgID)
					}
					if res.imagePath == "" {
						res.text = "[E2EE image]"
					}
				case *waConsumerApplication.ConsumerApplication_ViewOnceMessage_VideoMessage:
					res.text = "[E2EE video]"
				default:
					res.text = "[View-once media]"
				}
			}
		case *waConsumerApplication.ConsumerApplication_Content_StickerMessage:
			if c.StickerMessage != nil {
				if stT, err := c.StickerMessage.Decode(); err == nil && stT != nil {
					if rfID := stT.GetAncillary().GetReceiverFetchID(); rfID != "" && cli != nil {
						if media, rErr := cli.FetchReceiverFetchMedia(ctx, rfID); rErr == nil && media != nil && media.URL != "" {
							res.imagePath = m.downloadHTTPImage(ctx, media.URL, media.MimeType, "wa-rf2-"+rfID)
						}
					} else {
						tr := stT.GetIntegral().GetTransport()
						res.imagePath = m.downloadWAMedia(ctx, e2ee, tr, archivePaths, tr.GetAncillary().GetMimetype(), "wa-stk2-"+msgID)
					}
				}
			}
			if res.imagePath == "" {
				res.text = "[E2EE sticker]"
			}
		case *waConsumerApplication.ConsumerApplication_Content_VideoMessage:
			isGif := false
			if c.VideoMessage != nil {
				res.text = c.VideoMessage.GetCaption().GetText()
				if vidT, err := c.VideoMessage.Decode(); err == nil && vidT != nil {
					tr := vidT.GetIntegral().GetTransport()
					mime := tr.GetAncillary().GetMimetype()
					isGif = vidT.GetAncillary().GetGifPlayback() || strings.EqualFold(mime, "image/gif")
					if th := tr.GetAncillary().GetThumbnail(); th != nil && len(th.GetJPEGThumbnail()) > 0 {
						thumbKey := "wa-vthumb-" + msgID
						if cached := findCachedMedia(m.mediaDir(), thumbKey); cached != "" {
							res.imagePath = cached
						} else if saved, sErr := writeMediaAtomic(m.mediaDir(), mediaFileBase(thumbKey)+".jpg", th.GetJPEGThumbnail()); sErr == nil {
							res.imagePath = saved
						}
					}
					if strings.HasPrefix(strings.ToLower(mime), "image/") || (isGif && mime == "") {
						imgMime := mime
						if imgMime == "" {
							imgMime = "image/gif"
						}
						// Meta encrypts GIFs sent inside VideoMessage with WhatsApp Video Keys (MediaVideo).
						gifPath := m.downloadWAMediaType(ctx, e2ee, tr, archivePaths, whatsmeow.MediaVideo, imgMime, "gif"+extForFile("", imgMime, nil), "wa-vimg-"+msgID)
						if gifPath == "" {
							gifPath = m.downloadWAMedia(ctx, e2ee, tr, archivePaths, imgMime, "wa-vimg-"+msgID)
						}
						if gifPath != "" {
							res.imagePath = gifPath
						}
						if isGif {
							res.kind = "gif"
						}
					} else {
						if isGif {
							res.kind = "gif"
						} else {
							res.kind = "file"
						}
						res.fileMime = mime
						res.fileSize = int64(tr.GetAncillary().GetFileLength())
						if isGif {
							res.fileName = "gif" + extForFile("", mime, nil)
						} else {
							res.fileName = "video" + extForFile("", mime, nil)
						}
						res.filePath = m.downloadWAMediaType(ctx, e2ee, tr, archivePaths, whatsmeow.MediaVideo, mime, res.fileName, "wa-vid-"+msgID)
					}
				}
			}
			if res.imagePath == "" && res.kind == "" && res.text == "" {
				if isGif {
					res.text = "[GIF]"
				} else {
					res.text = "[E2EE video]"
				}
			}
		case *waConsumerApplication.ConsumerApplication_Content_AudioMessage:
			if c.AudioMessage != nil {
				res.kind = "audio"
				if c.AudioMessage.GetPTT() {
					res.kind = "voice"
				}
				if audT, err := c.AudioMessage.Decode(); err == nil && audT != nil {
					tr := audT.GetIntegral().GetTransport()
					res.fileMime = tr.GetAncillary().GetMimetype()
					res.fileSize = int64(tr.GetAncillary().GetFileLength())
					if secs := audT.GetAncillary().GetSeconds(); secs > 0 {
						res.audioDurationMs = int64(secs) * 1000
					}
					ext := extForFile("", res.fileMime, nil)
					if c.AudioMessage.GetPTT() {
						res.fileName = "voice_note" + ext
					} else {
						res.fileName = "audio" + ext
					}
					res.filePath = m.downloadWAMediaType(ctx, e2ee, tr, archivePaths, whatsmeow.MediaAudio, res.fileMime, res.fileName, "wa-aud-"+msgID)
				}
				if res.fileName == "" {
					if c.AudioMessage.GetPTT() {
						res.fileName = "Voice message"
					} else {
						res.fileName = "Audio"
					}
				}
			}
		case *waConsumerApplication.ConsumerApplication_Content_DocumentMessage:
			if c.DocumentMessage != nil {
				res.kind = "file"
				res.fileName = sanitizeFileName(c.DocumentMessage.GetFileName())
				if docT, err := c.DocumentMessage.Decode(); err == nil && docT != nil {
					tr := docT.GetIntegral().GetTransport()
					res.fileMime = tr.GetAncillary().GetMimetype()
					res.fileSize = int64(tr.GetAncillary().GetFileLength())
					if res.fileName == "" {
						res.fileName = "document" + extForFile("", res.fileMime, nil)
					}
					res.filePath = m.downloadWAMediaType(ctx, e2ee, tr, archivePaths, whatsmeow.MediaDocument, res.fileMime, res.fileName, "wa-doc-"+msgID)
				}
				if res.fileName == "" {
					res.fileName = "Document"
				}
			}
		case *waConsumerApplication.ConsumerApplication_Content_GroupInviteMessage:
			if name := strings.TrimSpace(c.GroupInviteMessage.GetGroupName()); name != "" {
				res.text = "[Group invite] " + name
			} else {
				res.text = "[Group invite]"
			}
		case *waConsumerApplication.ConsumerApplication_Content_ContactMessage:
			if ct, err := c.ContactMessage.Decode(); err == nil && ct != nil && strings.TrimSpace(ct.GetAncillary().GetDisplayName()) != "" {
				res.text = "[Contact] " + strings.TrimSpace(ct.GetAncillary().GetDisplayName())
			} else {
				res.text = "[Contact]"
			}
		case *waConsumerApplication.ConsumerApplication_Content_ContactsArrayMessage:
			res.text = "[Contacts]"
		case *waConsumerApplication.ConsumerApplication_Content_LocationMessage:
			if loc := c.LocationMessage; loc != nil {
				name := strings.TrimSpace(loc.GetLocation().GetName())
				addr := strings.TrimSpace(loc.GetAddress())
				if name != "" && addr != "" {
					res.text = "[Location] " + name + " - " + addr
				} else if name != "" {
					res.text = "[Location] " + name
				} else if addr != "" {
					res.text = "[Location] " + addr
				} else {
					res.text = "[Location]"
				}
			}
		case *waConsumerApplication.ConsumerApplication_Content_LiveLocationMessage:
			res.text = "[Live location]"
		case *waConsumerApplication.ConsumerApplication_Content_PollCreationMessage:
			if c.PollCreationMessage != nil {
				rawOpts := c.PollCreationMessage.GetOptions()
				opts := make([]table.PollOption, 0, len(rawOpts))
				for i, opt := range rawOpts {
					if opt != nil && strings.TrimSpace(opt.GetOptionName()) != "" {
						opts = append(opts, table.PollOption{
							OptionID: int64(i + 1),
							Text:     opt.GetOptionName(),
						})
					}
				}
				m.mu.RLock()
				uid := m.userID
				m.mu.RUnlock()
				res.text = formatPollText(c.PollCreationMessage.GetName(), opts, nil, uid)
			} else {
				res.text = "[Poll]"
			}
		case *waConsumerApplication.ConsumerApplication_Content_EditMessage,
			*waConsumerApplication.ConsumerApplication_Content_ReactionMessage,
			*waConsumerApplication.ConsumerApplication_Content_PollUpdateMessage:
			// Ignore metadata-only updates instead of rendering [E2EE message].
			return res
		default:
			m.logger.Info().Str("msg_id", msgID).Type("content_type", c).Msg("Unhandled ConsumerApplication E2EE content type")
			res.text = "[E2EE message]"
		}
	case *waArmadilloApplication.Armadillo:
		content := msg.GetPayload().GetContent()
		if content == nil {
			return res
		}
		if ext := content.GetExtendedContentMessage(); ext != nil {
			if kind, callType, missed, summary := decodeArmadilloCall(ext); kind != "" {
				res.kind = kind
				res.callType = callType
				res.callMissed = missed
				res.text = summary
				return res
			}
			res.linkURL = extractExtURL(ext)
			res.linkTitle = ext.GetTitleText()
			res.linkDesc = ext.GetSubtitleText()
			res.text = ext.GetMessageText()
			if res.linkURL == "" && res.text != "" {
				res.linkURL = extractFirstHTTPURL(res.text)
			}
			if res.linkURL == "" && (res.linkTitle != "" || ext.GetTargetID() != "") {
				var firstAction, firstNative string
				if ctas := ext.GetCtas(); len(ctas) > 0 {
					firstAction = ctas[0].GetActionURL()
					firstNative = ctas[0].GetNativeURL()
				}
				m.logger.Info().
					Str("msg_id", msgID).
					Str("target_type", ext.GetTargetType().String()).
					Str("target_id", ext.GetTargetID()).
					Int("title_len", len(res.linkTitle)).
					Int("cta_count", len(ext.GetCtas())).
					Bool("has_cta_action", firstAction != "").
					Bool("has_cta_native", firstNative != "").
					Msg("E2EE XMA share preview missing HTTP link URL")
			}
			if p := m.extractExtPreviewImage(ctx, e2ee, ext, archivePaths, msgID); p != "" {
				if res.linkURL == "" && res.linkTitle == "" {
					res.imagePath = p
				} else {
					res.linkImgPath = p
				}
			} else if res.linkTitle != "" && res.linkImgPath == "" && res.imagePath == "" {
				var versions []int32
				for _, rp := range ext.GetPreviews() {
					if rp != nil {
						versions = append(versions, rp.GetVersion())
					}
				}
				m.logger.Info().
					Str("msg_id", msgID).
					Str("target_type", ext.GetTargetType().String()).
					Int("preview_count", len(ext.GetPreviews())).
					Bool("has_header_image", ext.GetHeaderImage() != nil).
					Ints32("preview_versions", versions).
					Msg("E2EE XMA share preview missing image")
			}
			if res.isEmpty() {
				res.text = "[E2EE attachment]"
			}
			return res
		}
		if content.GetCommonSticker() != nil {
			res.text = "[Sticker]"
			return res
		}
		if content.GetScreenshotAction() != nil {
			res.text = "Took a screenshot"
			return res
		}
		if nr := content.GetNoteReplyMessage(); nr != nil {
			if txt := nr.GetTextContent().GetText(); txt != "" {
				res.text = txt
			} else if noteTxt := nr.GetNoteText().GetText(); noteTxt != "" {
				res.text = "[Note] " + noteTxt
			} else {
				res.text = "[Note reply]"
			}
			return res
		}
		if sear := content.GetExtendedMessageContentWithSear(); sear != nil {
			if u := unwrapFBRedirectURL(sear.GetNativeURL()); isValidHTTPURL(u) {
				res.linkURL = u
			} else {
				res.text = "[Shared content]"
			}
			return res
		}
		if gal := content.GetImageGalleryMessage(); gal != nil {
			if imgs, err := gal.Decode(); err == nil && len(imgs) > 0 {
				res.imagePath = m.downloadImageTransport(ctx, e2ee, imgs[0], archivePaths, "wa-gal-"+msgID)
				if len(imgs) > 1 {
					res.text = fmt.Sprintf("[%d photos]", len(imgs))
				}
			}
			if res.imagePath == "" && res.text == "" {
				res.text = "[E2EE gallery]"
			}
			return res
		}
		var ravenDec ravenImageDecoder
		if r := content.GetRavenMessage(); r != nil {
			ravenDec = r
		} else if r := content.GetRavenMessageMsgr(); r != nil {
			ravenDec = r
		}
		if ravenDec != nil {
			if imgT, err := ravenDec.DecodeImageMessage(); err == nil && imgT != nil {
				res.imagePath = m.downloadImageTransport(ctx, e2ee, imgT, archivePaths, "wa-raven-"+msgID)
				if res.imagePath == "" {
					res.text = "[E2EE image]"
				}
				return res
			}
			if rv, ok := ravenDec.(ravenVideoDecoder); ok {
				if vidT, err := rv.DecodeVideoMessage(); err == nil && vidT != nil {
					tr := vidT.GetIntegral().GetTransport()
					mime := tr.GetAncillary().GetMimetype()
					res.kind = "file"
					res.fileMime = mime
					res.fileSize = int64(tr.GetAncillary().GetFileLength())
					res.fileName = "video" + extForFile("", mime, nil)
					if th := tr.GetAncillary().GetThumbnail(); th != nil && len(th.GetJPEGThumbnail()) > 0 {
						thumbKey := "wa-ravenvthumb-" + msgID
						if cached := findCachedMedia(m.mediaDir(), thumbKey); cached != "" {
							res.imagePath = cached
						} else if saved, sErr := writeMediaAtomic(m.mediaDir(), mediaFileBase(thumbKey)+".jpg", th.GetJPEGThumbnail()); sErr == nil {
							res.imagePath = saved
						}
					}
					res.filePath = m.downloadWAMediaType(ctx, e2ee, tr, archivePaths, whatsmeow.MediaVideo, mime, res.fileName, "wa-ravenvid-"+msgID)
					if res.filePath == "" && res.imagePath == "" {
						res.kind = ""
						res.text = "[E2EE video]"
					}
					return res
				}
			}
			res.text = "[View-once media]"
			return res
		}
		if content.GetRavenActionNotifMessage() != nil {
			// View-once action receipt (opened/replayed/screenshot) — not a chat message bubble.
			return res
		}
		if content.GetBumpExistingMessage() != nil {
			res.text = "Bumped a message"
			return res
		}
		m.logger.Info().Str("msg_id", msgID).Type("armadillo_type", content.GetContent()).Msg("Unhandled Armadillo E2EE content type")
		res.text = "[E2EE attachment]"
	default:
		if msg != nil {
			m.logger.Warn().Str("msg_id", msgID).Type("msg_type", msg).Msg("Unhandled E2EE message protobuf type")
			res.text = "[E2EE message]"
		}
	}
	return res
}

func unwrapFBRedirectURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	scheme := strings.ToLower(parsed.Scheme)
	host := strings.ToLower(parsed.Hostname())
	if strings.HasSuffix(host, "facebook.com") && parsed.Path == "/l.php" {
		if target := parsed.Query().Get("u"); target != "" {
			return target
		}
	}
	if scheme == "fb" || scheme == "fb-messenger" {
		q := parsed.Query()
		for _, key := range []string{"href", "u", "url"} {
			if target := strings.TrimSpace(q.Get(key)); target != "" && isValidHTTPURL(target) {
				return target
			}
		}
		if id := strings.Trim(parsed.Path, "/"); isNumericID(id) {
			switch host {
			case "video", "watch":
				return "https://www.facebook.com/watch/?v=" + id
			case "reel", "reels":
				return "https://www.facebook.com/reel/" + id
			case "event":
				return "https://www.facebook.com/events/" + id
			case "group":
				return "https://www.facebook.com/groups/" + id
			case "profile", "page":
				return "https://www.facebook.com/profile.php?id=" + id
			case "photo":
				return "https://www.facebook.com/photo/?fbid=" + id
			}
		}
	}
	return raw
}

func isNumericID(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isValidHTTPURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Host != ""
}

func firstValidHTTPURL(candidates ...string) string {
	for _, c := range candidates {
		c = unwrapFBRedirectURL(c)
		if isValidHTTPURL(c) {
			return c
		}
		if u := extractFirstHTTPURL(c); u != "" {
			return u
		}
	}
	return ""
}

func extractFirstHTTPURL(text string) string {
	for _, tok := range strings.Fields(text) {
		tok = strings.TrimLeft(tok, "<([{\"'")
		tok = strings.TrimRight(tok, ".,;:!?)]}\"'")
		if !strings.HasPrefix(tok, "http://") && !strings.HasPrefix(tok, "https://") {
			continue
		}
		tok = unwrapFBRedirectURL(tok)
		if isValidHTTPURL(tok) {
			return tok
		}
	}
	return ""
}

func formatCallDuration(ms int64) string {
	if ms <= 0 {
		return ""
	}
	sec := (ms + 500) / 1000
	if sec < 1 {
		sec = 1
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func formatCallSummary(isVideo, missed, ongoing bool, durationMs int64) string {
	noun := "voice call"
	capNoun := "Voice call"
	if isVideo {
		noun = "video call"
		capNoun = "Video call"
	}
	if ongoing {
		return "Ongoing " + noun
	}
	if missed {
		return "Missed " + noun
	}
	if dur := formatCallDuration(durationMs); dur != "" {
		return capNoun + " (" + dur + ")"
	}
	return capNoun
}

type recentCallDuration struct {
	durationMs int64
	endedAt    time.Time
	callType   string
}

func hasCallDuration(text string) bool {
	open := strings.LastIndex(text, "(")
	close := strings.LastIndex(text, ")")
	if open < 0 || close <= open+1 {
		return false
	}
	for i := open + 1; i < close; i++ {
		if text[i] >= '0' && text[i] <= '9' {
			return true
		}
	}
	return false
}

func appendCallDuration(text string, durationMs int64) string {
	dur := formatCallDuration(durationMs)
	if dur == "" || hasCallDuration(text) {
		return text
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "(" + dur + ")"
	}
	return trimmed + " (" + dur + ")"
}

func replaceCallDuration(text string, durationMs int64) string {
	dur := formatCallDuration(durationMs)
	if dur == "" {
		return text
	}
	trimmed := strings.TrimSpace(text)
	if hasCallDuration(trimmed) {
		if open := strings.LastIndex(trimmed, " ("); open > 0 && strings.HasSuffix(trimmed, ")") {
			trimmed = strings.TrimSpace(trimmed[:open])
		} else if open := strings.LastIndex(trimmed, "("); open >= 0 && strings.HasSuffix(trimmed, ")") {
			trimmed = strings.TrimSpace(trimmed[:open])
		}
	}
	if trimmed == "" {
		return "(" + dur + ")"
	}
	return trimmed + " (" + dur + ")"
}

func (m *Manager) callThreadKeysLocked(threadID int64) []int64 {
	if threadID <= 0 {
		return nil
	}
	seen := map[int64]bool{threadID: true}
	keys := []int64{threadID}
	if mapped := m.mapThreadKeyLocked(threadID); mapped > 0 && !seen[mapped] {
		seen[mapped] = true
		keys = append(keys, mapped)
	}
	for waID, mapped := range m.waThreadMap {
		if (mapped == threadID || waID == threadID) && !seen[waID] && waID > 0 {
			seen[waID] = true
			keys = append(keys, waID)
		}
		if waID == threadID && mapped > 0 && !seen[mapped] {
			seen[mapped] = true
			keys = append(keys, mapped)
		}
	}
	return keys
}

func (m *Manager) recordCompletedCallLocked(active *activeCallState) {
	if active == nil || active.connectedAt.IsZero() {
		return
	}
	now := time.Now()
	durMs := now.Sub(active.connectedAt).Milliseconds()
	if durMs <= 0 {
		return
	}
	tid := active.threadID
	if tid <= 0 && active.info.CallerID != "" {
		tid, _ = strconv.ParseInt(active.info.CallerID, 10, 64)
	}
	keys := m.callThreadKeysLocked(tid)
	if len(keys) == 0 {
		return
	}
	if m.recentCallDurations == nil {
		m.recentCallDurations = make(map[int64]recentCallDuration)
	}
	rec := recentCallDuration{
		durationMs: durMs,
		endedAt:    now,
		callType:   active.info.CallType,
	}
	for _, k := range keys {
		m.recentCallDurations[k] = rec
		list := m.messages[k]
		start := len(list) - 5
		if start < 0 {
			start = 0
		}
		for i := len(list) - 1; i >= start; i-- {
			msg := list[i]
			if msg == nil || msg.Kind != "call" || msg.CallMissed {
				continue
			}
			diffMs := now.UnixMilli() - msg.TimestampMs
			if diffMs < -60000 || diffMs > 60000 {
				continue
			}
			updated := replaceCallDuration(msg.Text, durMs)
			if updated != msg.Text {
				msg.Text = updated
				m.refreshThreadSnippetFromMsgLocked(msg, true)
				cp := cloneMessage(msg)
				m.pushEventLocked(Event{Type: "message", ThreadID: k, Message: &cp})
				break
			}
		}
	}
}

func (m *Manager) enrichCallMessageDurationLocked(msg *Message) {
	if msg == nil || msg.Kind != "call" || msg.CallMissed || len(m.recentCallDurations) == 0 {
		return
	}
	rec, ok := m.recentCallDurations[msg.ThreadID]
	if !ok || rec.durationMs <= 0 {
		return
	}
	now := time.Now()
	if now.Sub(rec.endedAt) > 60*time.Second {
		return
	}
	if msg.TimestampMs > 0 {
		diffMs := rec.endedAt.UnixMilli() - msg.TimestampMs
		if diffMs < -120000 || diffMs > 120000 {
			return
		}
	}
	msg.Text = replaceCallDuration(msg.Text, rec.durationMs)
}

func decodeArmadilloCall(ext *waArmadilloXMA.ExtendedContentMessage) (kind, callType string, missed bool, summary string) {
	if ext == nil {
		return "", "", false, ""
	}
	tt := ext.GetTargetType()
	isRTC := tt >= waArmadilloXMA.ExtendedContentMessage_RTC_AUDIO_CALL && tt <= waArmadilloXMA.ExtendedContentMessage_RTC_ONGOING_VIDEO_CALL
	var ctaType string
	for _, cta := range ext.GetCtas() {
		if t := strings.ToLower(cta.GetCtaType()); strings.HasPrefix(t, "xma_rtc_") || strings.Contains(t, "rtc_") {
			isRTC = true
			ctaType = t
			break
		}
	}
	if !isRTC {
		return "", "", false, ""
	}
	isVideo := tt == waArmadilloXMA.ExtendedContentMessage_RTC_VIDEO_CALL ||
		tt == waArmadilloXMA.ExtendedContentMessage_RTC_MISSED_VIDEO_CALL ||
		tt == waArmadilloXMA.ExtendedContentMessage_RTC_GROUP_VIDEO_CALL ||
		tt == waArmadilloXMA.ExtendedContentMessage_RTC_MISSED_GROUP_VIDEO_CALL ||
		tt == waArmadilloXMA.ExtendedContentMessage_RTC_ONGOING_VIDEO_CALL ||
		strings.Contains(ctaType, "video")
	missed = tt == waArmadilloXMA.ExtendedContentMessage_RTC_MISSED_AUDIO_CALL ||
		tt == waArmadilloXMA.ExtendedContentMessage_RTC_MISSED_VIDEO_CALL ||
		tt == waArmadilloXMA.ExtendedContentMessage_RTC_MISSED_GROUP_AUDIO_CALL ||
		tt == waArmadilloXMA.ExtendedContentMessage_RTC_MISSED_GROUP_VIDEO_CALL ||
		strings.Contains(ctaType, "missed")
	ongoing := tt == waArmadilloXMA.ExtendedContentMessage_RTC_ONGOING_AUDIO_CALL ||
		tt == waArmadilloXMA.ExtendedContentMessage_RTC_ONGOING_VIDEO_CALL ||
		strings.Contains(ctaType, "ongoing")

	callType = "audio"
	if isVideo {
		callType = "video"
	}
	title := strings.TrimSpace(ext.GetTitleText())
	sub := strings.TrimSpace(ext.GetSubtitleText())
	switch {
	case title != "" && sub != "":
		summary = title + " (" + sub + ")"
	case title != "":
		summary = title
	default:
		summary = formatCallSummary(isVideo, missed, ongoing, 0)
	}
	return "call", callType, missed, summary
}

func extractURLFromBlob(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if u := unwrapFBRedirectURL(s); isValidHTTPURL(u) {
		return u
	}
	s = strings.ReplaceAll(s, `\/`, "/")
	for _, prefix := range []string{"https://", "http://"} {
		idx := strings.Index(s, prefix)
		if idx < 0 {
			continue
		}
		tail := s[idx:]
		end := strings.IndexAny(tail, " \t\r\n\"'<>\\)]}")
		if end >= 0 {
			tail = tail[:end]
		}
		tail = strings.TrimRight(tail, ".,;:!?")
		tail = unwrapFBRedirectURL(tail)
		if isValidHTTPURL(tail) {
			return tail
		}
	}
	return ""
}

func extractExtURL(ext *waArmadilloXMA.ExtendedContentMessage) string {
	if ext == nil {
		return ""
	}
	for _, cta := range ext.GetCtas() {
		for _, candidate := range []string{cta.GetNativeURL(), cta.GetActionURL(), cta.GetActionContentBlob()} {
			if u := extractURLFromBlob(candidate); u != "" {
				return u
			}
		}
	}
	for _, candidate := range []string{ext.GetContentRef(), ext.GetXmaDataclass(), ext.GetHeaderSubtitle(), ext.GetSubtitleText()} {
		if u := extractURLFromBlob(candidate); u != "" {
			return u
		}
	}
	if tid := strings.TrimSpace(ext.GetTargetID()); isNumericID(tid) {
		switch ext.GetTargetType() {
		case waArmadilloXMA.ExtendedContentMessage_FB_FEED_VIDEO_SHARE:
			return "https://www.facebook.com/watch/?v=" + tid
		case waArmadilloXMA.ExtendedContentMessage_FB_SHORT:
			return "https://www.facebook.com/reel/" + tid
		case waArmadilloXMA.ExtendedContentMessage_FB_EVENT:
			return "https://www.facebook.com/events/" + tid
		case waArmadilloXMA.ExtendedContentMessage_FB_FEED_SHARE,
			waArmadilloXMA.ExtendedContentMessage_FB_GROUP_POST,
			waArmadilloXMA.ExtendedContentMessage_FB_FEED_POST_PRIVATE_REPLY:
			return "https://www.facebook.com/" + tid
		}
	}
	return ""
}

func extractWrappedXMAURL(xma *table.WrappedXMA) string {
	if xma == nil {
		return ""
	}
	var ctaAction, ctaNative, ctaBlob string
	var ctaTargetID int64
	if xma.CTA != nil {
		ctaAction = xma.CTA.ActionUrl
		ctaNative = xma.CTA.NativeUrl
		ctaBlob = xma.CTA.ActionContentBlob
		ctaTargetID = xma.CTA.TargetId
	}
	for _, candidate := range []string{xma.ActionUrl, ctaAction, ctaNative, ctaBlob, xma.XmaDataclass, xma.HeaderSubtitleText, xma.SubtitleText, xma.HeaderTitle} {
		if u := extractURLFromBlob(candidate); u != "" {
			return u
		}
	}
	tid := xma.TargetId
	if tid <= 0 {
		tid = ctaTargetID
	}
	if tid > 0 {
		idStr := strconv.FormatInt(tid, 10)
		kind := strings.ToUpper(xma.LoggingGenericXMAContentType + " " + xma.XMATypeOne + " " + xma.XMATypeTwo)
		switch {
		case strings.Contains(kind, "VIDEO"):
			return "https://www.facebook.com/watch/?v=" + idStr
		case strings.Contains(kind, "REEL") || strings.Contains(kind, "SHORT"):
			return "https://www.facebook.com/reel/" + idStr
		case strings.Contains(kind, "EVENT"):
			return "https://www.facebook.com/events/" + idStr
		case strings.Contains(kind, "GROUP"):
			return "https://www.facebook.com/groups/" + idStr
		case strings.Contains(kind, "POST") || strings.Contains(kind, "SHARE") || strings.Contains(kind, "FEED"):
			return "https://www.facebook.com/" + idStr
		}
	}
	return ""
}

func (m *Manager) resolveReplyFieldsLocked(
	threadID int64,
	replyToID string,
	replySenderID int64,
	rawText string,
	attType table.AttachmentType,
	mediaURL string,
) (string, string, string) {
	replyToID = strings.TrimSpace(replyToID)
	if replyToID == "" {
		return "", "", ""
	}
	replyToText := strings.TrimSpace(rawText)
	replyToSender := ""
	if replySenderID > 0 {
		replyToSender = m.resolveSenderNameLocked(replySenderID, replySenderID == m.userID, "")
	}
	if replyToText == "" || replyToSender == "" {
		for _, prev := range m.messages[threadID] {
			if prev != nil && prev.ID == replyToID {
				if replyToSender == "" {
					replyToSender = prev.SenderName
				}
				if replyToText == "" {
					replyToText = messageSnippet(prev)
				}
				break
			}
		}
	}
	if replyToText == "" {
		switch attType {
		case table.AttachmentTypeImage:
			replyToText = "[Photo]"
		case table.AttachmentTypeVideo:
			replyToText = "[Video]"
		case table.AttachmentTypeAudio:
			replyToText = "[Voice message]"
		case table.AttachmentTypeAnimatedImage:
			replyToText = "[GIF]"
		case table.AttachmentTypeSticker:
			replyToText = "[Sticker]"
		default:
			if mediaURL != "" {
				replyToText = "[Media]"
			} else {
				replyToText = "[Message]"
			}
		}
	}
	return replyToID, replyToSender, replyToText
}

func (m *Manager) resolveSenderNameLocked(senderID int64, isSelf bool, fallback string) string {
	if name := m.contacts[senderID]; name != "" {
		return name
	}
	if isSelf && m.userName != "" {
		return m.userName
	}
	if fallback != "" {
		return fallback
	}
	if senderID != 0 {
		return strconv.FormatInt(senderID, 10)
	}
	return ""
}
