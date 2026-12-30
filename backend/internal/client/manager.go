package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/messagix"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/methods"
	"go.mau.fi/mautrix-meta/pkg/messagix/securehistory"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waArmadilloBackupMessage"
	"go.mau.fi/whatsmeow/proto/waConsumerApplication"
	"go.mau.fi/whatsmeow/proto/waMsgApplication"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"messenger-bb10/backend/internal/logbuf"
	"messenger-bb10/backend/internal/store"
	"messenger-bb10/backend/internal/wastore"
)

var (
	ErrBadInput       = errors.New("invalid input")
	ErrNotLoggedIn    = errors.New("not logged in")
	ErrNotConnected   = errors.New("not connected to Meta socket")
	ErrThreadNotFound = errors.New("thread not found")
)

const (
	maxBufferedEvents         = 960
	maxMessagesPerChat        = 1000
	maxHistoryMessagesPerChat = 2500
	connectWaitTimeout        = 15 * time.Second
	fetchMessagesWait         = 8 * time.Second
	// MetaAIMessengerID is Meta AI's official Messenger Lightspeed user/thread ID.
	MetaAIMessengerID int64 = 156025504001094
)

func cleanAIMarkdown(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "**", ""), "\n")
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		indent := line[:len(line)-len(trimmed)]
		for strings.HasPrefix(trimmed, "#") {
			rest := strings.TrimLeft(trimmed, "#")
			if strings.HasPrefix(rest, " ") {
				trimmed = strings.TrimSpace(rest)
				break
			}
			break
		}
		if strings.HasPrefix(trimmed, "* ") {
			trimmed = "• " + trimmed[2:]
		} else if strings.HasPrefix(trimmed, "- ") {
			trimmed = "• " + trimmed[2:]
		}
		lines[i] = indent + trimmed
	}
	return strings.Join(lines, "\n")
}

// Status represents daemon and Meta connection state.
type Status struct {
	OK              bool   `json:"ok"`
	LoggedIn        bool   `json:"logged_in"`
	Connected       bool   `json:"connected"`
	E2EEConnected   bool   `json:"e2ee_connected"`
	E2EEStatus      string `json:"e2ee_status,omitempty"`
	HistoryEnrolled bool   `json:"history_enrolled"`
	HistoryStatus   string `json:"history_status,omitempty"`
	UserID          string `json:"user_id"`
	Name            string `json:"name"`
	Username        string `json:"username,omitempty"`
	Email           string `json:"email,omitempty"`
	AvatarPath      string `json:"avatar_path,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
	ActiveCall      *CallEvent `json:"active_call,omitempty"`
}

// ContactView represents a contact or user search result.
type ContactView struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	AvatarPath string `json:"avatar_path,omitempty"`
	Subtitle   string `json:"subtitle,omitempty"`
	Online     bool   `json:"online,omitempty"`
	Section    string `json:"section,omitempty"` // "suggested" | "contacts" | "more"
}

// MessageSearchResult represents a matched message from local cached threads.
type MessageSearchResult struct {
	ThreadID    int64  `json:"thread_id"`
	ThreadName  string `json:"thread_name"`
	Encrypted   bool   `json:"encrypted"`
	MessageID   string `json:"message_id"`
	SenderName  string `json:"sender_name"`
	Text        string `json:"text"`
	TimestampMs int64  `json:"timestamp_ms"`
}

// Thread represents a Messenger conversation summary.
type Thread struct {
	ID                   int64  `json:"id"`
	Name                 string `json:"name"`
	PeerNickname         string `json:"peer_nickname,omitempty"`
	Snippet              string `json:"snippet"`
	LastMessageIsSelf    bool   `json:"last_is_self,omitempty"`
	LastActivityMs       int64  `json:"last_activity_ms"`
	UnreadCount          int64  `json:"unread_count"`
	ThreadType           int64  `json:"thread_type"`
	ParentThreadKey      int64  `json:"parent_thread_key,omitempty"`
	Encrypted            bool   `json:"encrypted"`
	Online               bool   `json:"online,omitempty"`
	LastActiveMs         int64  `json:"last_active_ms,omitempty"`
	AvatarPath           string `json:"avatar_path,omitempty"`
	Folder               string `json:"folder,omitempty"`
	MuteExpireMs         int64  `json:"mute_expire_ms,omitempty"`
	PinnedMessageID      string `json:"pinned_message_id,omitempty"`
	PinnedMessageText    string `json:"pinned_message_text,omitempty"`
	PinnedMessageSender  string `json:"pinned_message_sender,omitempty"`
	ReadWatermarkMs      int64  `json:"read_watermark_ms,omitempty"`
	SelfReadWatermarkMs  int64  `json:"self_read_watermark_ms,omitempty"`
	EvictedMessageThroughMs int64 `json:"evicted_message_through_ms,omitempty"`
	DeliveredWatermarkMs int64  `json:"delivered_watermark_ms,omitempty"`
	CustomEmoji          string `json:"custom_emoji,omitempty"`
	ThemeFbid            int64  `json:"theme_fbid,omitempty"`
	DisappearingTtl          int64  `json:"disappearing_ttl,omitempty"`
	InviteLink               string `json:"invite_link,omitempty"`
	Description              string `json:"description,omitempty"`
	MemberCount              int64  `json:"member_count,omitempty"`
	PendingJoinRequestsCount int64  `json:"pending_join_requests_count,omitempty"`
}

// ParticipantView represents a group or chat participant.
type ParticipantView struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Nickname   string `json:"nickname,omitempty"`
	AvatarPath string `json:"avatar_path,omitempty"`
	IsAdmin    bool   `json:"is_admin,omitempty"`
	ReadMs     int64  `json:"read_ms,omitempty"`
}

// PollOptionView describes a single poll choice for API consumers.
type PollOptionView struct {
	ID       int64  `json:"id"`
	Text     string `json:"text"`
	Votes    int    `json:"votes"`
	Selected bool   `json:"selected,omitempty"`
}

// Message represents a single Messenger message.
type Message struct {
	ID            string            `json:"id"`
	ThreadID      int64             `json:"thread_id"`
	SenderID       int64             `json:"sender_id"`
	SenderName     string            `json:"sender_name"`
	SenderNickname string            `json:"sender_nickname,omitempty"`
	Text           string            `json:"text"`
	EditCount      int64             `json:"edit_count,omitempty"`
	EditedAtMs     int64             `json:"edited_at_ms,omitempty"`
	Kind          string            `json:"kind,omitempty"`
	CallType      string            `json:"call_type,omitempty"`
	CallMissed    bool              `json:"call_missed,omitempty"`
	PollID        int64             `json:"poll_id,omitempty"`
	PollQuestion  string            `json:"poll_question,omitempty"`
	PollOptions   []PollOptionView  `json:"poll_options,omitempty"`
	FileName        string            `json:"file_name,omitempty"`
	FileSize        int64             `json:"file_size,omitempty"`
	FileMime        string            `json:"file_mime,omitempty"`
	FilePath        string            `json:"file_path,omitempty"`
	AudioDurationMs int64             `json:"audio_duration_ms,omitempty"`
	ImagePath       string            `json:"image_path,omitempty"`
	LinkURL       string            `json:"link_url,omitempty"`
	LinkTitle     string            `json:"link_title,omitempty"`
	LinkDesc      string            `json:"link_desc,omitempty"`
	LinkImagePath string            `json:"link_image_path,omitempty"`
	Suggestions   []string          `json:"suggestions,omitempty"`
	ReplyToID     string            `json:"reply_to_id,omitempty"`
	ReplyToSender string            `json:"reply_to_sender,omitempty"`
	ReplyToText   string            `json:"reply_to_text,omitempty"`
	Reactions     map[string]string `json:"reactions,omitempty"`
	TimestampMs   int64             `json:"timestamp_ms"`
	IsSelf        bool              `json:"is_self"`
	AwaitingLightspeedPush bool      `json:"awaiting_lightspeed_push,omitempty"`
}

func cloneMessage(msg *Message) Message {
	cp := *msg
	cp.Reactions = maps.Clone(msg.Reactions)
	cp.PollOptions = slices.Clone(msg.PollOptions)
	cp.Suggestions = slices.Clone(msg.Suggestions)
	return cp
}

// TypingEvent represents an incoming typing indicator update.
type TypingEvent struct {
	ThreadID   int64  `json:"thread_id"`
	SenderID   int64  `json:"sender_id"`
	SenderName string `json:"sender_name,omitempty"`
	IsTyping   bool   `json:"is_typing"`
}

// Event represents an incremental update delivered via long-poll.
type Event struct {
	Notify       bool                 `json:"notify,omitempty"`
	notificationClaimed bool
	Seq          uint64               `json:"seq"`
	Type         string               `json:"type"`
	ThreadID     int64                `json:"thread_id,omitempty"`
	FromThreadID int64                `json:"from_thread_id,omitempty"`
	Thread       *Thread              `json:"thread,omitempty"`
	Message  *Message     `json:"message,omitempty"`
	Typing   *TypingEvent `json:"typing,omitempty"`
	Status   *Status              `json:"status,omitempty"`
	Call     *CallEvent           `json:"call,omitempty"`
	Update   *UpdateProgressEvent `json:"update,omitempty"`
}

type msgRange struct {
	MinTimestampMs int64
	MinMessageID   string
	HasMoreBefore  bool
}

type persistedCache struct {
	Contacts        map[int64]string           `json:"contacts,omitempty"`
	Threads         map[int64]*Thread          `json:"threads,omitempty"`
	Messages        map[int64][]*Message       `json:"messages,omitempty"`
	ThreadNicknames map[int64]map[int64]string `json:"thread_nicknames,omitempty"`
	WAThreadMap     map[int64]int64            `json:"wa_thread_map,omitempty"`
}

// Manager owns the messagix client, whatsmeow E2EE client, local cache, and event stream.
type Manager struct {
	downloads map[*progressBody]int
	lastDownloadWake time.Time
	downloadWakePending bool
	store   *store.Store
	waStore *wastore.FileStore
	logger  zerolog.Logger
	logs    *logbuf.RingWriter

	mu             sync.RWMutex
	cli            *messagix.Client
	e2eeCli        *whatsmeow.Client
	e2eeMu         sync.Mutex
	rtcMu          sync.Mutex
	rtcCancel      context.CancelFunc
	rtcSock        *dgw.Socket
	presenceMu         sync.Mutex
	presenceCancel     context.CancelFunc
	presenceLoopCancel context.CancelFunc
	presenceSendMu     sync.Mutex
	presenceReportMu   sync.Mutex
	presenceSock       *dgw.Socket
	presenceStream     *dgw.PersistentStream
	presenceSeq        atomic.Uint64
	rtcWake        chan struct{}
	rtcStream      *dgw.PersistentStream
	rtcSessionID   string
	rtcJoinWaiters map[string]chan *RTCMessage
	activeCall     *activeCallState
	recentCallDurations map[int64]recentCallDuration
	connCtx        context.Context
	connCancel     context.CancelFunc
	loggedIn           bool
	connected          bool
	authBlocked        bool
	pendingSavedState  *store.State
	connectingSaved    bool
	lastNetReconnect   time.Time
	lastForceReconnect time.Time
	lastNetDropAt      time.Time
	lastE2EEKickAt       time.Time
	lastPresenceReportAt time.Time
	e2eeConnected  bool
	e2eeStatus     string
	e2eeResetTried bool
	platform          types.Platform
	nativeSession     *types.NativeSession
	loginDevice       *types.MessengerLoginDevice
	nativeLoginMu     sync.Mutex
	nativeLoginCli    *messagix.Client
	nativeLoginPlat   types.Platform
	nativeLoginCtx    context.Context
	nativeLoginCancel context.CancelCauseFunc
	historyDevice      *securehistory.Device
	historyStatus      string
	pinRestoreMu       sync.Mutex
	pinRestoreInFlight bool
	userID             int64
	userName           string
	userUsername       string
	userEmail          string
	userAvatarPath     string
	userAvatarURL      string
	pendingLoginEmail  string
	lastError          string

	contacts              map[int64]string
	contactsSynced        bool
	contactFetchTried     map[int64]bool
	communityMembersTried map[int64]bool
	communityFoldersTried map[int64]bool
	historyCap            map[int64]int
	historyBrowse         map[int64]msgRange
	historyFetch          map[int64]*historyPage
	contactOnline         map[int64]bool
	contactLastActive  map[int64]int64
	presenceSubscribed map[int64]bool
	contactAvatars     map[int64][]string
	threads            map[int64]*Thread
	threadAvatarURL    map[int64]string
	threadParticipants map[int64][]int64
	threadAdmins       map[int64]map[int64]bool
	threadNicknames    map[int64]map[int64]string
	threadReadMs       map[int64]map[int64]int64
	threadDeliveredMs  map[int64]map[int64]int64
	threadCustomPic    map[int64]bool
	lastCommunityRepair  map[int64]time.Time
	lastUnencRefresh     map[int64]time.Time
	permanentMediaFailed map[string]bool
	lastUIActivity       atomic.Int64
	headlessConsumerSeen atomic.Bool
	presenceVisible      bool
	sendReadReceipts   bool
	avatarLookupsTried map[int64]bool
	avatarInFlight       map[string]bool
	avatarSem            chan struct{}
	avatarBackfillMu     sync.Mutex
	linkPreviewMu        sync.Mutex
	linkPreviewCache     map[string]*linkPreviewData
	linkPreviewInFlight  map[string]bool
	linkPreviewWaiters   map[string][]linkPreviewTarget
	linkPreviewSem       chan struct{}
	waMediaSem           chan struct{}
	waMediaMu            sync.Mutex
	waMediaQueues        map[int64][]*events.FBMessage
	waMediaGen           uint64
	waJournalMu          sync.Mutex // lock order: waJournalMu -> mu -> waMediaMu
	waJournalPaths       map[*events.FBMessage]string // guarded by waMediaMu
	waJournalQueued      map[string]struct{}          // guarded by waMediaMu
	waJournalDone        map[string]struct{}          // guarded by mu
	sessionGen           uint64
	snippetBackfillMu    sync.Mutex
	snippetBackfillTried map[int64]bool
	persistMu            sync.Mutex
	persistStateMu       sync.Mutex
	persistTimerMu       sync.Mutex
	persistTimer         *time.Timer
	lastSavedCookies   map[string]string
	messages           map[int64][]*Message
	msgSeen        map[int64]map[string]struct{}
	ranges         map[int64]*msgRange
	waThreadMap        map[int64]int64
	hybridKeyAttempted map[int64]bool
	historyTried        map[int64]bool
	e2eeCursors         map[int64]int64
	e2eeHasMore         map[int64]bool
	e2eeRecoveryPending map[int64]bool
	historyWaiters      map[int64][]chan struct{}
	polls          map[int64]*pollState
	pollFetchTried map[int64]bool

	events []Event
	seq    uint64
	eventStreamID string
	notify chan struct{}

	updateMu          sync.Mutex
	updateETag        string
	updateCache       *UpdateInfo
	updateDownloading bool
	updateBaseURL     string
	updateDownloadDir string

	cacheStatsMu         sync.Mutex
	cacheStatsDir        string
	cacheStatsBytes      int64
	cacheStatsCount      int
	cacheStatsAt         time.Time
	cacheStatsRefreshing bool

	storiesMu            sync.Mutex
	storiesCache         []StoryBucket
	storiesFetchedAt     time.Time
	storyBuckets         map[string]*storyBucketCache
	storiesPageDocID     string
	storiesPageQueryName string
	storiesPageArgNames  []string
}

// NewManager creates a Manager backed by st.
func NewManager(st *store.Store, logger zerolog.Logger, logs *logbuf.RingWriter) *Manager {
	messagix.MaxConnectBackoff = 6 * time.Second
	return &Manager{
		store:          st,
		waStore:        wastore.New(st.Dir()),
		logger:         logger,
		logs:           logs,
		eventStreamID:  uuid.NewString(),
		contacts:              make(map[int64]string),
		contactFetchTried:     make(map[int64]bool),
		communityMembersTried: make(map[int64]bool),
		communityFoldersTried: make(map[int64]bool),
		historyCap:            make(map[int64]int),
		contactOnline:         make(map[int64]bool),
		contactLastActive:  make(map[int64]int64),
		presenceSubscribed: make(map[int64]bool),
		contactAvatars:     make(map[int64][]string),
		threads:            make(map[int64]*Thread),
		threadAvatarURL:    make(map[int64]string),
		threadParticipants: make(map[int64][]int64),
		threadAdmins:       make(map[int64]map[int64]bool),
		threadNicknames:    make(map[int64]map[int64]string),
		threadReadMs:       make(map[int64]map[int64]int64),
		threadDeliveredMs:  make(map[int64]map[int64]int64),
		threadCustomPic:    make(map[int64]bool),
		lastUnencRefresh:   make(map[int64]time.Time),
		presenceVisible:    true,
		sendReadReceipts:   true,
		avatarLookupsTried: make(map[int64]bool),
		avatarInFlight:       make(map[string]bool),
		avatarSem:            make(chan struct{}, 8),
		linkPreviewCache:     make(map[string]*linkPreviewData),
		linkPreviewInFlight:  make(map[string]bool),
		linkPreviewWaiters:   make(map[string][]linkPreviewTarget),
		linkPreviewSem:       make(chan struct{}, linkPreviewConcurrency),
		waMediaSem:           make(chan struct{}, 3),
		waMediaQueues:        make(map[int64][]*events.FBMessage),
		snippetBackfillTried: make(map[int64]bool),
		lastSavedCookies:   make(map[string]string),
		messages:           make(map[int64][]*Message),
		msgSeen:        make(map[int64]map[string]struct{}),
		ranges:         make(map[int64]*msgRange),
		waThreadMap:        make(map[int64]int64),
		hybridKeyAttempted: make(map[int64]bool),
		historyTried:        make(map[int64]bool),
		e2eeCursors:         make(map[int64]int64),
		e2eeHasMore:         make(map[int64]bool),
		e2eeRecoveryPending: make(map[int64]bool),
		historyWaiters:      make(map[int64][]chan struct{}),
		polls:          make(map[int64]*pollState),
		pollFetchTried: make(map[int64]bool),
		notify:         make(chan struct{}),
		rtcWake:        make(chan struct{}, 1),
	}
}

// LoadSavedSync loads cached messages and saved cookies synchronously before HTTP starts serving.
func (m *Manager) LoadSavedSync() (*store.State, error) {
	m.loadCacheIntoMemory()
	st, err := m.store.Load()
	if err != nil {
		return nil, err
	}
	if st == nil || len(st.Cookies) == 0 {
		return nil, nil
	}
	var hd *securehistory.Device
	if len(st.HistoryDevice) > 0 {
		var parsed securehistory.Device
		if uErr := json.Unmarshal(st.HistoryDevice, &parsed); uErr == nil && parsed.ID != "" {
			hd = &parsed
		}
	}
	var ns *types.NativeSession
	if len(st.NativeSession) > 0 {
		var parsed types.NativeSession
		if uErr := json.Unmarshal(st.NativeSession, &parsed); uErr == nil && parsed.AccessToken != "" {
			ns = &parsed
		}
	}
	var ld *types.MessengerLoginDevice
	if len(st.LoginDevice) > 0 {
		var parsed types.MessengerLoginDevice
		if uErr := json.Unmarshal(st.LoginDevice, &parsed); uErr == nil && parsed.DeviceID != uuid.Nil {
			ld = &parsed
		}
	}
	plat := types.PlatformFromString(st.Platform)
	if !plat.IsValid() {
		plat = types.Facebook
	}
	m.mu.Lock()
	m.loggedIn = true
	m.connected = false
	m.platform = plat
	m.nativeSession = ns
	m.loginDevice = ld
	m.userID = st.UserID
	m.userName = st.UserName
	m.userUsername = st.UserUsername
	m.userEmail = st.UserEmail
	m.historyDevice = hd
	m.lastSavedCookies = maps.Clone(st.Cookies)
	m.pendingSavedState = st
	if hd != nil {
		m.historyStatus = "enrolled"
	}
	m.mu.Unlock()
	return st, nil
}

// NeedsSavedConnect reports whether saved credentials are waiting for an initial network connect.
func (m *Manager) NeedsSavedConnect() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.loggedIn && !m.connected && m.cli == nil && m.pendingSavedState != nil
}

// ConnectSaved establishes the Meta session using previously loaded state.
func (m *Manager) ConnectSaved(ctx context.Context, st *store.State) error {
	if st == nil || len(st.Cookies) == 0 {
		return nil
	}
	m.mu.Lock()
	if m.authBlocked || m.connected || m.connectingSaved {
		m.mu.Unlock()
		return nil
	}
	m.connectingSaved = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.connectingSaved = false
		m.mu.Unlock()
	}()
	plat := types.PlatformFromString(st.Platform)
	if !plat.IsValid() {
		plat = types.Facebook
	}
	m.mu.RLock()
	ns := cloneNativeSession(m.nativeSession)
	ld := cloneLoginDevice(m.loginDevice)
	m.mu.RUnlock()
	if plat.IsMessengerLite() && ns == nil {
		plat = types.Facebook
	}
	err := m.loginWithSession(ctx, plat, st.Cookies, ns, ld, false)
	if err != nil {
		invalid := errors.Is(err, httpclient.ErrTokenInvalidated) ||
			errors.Is(err, httpclient.ErrTokenInvalidatedRedirect) ||
			errors.Is(err, httpclient.ErrUserIDIsZero) ||
			errors.Is(err, httpclient.ErrCheckpointRequired) ||
			errors.Is(err, httpclient.ErrChallengeRequired) ||
			errors.Is(err, httpclient.ErrConsentRequired) ||
			errors.Is(err, httpclient.ErrAccountSuspended)
		m.mu.Lock()
		if invalid {
			m.loggedIn = false
			m.authBlocked = true
			m.pendingSavedState = nil
		} else {
			m.pendingSavedState = st
		}
		userID := m.userID
		userName := m.userName
		histDev := m.historyDevice
		curPlat := m.platform
		curLD := cloneLoginDevice(m.loginDevice)
		m.lastError = err.Error()
		m.mu.Unlock()
		if errors.Is(err, httpclient.ErrTokenInvalidated) || errors.Is(err, httpclient.ErrTokenInvalidatedRedirect) {
			_ = m.persistStateFull(nil, curPlat, nil, curLD, userID, userName, histDev)
		}
		m.publishStatusLockedOut()
	} else {
		m.mu.Lock()
		m.pendingSavedState = nil
		m.mu.Unlock()
		go m.syncCookiesIfChanged()
	}
	return err
}

func (m *Manager) loadCacheIntoMemory() {
	var pc persistedCache
	ok, err := m.store.LoadCache(&pc)
	if err != nil || !ok {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range pc.Contacts {
		m.contacts[k] = v
	}
	for k, v := range pc.WAThreadMap {
		if k > 0 && v > 0 {
			m.waThreadMap[k] = v
		}
	}
	for k, th := range pc.Threads {
		if th != nil {
			m.threads[k] = th
		}
	}
	for tid, nicks := range pc.ThreadNicknames {
		if len(nicks) == 0 {
			continue
		}
		if m.threadNicknames[tid] == nil {
			m.threadNicknames[tid] = make(map[int64]string, len(nicks))
		}
		for cid, nick := range nicks {
			if nick != "" {
				m.threadNicknames[tid][cid] = nick
			}
		}
	}
	for tid, list := range pc.Messages {
		seen := make(map[string]struct{}, len(list))
		seenPolls := make(map[int64]*Message)
		clean := make([]*Message, 0, len(list))
		for _, msg := range list {
			if msg != nil && msg.ID != "" {
				if (tid == MetaAIMessengerID || msg.SenderID == MetaAIMessengerID) && !msg.IsSelf &&
					msg.Text == "" && msg.LinkTitle != "" && msg.LinkURL == "" {
					msg.Text = cleanAIMarkdown(msg.LinkTitle)
					msg.LinkTitle = ""
				}
				if _, dup := seen[msg.ID]; dup {
					continue
				}
				if msg.Kind == "poll" && msg.PollID > 0 {
					if anchor, exists := seenPolls[msg.PollID]; exists {
						if len(msg.PollOptions) >= len(anchor.PollOptions) {
							anchor.PollOptions = msg.PollOptions
							if msg.PollQuestion != "" {
								anchor.PollQuestion = msg.PollQuestion
							}
							if msg.Text != "" {
								anchor.Text = msg.Text
							}
						}
						continue
					}
					seenPolls[msg.PollID] = msg
				}
				seen[msg.ID] = struct{}{}
				clean = append(clean, msg)
			}
		}
		if len(clean) > maxHistoryMessagesPerChat {
			for _, msg := range clean[:len(clean)-maxHistoryMessagesPerChat] {
				delete(seen, msg.ID)
			}
			clean = clean[len(clean)-maxHistoryMessagesPerChat:]
		}
		if len(clean) > maxMessagesPerChat {
			if m.historyCap == nil {
				m.historyCap = make(map[int64]int)
			}
			m.historyCap[tid] = len(clean)
		}
		m.messages[tid] = clean
		m.msgSeen[tid] = seen
	}
}

func (m *Manager) schedulePersistCacheSnapshot() {
	m.persistTimerMu.Lock()
	defer m.persistTimerMu.Unlock()
	if m.persistTimer != nil {
		m.persistTimer.Stop()
	}
	m.persistTimer = time.AfterFunc(6*time.Second, m.persistCacheSnapshot)
}

func (m *Manager) persistCacheSnapshot() {
	m.persistMu.Lock()
	defer m.persistMu.Unlock()

	m.mu.RLock()
	if !m.loggedIn {
		m.mu.RUnlock()
		return
	}
	if m.activeCall != nil {
		m.mu.RUnlock()
		m.schedulePersistCacheSnapshot()
		return
	}
	pc := persistedCache{
		Contacts:        make(map[int64]string, len(m.contacts)),
		Threads:         make(map[int64]*Thread, len(m.threads)),
		Messages:        make(map[int64][]*Message, len(m.messages)),
		ThreadNicknames: make(map[int64]map[int64]string),
	}
	if len(m.waThreadMap) > 0 {
		pc.WAThreadMap = make(map[int64]int64, len(m.waThreadMap))
		for k, v := range m.waThreadMap {
			if k > 0 && v > 0 {
				pc.WAThreadMap[k] = v
			}
		}
	}
	for tid, nicks := range m.threadNicknames {
		if len(nicks) == 0 {
			continue
		}
		cp := make(map[int64]string, len(nicks))
		for cid, nick := range nicks {
			if nick != "" {
				cp[cid] = nick
			}
		}
		if len(cp) > 0 {
			pc.ThreadNicknames[tid] = cp
		}
	}
	for k, v := range m.contacts {
		pc.Contacts[k] = v
	}
	for k, th := range m.threads {
		cp := *th
		pc.Threads[k] = &cp
	}
	for tid, list := range m.messages {
		cpList := make([]*Message, len(list))
		for i, msg := range list {
			cp := cloneMessage(msg)
			cpList[i] = &cp
		}
		pc.Messages[tid] = cpList
	}
	journalDone := make([]string, 0, len(m.waJournalDone))
	for path := range m.waJournalDone {
		journalDone = append(journalDone, path)
	}
	sort.Strings(journalDone) // remove earlier records first; a crash leaves a replayable suffix
	gen := m.sessionGen
	m.mu.RUnlock()

	if SyncTraceEnabled() {
		m.logger.Info().Uint64("session", gen).Int("chats", len(pc.Messages)).Int("journal", len(journalDone)).Msg("[SYNC_TRACE] snapshot start")
	}
	if err := m.store.SaveCache(&pc); err != nil {
		m.logger.Warn().Err(err).Msg("Failed to persist message cache")
		m.schedulePersistCacheSnapshot()
	} else {
		m.mu.Lock()
		if m.sessionGen == gen {
			for _, path := range journalDone {
				if err := os.Remove(path); err == nil || errors.Is(err, os.ErrNotExist) {
					delete(m.waJournalDone, path)
				} else {
					break
				}
			}
		}
		if SyncTraceEnabled() {
			m.logger.Info().Uint64("session", gen).Bool("current", m.sessionGen == gen).
				Int("awaiting_commit", len(m.waJournalDone)).Msg("[SYNC_TRACE] snapshot saved")
		}
		m.mu.Unlock()
	}
	m.syncCookiesIfChanged()
}

// ParseCookieBundle extracts cookies from Cookie-Editor JSON, HTTP Cookie header, or cookies.txt text.
func ParseCookieBundle(raw string) map[string]string {
	out := make(map[string]string)
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return out
	}

	// 1. Cookie-Editor / browser JSON array: [{"name":"xs","value":"..."}, ...]
	if strings.HasPrefix(trimmed, "[") {
		var entries []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		}
		if err := json.Unmarshal([]byte(trimmed), &entries); err == nil {
			for _, e := range entries {
				k := strings.TrimSpace(e.Name)
				v := strings.TrimSpace(e.Value)
				if k != "" && v != "" {
					out[k] = v
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}

	// 2. JSON object: {"xs":"...", "c_user":"...", "datr":"..."}
	if strings.HasPrefix(trimmed, "{") {
		var kv map[string]any
		if err := json.Unmarshal([]byte(trimmed), &kv); err == nil {
			for k, rawVal := range kv {
				if s, ok := rawVal.(string); ok {
					k = strings.TrimSpace(k)
					s = strings.TrimSpace(s)
					if k != "" && s != "" {
						out[k] = s
					}
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}

	// 3. Netscape cookies.txt or line-separated key=value / key\tvalue
	if strings.ContainsAny(trimmed, "\r\n") && !strings.Contains(trimmed, ";") {
		for _, line := range strings.Split(trimmed, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if fields := strings.Split(line, "\t"); len(fields) >= 7 {
				k := strings.TrimSpace(fields[5])
				v := strings.TrimSpace(fields[6])
				if k != "" && v != "" {
					out[k] = v
				}
				continue
			} else if len(fields) == 2 {
				k := strings.TrimSpace(fields[0])
				v := strings.TrimSpace(fields[1])
				if k != "" && v != "" {
					out[k] = v
				}
				continue
			}
			if k, v, ok := strings.Cut(line, "="); ok {
				k = strings.TrimSpace(k)
				v = strings.TrimSpace(v)
				if k != "" && v != "" {
					out[k] = v
				}
			}
		}
		if len(out) > 0 {
			return out
		}
	}

	// 4. HTTP Cookie header / document.cookie: "xs=...; c_user=...; datr=..."
	header := trimmed
	if len(header) >= 7 && strings.EqualFold(header[:7], "cookie:") {
		header = strings.TrimSpace(header[7:])
	}
	for _, part := range strings.Split(header, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if k, v, ok := strings.Cut(part, "="); ok {
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			if k != "" && v != "" {
				out[k] = v
			}
		}
	}
	return out
}

// LoginRaw authenticates using a raw cookie export (JSON array/object, Cookie header, or cookies.txt).
func (m *Manager) LoginRaw(ctx context.Context, raw string) (*Status, error) {
	m.mu.Lock()
	m.authBlocked = false
	m.mu.Unlock()
	parsed := ParseCookieBundle(raw)
	if parsed[string(cookies.FBCookieXS)] == "" ||
		parsed[string(cookies.FBCookieCUser)] == "" ||
		parsed[string(cookies.MetaCookieDatr)] == "" {
		return nil, fmt.Errorf("%w: could not find xs, c_user, and datr in pasted cookies", ErrBadInput)
	}
	if !m.tryExchangeCookiesForNative(ctx, nil, parsed) {
		if err := m.loginWithCookieMap(ctx, parsed, true); err != nil {
			return nil, err
		}
	}
	st := m.Status()
	return &st, nil
}

// Login authenticates with Facebook using xs, c_user, and datr cookies.
func (m *Manager) Login(ctx context.Context, xs, cUser, datr string) (*Status, error) {
	m.mu.Lock()
	m.authBlocked = false
	m.mu.Unlock()
	xs = strings.TrimSpace(xs)
	cUser = strings.TrimSpace(cUser)
	datr = strings.TrimSpace(datr)
	if xs == "" || cUser == "" || datr == "" {
		return nil, fmt.Errorf("%w: xs, c_user, and datr are required", ErrBadInput)
	}
	parsed := map[string]string{
		string(cookies.FBCookieXS):     xs,
		string(cookies.FBCookieCUser):  cUser,
		string(cookies.MetaCookieDatr): datr,
	}
	if !m.tryExchangeCookiesForNative(ctx, nil, parsed) {
		if err := m.loginWithCookieMap(ctx, parsed, true); err != nil {
			return nil, err
		}
	}
	st := m.Status()
	return &st, nil
}

func (m *Manager) loginWithCookieMap(ctx context.Context, rawCookies map[string]string, resetCache bool) error {
	return m.loginWithSession(ctx, types.Facebook, rawCookies, nil, m.loadKnownLoginDevice(), resetCache)
}

func (m *Manager) loginWithSession(
	ctx context.Context,
	plat types.Platform,
	rawCookies map[string]string,
	nativeSession *types.NativeSession,
	loginDevice *types.MessengerLoginDevice,
	resetCache bool,
) error {
	if !plat.IsValid() {
		plat = types.Facebook
	}
	if plat.IsMessengerLite() && nativeSession == nil {
		plat = types.Facebook
	}
	c := &cookies.Cookies{Platform: plat}
	cookieMap := make(map[cookies.MetaCookieName]string, len(rawCookies))
	for k, v := range rawCookies {
		if strings.TrimSpace(v) != "" {
			cookieMap[cookies.MetaCookieName(k)] = strings.TrimSpace(v)
		}
	}
	c.UpdateValues(cookieMap)
	if missing := c.GetMissingCookieNames(); len(missing) > 0 {
		return fmt.Errorf("%w: missing required cookies %v", ErrBadInput, missing)
	}

	m.disconnectCurrent()

	cli := messagix.NewClient(c, m.logger.With().Str("component", "messagix").Logger(), &messagix.Config{})
	cli.SetEventHandler(func(eventCtx context.Context, evt any) {
		m.handleEvent(eventCtx, cli, evt)
	})
	if loginDevice != nil && loginDevice.USDID != "" && cli.GetHTTP() != nil {
		cli.GetHTTP().USDID = loginDevice.USDID
	}
	if cli.MessengerLite != nil {
		if loginDevice != nil {
			cli.MessengerLite.SetLoginDevice(loginDevice)
		}
		if nativeSession != nil {
			cli.MessengerLite.SetNativeSession(nativeSession)
		}
	}

	user, initialTable, err := cli.LoadMessagesPage(ctx)
	if err != nil {
		m.mu.Lock()
		m.lastError = err.Error()
		m.mu.Unlock()
		return fmt.Errorf("load messages page: %w", err)
	}

	userID := user.GetFBID()
	userName := user.GetName()

	persisted := make(map[string]string)
	for k, v := range cli.GetCookies().GetAll() {
		persisted[string(k)] = v
	}

	m.mu.Lock()
	if resetCache && m.userID != 0 && m.userID != userID {
		m.historyDevice = nil
		m.historyStatus = ""
		m.userAvatarPath = ""
		m.userAvatarURL = ""
		m.userUsername = ""
		m.userEmail = ""
	}
	if m.pendingLoginEmail != "" {
		m.userEmail = m.pendingLoginEmail
		m.pendingLoginEmail = ""
	}
	histDev := m.historyDevice
	m.mu.Unlock()

	if err := m.persistStateFull(persisted, plat, nativeSession, loginDevice, userID, userName, histDev); err != nil {
		m.logger.Warn().Err(err).Msg("Failed to persist session state")
	}

	connCtx, cancel := context.WithCancel(context.Background())

	m.mu.Lock()
	m.cli = cli
	m.connCtx = connCtx
	m.connCancel = cancel
	m.loggedIn = true
	m.connected = false
	m.e2eeConnected = false
	m.e2eeResetTried = false
	m.platform = plat
	m.nativeSession = cloneNativeSession(nativeSession)
	if loginDevice != nil {
		m.loginDevice = cloneLoginDevice(loginDevice)
	}
	m.userID = userID
	m.userName = userName
	m.lastError = ""
	if resetCache {
		m.contacts = make(map[int64]string)
		m.contactsSynced = false
		m.contactOnline = make(map[int64]bool)
		m.contactLastActive = make(map[int64]int64)
		m.presenceSubscribed = make(map[int64]bool)
		m.contactAvatars = make(map[int64][]string)
		m.threads = make(map[int64]*Thread)
		m.threadAvatarURL = make(map[int64]string)
		m.threadParticipants = make(map[int64][]int64)
		m.threadAdmins = make(map[int64]map[int64]bool)
		m.threadNicknames = make(map[int64]map[int64]string)
		m.threadReadMs = make(map[int64]map[int64]int64)
		m.threadDeliveredMs = make(map[int64]map[int64]int64)
		m.threadCustomPic = make(map[int64]bool)
		m.avatarLookupsTried = make(map[int64]bool)
		m.communityFoldersTried = make(map[int64]bool)
		m.avatarInFlight = make(map[string]bool)
		m.messages = make(map[int64][]*Message)
		m.msgSeen = make(map[int64]map[string]struct{})
		m.ranges = make(map[int64]*msgRange)
		m.historyCap = make(map[int64]int)
		m.historyBrowse = nil
		m.historyFetch = nil
		m.waThreadMap = make(map[int64]int64)
		m.hybridKeyAttempted = make(map[int64]bool)
		m.historyTried = make(map[int64]bool)
		m.e2eeCursors = make(map[int64]int64)
		m.e2eeHasMore = make(map[int64]bool)
		m.e2eeRecoveryPending = make(map[int64]bool)
	}
	if initialTable != nil {
		m.ingestTableLocked(initialTable, true)
	}
	m.mu.Unlock()
	if resetCache {
		m.resetLinkPreviews()
	}

	m.publishStatusLockedOut()
	m.schedulePersistCacheSnapshot()
	go m.connectE2EE()
	go m.connectRPSignaling()

	if err := cli.Connect(connCtx); err != nil {
		cancel()
		m.disconnectCurrent()
		m.mu.Lock()
		m.lastError = err.Error()
		m.mu.Unlock()
		return fmt.Errorf("connect socket: %w", err)
	}

	m.publishStatusLockedOut()
	return nil
}

func normalizeCommunityFolderKey(k int64) int64 {
	if k < 0 {
		k = -k
	}
	if k < 1000 {
		return 0
	}
	return k
}

func (m *Manager) resolveCommunityFolders() {
	m.mu.Lock()
	cli := m.cli
	if cli == nil || !m.loggedIn || !m.connected {
		m.mu.Unlock()
		return
	}
	seen := make(map[int64]bool)
	var pending []int64
	for _, th := range m.threads {
		if th == nil || th.ParentThreadKey <= 0 {
			continue
		}
		pk := th.ParentThreadKey
		if seen[pk] || m.communityFoldersTried[pk] {
			continue
		}
		parent := m.threads[pk]
		hasName := parent != nil && strings.TrimSpace(parent.Name) != "" && !strings.HasPrefix(parent.Name, "Thread ")
		hasAv := parent != nil && (parent.AvatarPath != "" || m.threadAvatarURL[pk] != "")
		if hasName && hasAv {
			continue
		}
		seen[pk] = true
		m.communityFoldersTried[pk] = true
		pending = append(pending, pk)
	}
	m.mu.Unlock()

	if len(pending) == 0 {
		return
	}

	updatedAny := false
	for _, pk := range pending {
		taskSucceeded := false
		for _, tryKey := range []int64{-pk, pk} {
			m.mu.RLock()
			parent := m.threads[pk]
			hasName := parent != nil && strings.TrimSpace(parent.Name) != "" && !strings.HasPrefix(parent.Name, "Thread ")
			hasAv := parent != nil && (parent.AvatarPath != "" || m.threadAvatarURL[pk] != "")
			m.mu.RUnlock()
			if hasName && hasAv {
				break
			}
			reqCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			resp, err := cli.ExecuteTasks(reqCtx, &socket.FetchAdditionalThreadData{ThreadKey: tryKey})
			cancel()
			if err == nil {
				taskSucceeded = true
				if resp != nil {
					m.mu.Lock()
					m.ingestTableLocked(resp, false)
					m.mu.Unlock()
				}
			}
		}

		var name string
		var hasAvatar bool
		found := false
		m.mu.Lock()
		if !taskSucceeded {
			delete(m.communityFoldersTried, pk)
		}
		if p := m.threads[pk]; p != nil {
			hasName := strings.TrimSpace(p.Name) != "" && !strings.HasPrefix(p.Name, "Thread ")
			hasAvatar = p.AvatarPath != "" || m.threadAvatarURL[pk] != ""
			if hasName || hasAvatar {
				found = true
				if hasName {
					name = p.Name
				}
				if p.ThreadType == 0 {
					p.ThreadType = int64(table.COMMUNITY_FOLDER)
				}
				cp := *p
				m.pushEventLocked(Event{Type: "thread_update", ThreadID: p.ID, Thread: &cp})
				updatedAny = true
			}
		}
		m.mu.Unlock()

		m.logger.Info().Int64("community_id", pk).Bool("found", found).Bool("has_avatar", hasAvatar).Str("name", name).Msg("Resolved community folder")
	}
	if updatedAny {
		m.schedulePersistCacheSnapshot()
	}
}

// Logout disconnects both clients and clears saved credentials, E2EE device, and cache.
func (m *Manager) Logout() error {
	return m.logout(true)
}

func (m *Manager) logout(clearJournal bool) error {
	m.disconnectCurrent()
	m.mu.Lock()
	uid := m.userID
	m.loggedIn = false
	m.connected = false
	m.pendingSavedState = nil
	m.e2eeConnected = false
	m.platform = types.Unset
	m.nativeSession = nil
	m.historyDevice = nil
	m.historyStatus = ""
	m.userID = 0
	m.userName = ""
	m.userUsername = ""
	m.userEmail = ""
	m.userAvatarPath = ""
	m.userAvatarURL = ""
	m.pendingLoginEmail = ""
	m.lastError = ""
	m.contacts = make(map[int64]string)
	m.contactsSynced = false
	m.contactFetchTried = make(map[int64]bool)
	m.communityMembersTried = make(map[int64]bool)
	m.communityFoldersTried = make(map[int64]bool)
	m.contactOnline = make(map[int64]bool)
	m.contactLastActive = make(map[int64]int64)
	m.presenceSubscribed = make(map[int64]bool)
	m.contactAvatars = make(map[int64][]string)
	m.threads = make(map[int64]*Thread)
	m.threadAvatarURL = make(map[int64]string)
	m.threadParticipants = make(map[int64][]int64)
	m.threadAdmins = make(map[int64]map[int64]bool)
	m.threadNicknames = make(map[int64]map[int64]string)
	m.threadReadMs = make(map[int64]map[int64]int64)
	m.threadDeliveredMs = make(map[int64]map[int64]int64)
	m.threadCustomPic = make(map[int64]bool)
	m.presenceVisible = true
	m.avatarLookupsTried = make(map[int64]bool)
	m.avatarInFlight = make(map[string]bool)
	m.snippetBackfillTried = make(map[int64]bool)
	m.lastSavedCookies = make(map[string]string)
	m.messages = make(map[int64][]*Message)
	m.msgSeen = make(map[int64]map[string]struct{})
	m.ranges = make(map[int64]*msgRange)
	m.historyCap = make(map[int64]int)
	m.historyBrowse = nil
	m.historyFetch = nil
	m.waThreadMap = make(map[int64]int64)
	m.hybridKeyAttempted = make(map[int64]bool)
	m.historyTried = make(map[int64]bool)
	m.e2eeCursors = make(map[int64]int64)
	m.e2eeHasMore = make(map[int64]bool)
	m.e2eeRecoveryPending = make(map[int64]bool)
	m.polls = make(map[int64]*pollState)
	m.pollFetchTried = make(map[int64]bool)
	m.recentCallDurations = nil
	m.historyWaiters = make(map[int64][]chan struct{})
	m.events = nil
	m.mu.Unlock()
	m.resetLinkPreviews()
	m.publishStatusLockedOut()
	m.persistTimerMu.Lock()
	if m.persistTimer != nil {
		m.persistTimer.Stop()
		m.persistTimer = nil
	}
	m.persistTimerMu.Unlock()
	m.persistMu.Lock()
	defer m.persistMu.Unlock()
	_ = os.RemoveAll(m.mediaDir())
	m.e2eeMu.Lock()
	_ = m.waStore.Clear()
	m.e2eeMu.Unlock()
	if clearJournal && uid > 0 {
		m.waJournalMu.Lock()
		_ = os.RemoveAll(m.waJournalDir(uid))
		m.waJournalMu.Unlock()
	}
	m.persistStateMu.Lock()
	clearErr := m.store.Clear()
	m.persistStateMu.Unlock()
	return clearErr
}

// ListAccounts returns all saved account profile summaries (both Native and Cookie logins).
func (m *Manager) ListAccounts() []store.AccountSummary {
	list, err := m.store.ListProfiles()
	if err != nil || list == nil {
		return []store.AccountSummary{}
	}
	return list
}

// DeleteAccount removes a saved account profile snapshot from disk.
func (m *Manager) DeleteAccount(userID int64) error {
	m.mu.RLock()
	active := m.loggedIn && m.userID == userID
	m.mu.RUnlock()
	if userID > 0 && !active {
		m.waJournalMu.Lock()
		_ = os.RemoveAll(m.waJournalDir(userID))
		m.waJournalMu.Unlock()
	}
	return m.store.DeleteProfile(userID)
}

// SwitchAccount switches the active session to a saved account profile (Native or Cookie).
func (m *Manager) SwitchAccount(ctx context.Context, userID int64) (*Status, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("%w: invalid user_id", ErrBadInput)
	}
	saved, err := m.store.LoadProfile(userID)
	if err != nil {
		return nil, err
	}
	if saved == nil || len(saved.Cookies) == 0 {
		return nil, fmt.Errorf("%w: saved account not found", ErrBadInput)
	}

	var ns *types.NativeSession
	if len(saved.NativeSession) > 0 {
		var tmp types.NativeSession
		if err := json.Unmarshal(saved.NativeSession, &tmp); err == nil {
			ns = &tmp
		}
	}
	var ld *types.MessengerLoginDevice
	if len(saved.LoginDevice) > 0 {
		var tmp types.MessengerLoginDevice
		if err := json.Unmarshal(saved.LoginDevice, &tmp); err == nil && tmp.DeviceID != uuid.Nil {
			ld = &tmp
		}
	}
	var histDev *securehistory.Device
	if len(saved.HistoryDevice) > 0 {
		var tmp securehistory.Device
		if err := json.Unmarshal(saved.HistoryDevice, &tmp); err == nil {
			histDev = &tmp
		}
	}
	plat := types.PlatformFromString(saved.Platform)
	if !plat.IsValid() {
		plat = types.Facebook
	}

	_ = m.logout(false)

	m.mu.Lock()
	m.authBlocked = false
	m.historyDevice = histDev
	m.userUsername = saved.UserUsername
	m.userEmail = saved.UserEmail
	m.mu.Unlock()

	if err := m.loginWithSession(ctx, plat, saved.Cookies, ns, ld, false); err != nil {
		return nil, err
	}
	st := m.Status()
	return &st, nil
}

// Close shuts down active connections cleanly while preserving persisted state.
func (m *Manager) Close() {
	m.persistTimerMu.Lock()
	if m.persistTimer != nil {
		m.persistTimer.Stop()
		m.persistTimer = nil
	}
	m.persistTimerMu.Unlock()
	m.persistCacheSnapshot()
	m.syncCookiesIfChanged()
	if m.waStore != nil {
		_ = m.waStore.Flush()
	}
	m.mu.Lock()
	nativeCancel := m.nativeLoginCancel
	m.nativeLoginCtx = nil
	m.nativeLoginCancel = nil
	m.mu.Unlock()
	if nativeCancel != nil {
		nativeCancel(errors.New("daemon shutting down"))
	}
	m.disconnectCurrent()
}

func (m *Manager) disconnectCurrent() {
	m.mu.Lock()
	cli := m.cli
	e2ee := m.e2eeCli
	rtcCancel := m.rtcCancel
	rtcSock := m.rtcSock
	presenceCancel := m.presenceCancel
	presenceLoopCancel := m.presenceLoopCancel
	presenceSock := m.presenceSock
	activeCall := m.activeCall
	cancel := m.connCancel
	m.cli = nil
	m.e2eeCli = nil
	m.rtcCancel = nil
	m.rtcSock = nil
	m.rtcStream = nil
	m.presenceCancel = nil
	m.presenceLoopCancel = nil
	m.presenceSock = nil
	m.presenceStream = nil
	m.rtcSessionID = ""
	m.rtcJoinWaiters = nil
	m.activeCall = nil
	m.connCtx = nil
	m.connCancel = nil
	m.connected = false
	m.e2eeConnected = false
	m.e2eeStatus = ""
	m.sessionGen++
	m.lastCommunityRepair = nil
	m.permanentMediaFailed = nil
	m.downloads = nil
	m.downloadWakePending = false
	m.lastDownloadWake = time.Time{}
	m.historyBrowse = nil
	m.historyFetch = nil
	m.waJournalDone = nil
	m.waMediaMu.Lock()
	m.waMediaGen++
	m.waMediaQueues = make(map[int64][]*events.FBMessage)
	m.waJournalPaths = nil
	m.waJournalQueued = nil
	m.waMediaMu.Unlock()
	m.resetStoriesCache()
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if activeCall != nil {
		activeCall.closeDone()
		if activeCall.pc != nil {
			_ = activeCall.pc.Close()
		}
	}
	if rtcCancel != nil {
		rtcCancel()
	}
	if rtcSock != nil {
		rtcSock.Disconnect()
	}
	if presenceLoopCancel != nil {
		presenceLoopCancel()
	}
	if presenceCancel != nil {
		presenceCancel()
	}
	if presenceSock != nil {
		presenceSock.Disconnect()
	}
	if e2ee != nil {
		e2ee.Disconnect()
	}
	if cli != nil {
		cli.Disconnect()
	}
}

// Status returns a snapshot of the daemon status.
func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	uid := ""
	if m.userID != 0 {
		uid = strconv.FormatInt(m.userID, 10)
	}
	var activeCall *CallEvent
	if m.activeCall != nil {
		cp := m.activeCall.info
		activeCall = &cp
	}
	return Status{
		OK:              true,
		LoggedIn:        m.loggedIn,
		Connected:       m.connected,
		E2EEConnected:   m.e2eeConnected,
		E2EEStatus:      m.e2eeStatus,
		HistoryEnrolled: m.historyDevice != nil && m.historyDevice.ID != "",
		HistoryStatus:   m.historyStatus,
		UserID:          uid,
		Name:            m.userName,
		Username:        m.userUsername,
		Email:           m.userEmail,
		AvatarPath:      m.userAvatarPath,
		LastError:       m.lastError,
		ActiveCall:      activeCall,
	}
}

func (m *Manager) tripAuthCircuitBreaker(reason string, source *messagix.Client) {
	if !m.lockForLightspeedEvent(source) {
		return
	}
	m.authBlocked = true
	m.loggedIn = false
	m.connected = false
	m.pendingSavedState = nil
	if reason != "" {
		m.lastError = reason
	}
	m.mu.Unlock()
	m.disconnectCurrent()
	m.publishStatusLockedOut()
}

func (m *Manager) signalRTCWake() {
	if m == nil || m.rtcWake == nil {
		return
	}
	select {
	case m.rtcWake <- struct{}{}:
	default:
	}
}

func (m *Manager) kickRPSignaling() {
	m.signalRTCWake()
	m.mu.RLock()
	rtcSock := m.rtcSock
	m.mu.RUnlock()
	if rtcSock != nil {
		rtcSock.ForceReconnect()
	}
}

// ForceReconnect wakes any sleeping reconnect backoff and restarts disconnected sockets.
func (m *Manager) ForceReconnect() {
	m.mu.Lock()
	if m.authBlocked || !m.loggedIn || m.connected || m.connectingSaved {
		shouldReport := !m.authBlocked && m.loggedIn && m.connected
		m.mu.Unlock()
		if shouldReport {
			go m.reportPresenceIfVisible()
		}
		return
	}
	if time.Since(m.lastForceReconnect) < 15*time.Second {
		m.mu.Unlock()
		return
	}
	m.lastForceReconnect = time.Now()
	e2eeConnected := m.e2eeConnected
	e2eeStatus := m.e2eeStatus
	cli := m.cli
	rtcSock := m.rtcSock
	rtcStreamNil := m.rtcStream == nil
	pending := m.pendingSavedState
	connecting := m.connectingSaved
	m.mu.Unlock()

	if cli == nil {
		if pending != nil && !connecting {
			go func(saved *store.State) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				if err := m.ConnectSaved(ctx, saved); err != nil {
					m.logger.Warn().Err(err).Msg("Retry connecting saved session failed")
				}
			}(pending)
		}
		return
	}
	cli.ForceReconnect()
	if rtcStreamNil {
		m.signalRTCWake()
		if rtcSock != nil {
			rtcSock.ForceReconnect()
		}
	}
	if !e2eeConnected && e2eeStatus != "reconnecting" && e2eeStatus != "connecting" && e2eeStatus != "registering" {
		go m.ReconnectE2EE()
	}
}

// ForceReconnectAll tears down and restarts all sockets immediately on network changes (debounced).
func (m *Manager) ForceReconnectAll() {
	m.mu.Lock()
	if m.authBlocked || !m.loggedIn || m.connectingSaved {
		m.mu.Unlock()
		return
	}
	if time.Since(m.lastNetReconnect) < 15*time.Second {
		m.mu.Unlock()
		return
	}
	m.lastNetReconnect = time.Now()
	e2eeStatus := m.e2eeStatus
	cli := m.cli
	rtcSock := m.rtcSock
	presenceSock := m.presenceSock
	pending := m.pendingSavedState
	connecting := m.connectingSaved
	m.mu.Unlock()

	m.logger.Info().Msg("Network change: forcing reconnect")
	if cli == nil {
		if pending != nil && !connecting {
			go func(saved *store.State) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				if err := m.ConnectSaved(ctx, saved); err != nil {
					m.logger.Warn().Err(err).Msg("Network reconnect saved session failed")
				}
			}(pending)
		}
		return
	}
	cli.ForceReconnect()
	m.signalRTCWake()
	if rtcSock != nil {
		rtcSock.ForceReconnect()
	}
	if presenceSock != nil {
		presenceSock.ForceReconnect()
	}
	if e2eeStatus != "reconnecting" && e2eeStatus != "connecting" && e2eeStatus != "registering" {
		go m.ReconnectE2EE()
	}
}

func isNetworkDropError(errStr string) bool {
	if errStr == "" {
		return false
	}
	low := strings.ToLower(errStr)
	if strings.Contains(low, "drain frame") {
		return false
	}
	for _, needle := range []string{
		"connection abort",
		"pong timeout",
		"i/o timeout",
		"broken pipe",
		"reset by peer",
		"network is unreachable",
		"no route to host",
	} {
		if strings.Contains(low, needle) {
			return true
		}
	}
	return false
}

// Threads returns cached threads sorted by LastActivityMs descending.
func (m *Manager) Threads() ([]Thread, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.loggedIn {
		return nil, ErrNotLoggedIn
	}
	return m.sortedThreadsLocked(), nil
}

func (m *Manager) resolvePeerNicknameLocked(th *Thread) string {
	if th == nil {
		return ""
	}
	tt := th.ThreadType
	if tt != 0 && tt != 1 && tt != 7 && tt != 10 && tt != 13 && tt != 15 {
		return ""
	}
	nicks := m.threadNicknames[th.ID]
	if len(nicks) == 0 {
		return ""
	}
	if n := strings.TrimSpace(nicks[th.ID]); n != "" {
		return n
	}
	for cid, n := range nicks {
		if cid != m.userID {
			if clean := strings.TrimSpace(n); clean != "" {
				return clean
			}
		}
	}
	return ""
}

func (m *Manager) sortedThreadsLocked() []Thread {
	out := make([]Thread, 0, len(m.threads))
	for _, th := range m.threads {
		cp := *th
		cp.PeerNickname = m.resolvePeerNicknameLocked(th)
		if strings.TrimSpace(cp.Snippet) == "" {
			cp.Snippet = m.latestMessageSnippetLocked(th.ID)
		}
		if msgs := m.messages[th.ID]; len(msgs) > 0 {
			if last := msgs[len(msgs)-1]; last != nil && last.TimestampMs >= cp.LastActivityMs {
				cp.LastMessageIsSelf = last.IsSelf
			}
		}
		cp.Snippet = m.threadPreviewLocked(&cp)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastActivityMs != out[j].LastActivityMs {
			return out[i].LastActivityMs > out[j].LastActivityMs
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// LoadMoreThreads fetches an older page of inbox threads from Meta.
func (m *Manager) LoadMoreThreads(ctx context.Context) ([]Thread, error) {
	m.mu.RLock()
	if !m.loggedIn || m.cli == nil {
		m.mu.RUnlock()
		return nil, ErrNotLoggedIn
	}
	cli := m.cli
	m.mu.RUnlock()

	_, tbl, err := cli.FetchMoreThreads(ctx, 1)
	if err != nil {
		return nil, fmt.Errorf("fetch more threads: %w", err)
	}
	if tbl != nil {
		m.mu.Lock()
		m.ingestTableLocked(tbl, false)
		m.mu.Unlock()
		m.schedulePersistCacheSnapshot()
		go m.backfillMissingAvatars(false)
	}
	return m.Threads()
}

func hasMediaPlaceholders(msgs []*Message) bool {
	for _, msg := range msgs {
		if msg != nil && isMediaPlaceholder(msg.Text) {
			return true
		}
	}
	return false
}

// Messages returns cached messages for threadID, fetching an initial page if empty.
func (m *Manager) Messages(ctx context.Context, threadID int64) ([]Message, bool, error) {
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return nil, false, ErrNotLoggedIn
	}
	th, exists := m.threads[threadID]
	if th != nil {
		cp := *th
		th = &cp
	}
	cachedCount := len(m.messages[threadID])
	placeholder := hasMediaPlaceholders(m.messages[threadID])
	delete(m.historyBrowse, threadID)
	if page := m.historyFetch[threadID]; page != nil {
		page.detached = true
	}
	if th != nil && th.Encrypted && cachedCount > 0 {
		if cursor := m.e2eeCursors[threadID]; cursor > 0 && cursor < m.messages[threadID][0].TimestampMs {
			delete(m.e2eeCursors, threadID)
			delete(m.e2eeHasMore, threadID)
		}
	}
	tried := m.historyTried[threadID]
	connected := m.connected
	var rng *msgRange
	if r := m.ranges[threadID]; r != nil {
		cp := *r
		rng = &cp
	}
	histDev := m.historyDevice
	e2eeMore, e2eeSeen := m.e2eeHasMore[threadID]
	m.mu.Unlock()

	if !exists && cachedCount == 0 {
		m.mu.RLock()
		contactName := m.contacts[threadID]
		m.mu.RUnlock()
		tt := table.ONE_TO_ONE
		if threadID == MetaAIMessengerID {
			if contactName == "" {
				contactName = "Meta AI"
			}
			tt = table.AI_BOT
		}
		if contactName == "" {
			return nil, false, ErrThreadNotFound
		}
		m.mu.Lock()
		if m.threads[threadID] == nil {
			m.upsertThreadLocked(threadID, contactName, "", 0, 0, false, tt, nil, false)
			th = m.threads[threadID]
		}
		m.mu.Unlock()
	}
	m.subscribePresenceForThread(threadID)
	m.resolveUnknownSenders(threadID)
	m.enrichThreadLinkPreviews(threadID)

	isEncrypted := th != nil && th.Encrypted
	if !tried && connected {
		if isEncrypted && histDev != nil && histDev.ID != "" {
			if cachedCount == 0 || placeholder {
				return m.loadEncryptedHistory(ctx, threadID, th, cachedCount > 0)
			}
			// Non-blocking check for any messages missed offline/during disconnect or failed retries.
			m.mu.Lock()
			m.historyTried[threadID] = true
			m.mu.Unlock()
			go m.refreshEncryptedLatest(threadID)
		} else if !isEncrypted && (cachedCount == 0 || (threadID == MetaAIMessengerID && rng == nil)) {
			return m.LoadHistory(ctx, threadID)
		} else if !isEncrypted && cachedCount > 0 {
			go m.refreshUnencryptedLatest(threadID)
		}
	} else if !isEncrypted && connected && cachedCount > 0 {
		go m.refreshUnencryptedLatest(threadID)
	}

	hasMore := false
	if isEncrypted {
		if histDev != nil && histDev.ID != "" {
			hasMore = !e2eeSeen || e2eeMore
		}
	} else if rng == nil || rng.HasMoreBefore {
		hasMore = true
	}
	return m.copyMessages(threadID), hasMore, nil
}

// LoadHistory fetches an older page of messages for threadID from Meta.
func (m *Manager) LoadHistory(ctx context.Context, threadID int64) (traceRows []Message, traceMore bool, traceErr error) {
	if SyncTraceEnabled() {
		finish := m.traceHistory("history", threadID)
		defer func() { finish(traceRows, traceMore, traceErr) }()
	}
	m.mu.Lock()
	if !m.loggedIn || m.cli == nil {
		m.mu.Unlock()
		return nil, false, ErrNotLoggedIn
	}
	th := m.threads[threadID]
	if th != nil && th.Encrypted {
		m.mu.Unlock()
		return m.loadEncryptedHistory(ctx, threadID, th, false)
	}
	cli := m.cli
	gen, uid := m.sessionGen, m.userID
	connected := m.connected
	rng := m.ranges[threadID]
	var refTS int64
	var refID string
	if browse, ok := m.historyBrowse[threadID]; ok {
		if !browse.HasMoreBefore {
			rows := m.historyResultLocked(threadID, nil)
			m.mu.Unlock()
			return rows, false, nil
		}
		refTS, refID = browse.MinTimestampMs, browse.MinMessageID
	} else if rng != nil {
		refTS = rng.MinTimestampMs
		refID = rng.MinMessageID
	} else if threadID == MetaAIMessengerID {
		refTS = time.Now().UnixMilli()
	} else if msgs := m.messages[threadID]; len(msgs) > 0 {
		refTS = msgs[0].TimestampMs
		refID = msgs[0].ID
	} else {
		refTS = time.Now().UnixMilli()
	}
	if m.historyCap == nil {
		m.historyCap = make(map[int64]int)
	}
	nextCap := len(m.messages[threadID]) + 200
	if nextCap < maxMessagesPerChat+200 {
		nextCap = maxMessagesPerChat + 200
	}
	if nextCap > maxHistoryMessagesPerChat {
		nextCap = maxHistoryMessagesPerChat
	}
	if nextCap > m.historyCap[threadID] {
		m.historyCap[threadID] = nextCap
	}
	if !connected {
		m.mu.Unlock()
		return nil, false, ErrNotConnected
	}
	if m.historyFetch == nil {
		m.historyFetch = make(map[int64]*historyPage)
	}
	if m.historyFetch[threadID] != nil {
		m.mu.Unlock()
		return nil, true, fmt.Errorf("history fetch already in progress")
	}
	page := &historyPage{before: refTS, beforeID: refID, items: make(map[string]Message), hasMore: true}
	m.historyFetch[threadID] = page
	m.historyTried[threadID] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		if m.historyFetch[threadID] == page {
			delete(m.historyFetch, threadID)
		}
		m.mu.Unlock()
	}()

	waitCh := m.registerHistoryWaiter(threadID)
	defer m.unregisterHistoryWaiter(threadID, waitCh)

	fetchCtx, cancel := context.WithTimeout(ctx, fetchMessagesWait)
	defer cancel()
	var task socket.Task = &socket.FetchMessagesTask{
		ThreadKey:            threadID,
		Direction:            0,
		ReferenceTimestampMs: refTS,
		ReferenceMessageId:   refID,
		SyncGroup:            1,
		Cursor:               cli.GetCursor(1),
	}
	if refID == "" {
		task = &socket.CreateThreadTask{ThreadFBID: threadID, SyncGroup: 1}
	}
	tbl, err := cli.ExecuteTasks(fetchCtx, task)
	if err != nil {
		m.logger.Debug().Err(err).Int64("thread_id", threadID).Msg("FetchMessagesTask failed")
		return nil, false, err
	}

	gotData := false
	if tbl != nil && (len(tbl.LSUpsertMessage) > 0 || len(tbl.LSInsertMessage) > 0 || len(tbl.LSDeleteThenInsertMessage) > 0 || len(tbl.LSInsertNewMessageRange) > 0 || len(tbl.LSUpdateExistingMessageRange) > 0 || len(tbl.LSDeleteThenInsertThread) > 0) {
		m.mu.Lock()
		if m.sessionGen != gen || m.userID != uid || m.cli != cli || !m.loggedIn {
			m.mu.Unlock()
			return nil, false, ErrNotConnected
		}
		m.ingestTableLocked(tbl, false)
		m.mu.Unlock()
		gotData = true
	}

	if !gotData {
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
	waitLoop:
		for {
			m.mu.Lock()
			ready := len(page.items) > 0 || page.next.MinTimestampMs != 0
			m.mu.Unlock()
			if ready {
				break
			}
			select {
			case <-waitCh:
			case <-timer.C:
				break waitLoop
			case <-ctx.Done():
				break waitLoop
			}
		}
	}

	m.schedulePersistCacheSnapshot()

	m.mu.Lock()
	if m.sessionGen != gen || m.userID != uid || m.cli != cli || !m.loggedIn {
		m.mu.Unlock()
		return nil, false, ErrNotConnected
	}
	if !gotData && len(page.items) == 0 && page.next.MinTimestampMs == 0 {
		m.mu.Unlock()
		return nil, true, context.DeadlineExceeded
	}
	result, hasMore := m.finishHistoryPageLocked(threadID, page)
	m.mu.Unlock()
	m.resolveUnknownSenders(threadID)
	return result, hasMore, nil
}

func (m *Manager) persistState(cookiesMap map[string]string, userID int64, userName string, dev *securehistory.Device) error {
	m.mu.RLock()
	plat := m.platform
	ns := cloneNativeSession(m.nativeSession)
	ld := cloneLoginDevice(m.loginDevice)
	m.mu.RUnlock()
	return m.persistStateFull(cookiesMap, plat, ns, ld, userID, userName, dev)
}

func (m *Manager) persistStateFull(
	cookiesMap map[string]string,
	plat types.Platform,
	ns *types.NativeSession,
	ld *types.MessengerLoginDevice,
	userID int64,
	userName string,
	dev *securehistory.Device,
) error {
	return m.persistStateFullChecked(0, false, cookiesMap, plat, ns, ld, userID, userName, dev)
}

func (m *Manager) persistStateFullChecked(
	expectedGen uint64,
	requireActive bool,
	cookiesMap map[string]string,
	plat types.Platform,
	ns *types.NativeSession,
	ld *types.MessengerLoginDevice,
	userID int64,
	userName string,
	dev *securehistory.Device,
) error {
	m.persistStateMu.Lock()
	defer m.persistStateMu.Unlock()

	if requireActive {
		m.mu.RLock()
		stillActive := m.loggedIn && m.sessionGen == expectedGen
		m.mu.RUnlock()
		if !stillActive {
			return nil
		}
	}

	var rawDev, rawNS, rawLD json.RawMessage
	if dev != nil && dev.ID != "" {
		b, err := json.Marshal(dev)
		if err != nil {
			return fmt.Errorf("marshal history device: %w", err)
		}
		rawDev = b
	}
	if ns != nil && ns.AccessToken != "" {
		if b, err := json.Marshal(ns); err == nil {
			rawNS = b
		}
	}
	if ld != nil && ld.DeviceID != uuid.Nil {
		if b, err := json.Marshal(ld); err == nil {
			rawLD = b
		}
	}
	var platStr string
	if plat.IsValid() {
		platStr = plat.String()
	}
	m.mu.RLock()
	userUsername := m.userUsername
	userEmail := m.userEmail
	m.mu.RUnlock()
	if err := m.store.Save(&store.State{
		Cookies:       cookiesMap,
		Platform:      platStr,
		NativeSession: rawNS,
		LoginDevice:   rawLD,
		UserID:        userID,
		UserName:      userName,
		UserUsername:  userUsername,
		UserEmail:     userEmail,
		HistoryDevice: rawDev,
	}); err != nil {
		return err
	}
	if userID > 0 && len(cookiesMap) > 0 {
		_ = m.store.SaveProfile(&store.State{
			Cookies:       cookiesMap,
			Platform:      platStr,
			NativeSession: rawNS,
			LoginDevice:   rawLD,
			UserID:        userID,
			UserName:      userName,
			UserUsername:  userUsername,
			UserEmail:     userEmail,
			HistoryDevice: rawDev,
		})
	}
	m.mu.Lock()
	m.lastSavedCookies = maps.Clone(cookiesMap)
	m.mu.Unlock()
	return nil
}

func (m *Manager) syncCookiesIfChanged() {
	m.mu.RLock()
	if !m.loggedIn || m.cli == nil {
		m.mu.RUnlock()
		return
	}
	cur := make(map[string]string)
	for k, v := range m.cli.GetCookies().GetAll() {
		if v != "" {
			cur[string(k)] = v
		}
	}
	same := maps.Equal(cur, m.lastSavedCookies)
	m.mu.RUnlock()
	if same || len(cur) == 0 {
		return
	}
	if err := m.persistManagerState(); err != nil {
		m.logger.Warn().Err(err).Msg("Failed to persist rotated cookies")
	}
}

func (m *Manager) persistManagerState() error {
	m.mu.RLock()
	if !m.loggedIn {
		m.mu.RUnlock()
		return nil
	}
	gen := m.sessionGen
	cli := m.cli
	plat := m.platform
	ns := cloneNativeSession(m.nativeSession)
	ld := cloneLoginDevice(m.loginDevice)
	userID := m.userID
	userName := m.userName
	dev := m.historyDevice
	m.mu.RUnlock()

	persisted := make(map[string]string)
	if cli != nil {
		for k, v := range cli.GetCookies().GetAll() {
			persisted[string(k)] = v
		}
	}
	if len(persisted) == 0 {
		if existing, err := m.store.Load(); err == nil && existing != nil {
			persisted = existing.Cookies
		}
	}
	if len(persisted) == 0 {
		return nil
	}
	return m.persistStateFullChecked(gen, true, persisted, plat, ns, ld, userID, userName, dev)
}

// RestoreHistoryPIN unlocks Meta's Labyrinth/Vesta encrypted history backup using the 6-digit PIN.
func (m *Manager) RestoreHistoryPIN(ctx context.Context, pin string) error {
	pin = strings.TrimSpace(pin)
	if len(pin) != 6 {
		return fmt.Errorf("%w: PIN must be 6 digits", ErrBadInput)
	}
	for i := 0; i < 6; i++ {
		if pin[i] < '0' || pin[i] > '9' {
			return fmt.Errorf("%w: PIN must be 6 digits", ErrBadInput)
		}
	}

	m.pinRestoreMu.Lock()
	if m.pinRestoreInFlight {
		m.pinRestoreMu.Unlock()
		return fmt.Errorf("%w: PIN unlock already in progress", ErrBadInput)
	}
	m.pinRestoreInFlight = true
	m.pinRestoreMu.Unlock()
	defer func() {
		m.pinRestoreMu.Lock()
		m.pinRestoreInFlight = false
		m.pinRestoreMu.Unlock()
	}()

	m.mu.RLock()
	loggedIn := m.loggedIn
	cli := m.cli
	e2ee := m.e2eeCli
	alreadyEnrolled := m.historyDevice != nil && m.historyDevice.ID != ""
	userID := m.userID
	m.mu.RUnlock()

	if !loggedIn || cli == nil {
		return ErrNotLoggedIn
	}
	if alreadyEnrolled {
		return fmt.Errorf("%w: E2EE history is already unlocked", ErrBadInput)
	}
	if e2ee == nil || e2ee.Store == nil || e2ee.Store.IdentityKey == nil {
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
			m.mu.RLock()
			loggedIn = m.loggedIn
			cli = m.cli
			e2ee = m.e2eeCli
			alreadyEnrolled = m.historyDevice != nil && m.historyDevice.ID != ""
			userID = m.userID
			m.mu.RUnlock()
			if !loggedIn || cli == nil {
				return ErrNotLoggedIn
			}
			if alreadyEnrolled {
				return fmt.Errorf("%w: E2EE history is already unlocked", ErrBadInput)
			}
			if e2ee != nil && e2ee.Store != nil && e2ee.Store.IdentityKey != nil {
				break
			}
		}
	}
	if e2ee == nil || e2ee.Store == nil || e2ee.Store.IdentityKey == nil {
		return fmt.Errorf("%w: wait until E2EE setup finishes first", ErrNotConnected)
	}

	failStep := func(step string, err error) error {
		m.logger.Warn().Err(err).Str("step", step).Msg("PIN history restore failed")
		return formatPINRestoreError(step, err)
	}

	sh := cli.GetSecureHistoryClient()
	backup, err := sh.GetBackup(ctx)
	if err != nil {
		return failStep("fetch backup info", err)
	}

	recovery, err := sh.RecoverPIN(ctx, backup, []byte(pin))
	if err != nil {
		return failStep("verify PIN", err)
	}

	virtual, err := sh.GetVirtualDevice(ctx, backup, userID, recovery.Code)
	if err != nil {
		return failStep("fetch virtual backup device", err)
	}
	epochs, err := virtual.DeriveEpochs()
	if err != nil {
		return failStep("derive backup epochs", err)
	}
	enrollment, err := virtual.PrepareDevice(backup.ID, sh.RegistrationID, e2ee.Store.IdentityKey, epochs)
	if err != nil {
		return failStep("prepare history device", err)
	}
	device, err := sh.AddDevice(ctx, enrollment)
	if err != nil {
		return failStep("enroll history device", err)
	}

	m.mu.Lock()
	m.historyDevice = device
	m.historyStatus = "enrolled"
	m.historyTried = make(map[int64]bool)
	m.e2eeCursors = make(map[int64]int64)
	m.e2eeHasMore = make(map[int64]bool)
	m.mu.Unlock()

	if err := m.persistManagerState(); err != nil {
		m.logger.Warn().Err(err).Msg("Failed to persist enrolled history device")
	}
	m.logger.Info().Str("history_device_id", device.ID).Msg("Enrolled Messenger encrypted history device")
	m.publishStatusLockedOut()
	go m.backfillMissingSnippets()
	return nil
}

func formatPINRestoreError(step string, err error) error {
	switch {
	case errors.Is(err, httpclient.ErrCheckpointRequired),
		errors.Is(err, httpclient.ErrChallengeRequired),
		errors.Is(err, httpclient.ErrAccountSuspended),
		errors.Is(err, httpclient.ErrConsentRequired):
		return errors.New("Facebook requested a security check — stop retrying PIN and verify your account on facebook.com first")
	case errors.Is(err, httpclient.ErrTokenInvalidated):
		return errors.New("Facebook session expired or blocked — verify on facebook.com and log in again")
	case errors.Is(err, httpclient.ErrRateLimited):
		return errors.New("Too many requests — wait a few minutes before trying PIN again")
	case errors.Is(err, securehistory.ErrNoPINBackup):
		return errors.New("no encrypted backup found on this account")
	case errors.Is(err, securehistory.ErrRecoveryUnavailable):
		return errors.New("PIN recovery unavailable for this session")
	}
	var recErr *securehistory.RecoveryError
	if errors.As(err, &recErr) && recErr.AttemptsRemaining != nil {
		if *recErr.AttemptsRemaining <= 0 {
			return errors.New("PIN backup locked (0 attempts remaining) — reset PIN in Facebook/Messenger settings")
		}
		return fmt.Errorf("wrong PIN (%d attempts remaining) — avoid repeated retries", *recErr.AttemptsRemaining)
	}
	return fmt.Errorf("%s: %w", step, err)
}

func isInvalidHistoryDeviceErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "archive device is not enrolled") ||
		strings.Contains(msg, "archive is no longer available") ||
		strings.Contains(msg, "belongs to a different backup") ||
		strings.Contains(msg, "archive server rejected")
}

func (m *Manager) loadEncryptedHistory(ctx context.Context, threadID int64, th *Thread, refreshLatest bool) ([]Message, bool, error) {
	return m.loadEncryptedHistoryWithPublish(ctx, threadID, th, refreshLatest, false)
}

func (m *Manager) refreshEncryptedLatest(threadID int64) {
	m.mu.RLock()
	th := m.threads[threadID]
	dev := m.historyDevice
	loggedIn := m.loggedIn
	connected := m.connected
	m.mu.RUnlock()
	if !loggedIn || !connected || th == nil || !th.Encrypted || dev == nil || dev.ID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), fetchMessagesWait*2)
	defer cancel()
	_, _, _ = m.loadEncryptedHistoryWithPublish(ctx, threadID, th, true, true)
}

func (m *Manager) loadEncryptedHistoryWithPublish(ctx context.Context, threadID int64, th *Thread, refreshLatest bool, publish bool) (traceRows []Message, traceMore bool, traceErr error) {
	if SyncTraceEnabled() {
		finish := m.traceHistory("archive", threadID)
		defer func() { finish(traceRows, traceMore, traceErr) }()
	}
	m.mu.Lock()
	cli := m.cli
	e2ee := m.e2eeCli
	dev := m.historyDevice
	userID := m.userID
	gen := m.sessionGen
	valid := func() bool { return m.sessionGen == gen && m.cli == cli && m.userID == userID && m.loggedIn }
	isGroup := m.threads[threadID] != nil && m.threads[threadID].ThreadType == int64(table.ENCRYPTED_OVER_WA_GROUP)
	var cursorTS int64
	if refreshLatest {
		cursorTS = time.Now().Add(time.Minute).UnixMilli()
	} else {
		cursorTS = m.e2eeCursors[threadID]
		if cursorTS <= 0 {
			if msgs := m.messages[threadID]; len(msgs) > 0 && msgs[0].TimestampMs > 0 {
				cursorTS = msgs[0].TimestampMs
			} else {
				cursorTS = time.Now().Add(time.Minute).UnixMilli()
			}
		}
	}
	m.historyTried[threadID] = true
	m.mu.Unlock()

	if cli == nil {
		return nil, false, ErrNotConnected
	}
	if dev == nil || dev.ID == "" {
		return m.copyMessages(threadID), false, errors.New("unlock E2EE history with your 6-digit PIN first")
	}

	chatID := strconv.FormatInt(threadID, 10)
	_ = th

	fetchCtx, cancel := context.WithTimeout(ctx, fetchMessagesWait*2)
	defer cancel()
	page, err := cli.GetSecureHistoryClient().FetchMessages(fetchCtx, dev, chatID, true, cursorTS, 25)
	if err != nil {
		m.logger.Warn().Err(err).Int64("thread_id", threadID).Msg("Fetch E2EE archive failed")
		if isInvalidHistoryDeviceErr(err) {
			m.mu.Lock()
			if !valid() {
				m.mu.Unlock()
				return nil, false, ErrNotConnected
			}
			m.historyDevice = nil
			m.historyStatus = "pin_required"
			m.mu.Unlock()
			go func() {
				if pErr := m.persistManagerState(); pErr != nil {
					m.logger.Warn().Err(pErr).Msg("Failed to persist reset history state")
				}
			}()
			m.publishStatusLockedOut()
		}
		return m.copyMessages(threadID), false, err
	}

	if page.Epochs != nil && len(page.Epochs.Edges) > 0 {
		updatedDev, epErr := dev.WithEpochs(page.Epochs)
		if epErr != nil {
			m.logger.Warn().Err(epErr).Int64("thread_id", threadID).Msg("Failed to update E2EE history epochs")
		} else {
			dev = updatedDev
			m.mu.Lock()
			if !valid() {
				m.mu.Unlock()
				return nil, false, ErrNotConnected
			}
			m.historyDevice = dev
			m.mu.Unlock()
			go func() {
				if err := m.persistManagerState(); err != nil {
					m.logger.Warn().Err(err).Msg("Failed to persist updated history epochs")
				}
			}()
			go m.backfillMissingSnippets()
		}
	}

	decrypted := page.Decrypt(ctx, dev, chatID, userID, isGroup)
	m.logger.Info().Int64("thread_id", threadID).Int("raw_count", len(page.Messages)).Int("decrypted_count", len(decrypted)).Msg("Fetched E2EE archive page")

	hasMore := page.Range != nil && page.Range.HasMoreBefore != nil && *page.Range.HasMoreBefore
	nextTS := int64(0)
	if page.Range != nil {
		nextTS = page.Range.Before
	}
	if hasMore && (nextTS <= 0 || nextTS >= cursorTS) {
		hasMore = false
	}

	// Decode & download archived E2EE media outside m.mu using up to 4 workers.
	decodedMsgs := make([]*Message, len(decrypted))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for idx, dm := range decrypted {
		if dm == nil {
			continue
		}
		wg.Add(1)
		go func(i int, item *securehistory.DecryptedMessage) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			decodedMsgs[i] = m.decodeArchiveItem(ctx, cli, e2ee, threadID, userID, item)
		}(idx, dm)
	}
	wg.Wait()

	m.mu.Lock()
	if !valid() {
		m.mu.Unlock()
		return nil, false, ErrNotConnected
	}
	for _, msg := range decodedMsgs {
		if msg != nil {
			msg.SenderName = m.resolveSenderNameLocked(msg.SenderID, msg.IsSelf, msg.SenderName)
			m.upsertMessageLocked(msg, publish)
		}
	}
	if nextTS > 0 && (!refreshLatest || m.e2eeCursors[threadID] == 0) {
		m.e2eeCursors[threadID] = nextTS
	}
	if !refreshLatest || !m.e2eeHasMore[threadID] {
		m.e2eeHasMore[threadID] = hasMore
	}
	curMore := m.e2eeHasMore[threadID]
	result := m.historyResultLocked(threadID, decodedMsgs)
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()
	return result, curMore, nil
}

func (m *Manager) decodeArchiveItem(
	ctx context.Context,
	cli *messagix.Client,
	e2ee *whatsmeow.Client,
	threadID, userID int64,
	dm *securehistory.DecryptedMessage,
) *Message {
	if dm == nil || dm.Message == nil || dm.Message.Message == nil {
		return nil
	}
	payload, ok := dm.Message.Message.GetPayload().(*waArmadilloBackupMessage.BackupMessage_EncryptedTransportMessage)
	if !ok {
		return nil
	}
	var app waMsgApplication.MessageApplication
	if err := proto.Unmarshal(payload.EncryptedTransportMessage, &app); err != nil {
		return nil
	}
	decoded, err := whatsmeow.DecodeFBApplication(&app)
	if err != nil {
		return nil
	}
	if decoded.FBApplication == nil {
		decoded.FBApplication = &app
	}
	if ca := decoded.GetConsumerApplication().GetPayload().GetContent(); ca != nil && (ca.GetReactionMessage() != nil || ca.GetEditMessage() != nil) {
		return nil
	}
	meta := dm.Message.Message.GetMetadata()
	msgID := meta.GetMessageID()
	if msgID == "" {
		msgID = dm.ID
	}
	if msgID == "" {
		return nil
	}
	var archivePaths map[string]string
	if len(dm.Attachments) > 0 {
		archivePaths = make(map[string]string, len(dm.Attachments)+1)
		for _, att := range dm.Attachments {
			if att.URL == "" {
				continue
			}
			if att.ObjectID != "" {
				archivePaths[att.ObjectID] = att.URL
			}
			if len(dm.Attachments) == 1 {
				archivePaths["_single"] = att.URL
			}
		}
	}
	m.mu.RLock()
	if m.userID == userID && m.e2eeCli == e2ee {
		ctx = m.downloadContext(ctx, m.sessionGen, threadID, msgID)
	}
	m.mu.RUnlock()
	wa := m.extractWAContent(ctx, cli, e2ee, &decoded, archivePaths, msgID)
	text := wa.text
	if wa.isEmpty() {
		if len(dm.Attachments) > 0 {
			text = "[E2EE attachment]"
		} else {
			return nil
		}
	}
	senderID, _ := strconv.ParseInt(meta.GetSenderID(), 10, 64)
	ts := dm.Message.TimestampMS
	if ts <= 0 {
		ts = meta.GetTimestampMS()
	}
	reactions, editedText, editedAtMs := extractArchiveSupplementals(dm, msgID)
	if editedText != "" {
		if (threadID == MetaAIMessengerID || senderID == MetaAIMessengerID) && senderID != userID {
			editedText = cleanAIMarkdown(editedText)
		}
		text = editedText
	}
	var replyToID, replyToSender, replyToText string
	if wa.replyToID != "" {
		m.mu.RLock()
		replyToID, replyToSender, replyToText = m.resolveReplyFieldsLocked(threadID, wa.replyToID, wa.replyToSenderID, "", 0, "")
		m.mu.RUnlock()
	}
	return &Message{
		ID:              msgID,
		ThreadID:        threadID,
		SenderID:        senderID,
		Text:            text,
		EditedAtMs:      editedAtMs,
		Kind:            wa.kind,
		CallType:        wa.callType,
		CallMissed:      wa.callMissed,
		FileName:        wa.fileName,
		FileSize:        wa.fileSize,
		FileMime:        wa.fileMime,
		FilePath:        wa.filePath,
		AudioDurationMs: wa.audioDurationMs,
		ImagePath:       wa.imagePath,
		LinkURL:         wa.linkURL,
		LinkTitle:       wa.linkTitle,
		LinkDesc:        wa.linkDesc,
		LinkImagePath:   wa.linkImgPath,
		ReplyToID:       replyToID,
		ReplyToSender:   replyToSender,
		ReplyToText:     replyToText,
		Reactions:       reactions,
		TimestampMs:     ts,
		IsSelf:          senderID != 0 && senderID == userID,
	}
}

func extractArchiveSupplementals(dm *securehistory.DecryptedMessage, parentMsgID string) (map[string]string, string, int64) {
	if dm == nil || len(dm.Supplementals) == 0 {
		return nil, "", 0
	}
	type latestReact struct {
		ts    int64
		emoji string
	}
	byActor := make(map[string]latestReact)
	var latestEditText string
	var latestEditTS int64
	for _, sup := range dm.Supplementals {
		if sup == nil || sup.Message == nil {
			continue
		}
		payload, ok := sup.Message.GetPayload().(*waArmadilloBackupMessage.BackupMessage_EncryptedTransportMessage)
		if !ok {
			continue
		}
		var app waMsgApplication.MessageApplication
		if err := proto.Unmarshal(payload.EncryptedTransportMessage, &app); err != nil {
			continue
		}
		decoded, err := whatsmeow.DecodeFBApplication(&app)
		if err != nil {
			continue
		}
		content := decoded.GetConsumerApplication().GetPayload().GetContent()
		if content == nil {
			continue
		}
		meta := sup.Message.GetMetadata()
		ts := meta.GetTimestampMS()
		if ts == 0 {
			ts = sup.TimestampMS
		}
		if reaction := content.GetReactionMessage(); reaction != nil {
			if target := reaction.GetKey().GetID(); target != "" && target != parentMsgID {
				continue
			}
			actor := meta.GetSenderID()
			if actor == "" {
				continue
			}
			prev, exists := byActor[actor]
			emoji := reaction.GetText()
			if !exists || ts > prev.ts || (ts == prev.ts && emoji == "") {
				byActor[actor] = latestReact{ts: ts, emoji: emoji}
			}
			continue
		}
		if edit := content.GetEditMessage(); edit != nil {
			if target := edit.GetKey().GetID(); target != "" && target != parentMsgID {
				continue
			}
			edText := strings.TrimSpace(edit.GetMessage().GetText())
			if edText == "" {
				continue
			}
			if payloadTS := edit.GetTimestampMS(); payloadTS > 0 {
				ts = payloadTS
			}
			if latestEditText == "" || ts >= latestEditTS {
				latestEditText = edText
				latestEditTS = ts
			}
		}
	}
	var out map[string]string
	if len(byActor) > 0 {
		out = make(map[string]string)
		for actor, r := range byActor {
			if r.emoji != "" {
				out[actor] = r.emoji
			}
		}
		if len(out) == 0 {
			out = nil
		}
	}
	return out, latestEditText, latestEditTS
}

func (m *Manager) registerHistoryWaiter(threadID int64) chan struct{} {
	ch := make(chan struct{}, 1)
	m.mu.Lock()
	m.historyWaiters[threadID] = append(m.historyWaiters[threadID], ch)
	m.mu.Unlock()
	return ch
}

func (m *Manager) unregisterHistoryWaiter(threadID int64, target chan struct{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	waiters := m.historyWaiters[threadID]
	for i, ch := range waiters {
		if ch == target {
			waiters = append(waiters[:i], waiters[i+1:]...)
			break
		}
	}
	if len(waiters) == 0 {
		delete(m.historyWaiters, threadID)
	} else {
		m.historyWaiters[threadID] = waiters
	}
}

func (m *Manager) signalHistoryWaitersLocked(threadID int64) {
	waiters := m.historyWaiters[threadID]
	if len(waiters) == 0 {
		return
	}
	for _, ch := range waiters {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	delete(m.historyWaiters, threadID)
}

func (m *Manager) copyMessages(threadID int64) []Message {
	m.mu.RLock()
	defer m.mu.RUnlock()
	msgs := m.messages[threadID]
	nicks := m.threadNicknames[threadID]
	out := make([]Message, len(msgs))
	for i, msg := range msgs {
		out[i] = cloneMessage(msg)
		if len(nicks) > 0 && out[i].SenderID != 0 {
			out[i].SenderNickname = nicks[out[i].SenderID]
		}
	}
	return out
}

// MentionInput describes a @mention span inside an outgoing text message.
type MentionInput struct {
	ID     int64  `json:"id"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
	Type   string `json:"type,omitempty"`
}

// Send sends a plain text message to either a standard or E2EE thread, with optional reply_to_id.
func (m *Manager) Send(ctx context.Context, threadID int64, text, replyToID string) (*Message, error) {
	return m.SendWithOptions(ctx, threadID, text, replyToID, 0)
}

// SendWithOptions sends a text message with optional reply_to_id and hot_emoji_size (1..3).
func (m *Manager) SendWithOptions(ctx context.Context, threadID int64, text, replyToID string, hotEmojiSize int32) (*Message, error) {
	return m.SendWithMentions(ctx, threadID, text, replyToID, hotEmojiSize, nil)
}

// SendWithMentions sends a text message with optional reply_to_id, hot_emoji_size, and @mentions.
func (m *Manager) SendWithMentions(ctx context.Context, threadID int64, text, replyToID string, hotEmojiSize int32, mentions []MentionInput) (*Message, error) {
	text = strings.TrimSpace(text)
	replyToID = strings.TrimSpace(replyToID)
	if text == "" {
		return nil, fmt.Errorf("%w: text is required", ErrBadInput)
	}

	m.mu.RLock()
	if !m.loggedIn || m.cli == nil {
		m.mu.RUnlock()
		return nil, ErrNotLoggedIn
	}
	th := m.threads[threadID]
	isEncrypted := th != nil && th.Encrypted
	cli := m.cli
	userID := m.userID
	userName := m.userName
	var replySender, replyText string
	var replySenderID int64
	if replyToID != "" {
		for _, prev := range m.messages[threadID] {
			if prev != nil && prev.ID == replyToID {
				replySenderID = prev.SenderID
				replySender = prev.SenderName
				replyText = messageSnippet(prev)
				break
			}
		}
		if replyText == "" {
			replyText = "[message]"
		}
	}
	m.mu.RUnlock()

	if isEncrypted {
		return m.sendE2EE(ctx, th, userID, userName, text, replyToID, replySenderID, replySender, replyText)
	}

	if err := cli.WaitUntilCanSendMessages(ctx, connectWaitTimeout); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotConnected, err)
	}

	otid := methods.GenerateEpochID()
	task := &socket.SendMessageTask{
		ThreadId:         threadID,
		Otid:             otid,
		Source:           table.MESSENGER_INBOX_IN_THREAD,
		InitiatingSource: table.FACEBOOK_INBOX,
		SendType:         table.TEXT,
		SyncGroup:        1,
		Text:             text,
	}
	if replyToID != "" {
		task.ReplyMetaData = &socket.ReplyMetaData{
			ReplyMessageId:  replyToID,
			ReplySourceType: 1,
		}
	}
	if hotEmojiSize > 0 {
		if hotEmojiSize > 3 {
			hotEmojiSize = 3
		}
		task.HotEmojiSize = hotEmojiSize
	}
	if len(mentions) > 0 {
		sm := make(socket.Mentions, 0, len(mentions))
		for _, mn := range mentions {
			if mn.Length <= 0 || mn.Offset < 0 {
				continue
			}
			mt := socket.MentionTypePerson
			if strings.EqualFold(strings.TrimSpace(mn.Type), "t") {
				mt = socket.MentionTypeThread
			}
			sm = append(sm, socket.Mention{
				ID:     mn.ID,
				Offset: mn.Offset,
				Length: mn.Length,
				Type:   mt,
			})
		}
		if len(sm) > 0 {
			sort.Sort(sm)
			task.MentionData = sm.ToData()
		}
	}
	resp, err := cli.ExecuteTasks(ctx, task)
	if err != nil {
		return nil, fmt.Errorf("send message: %w", err)
	}

	otidStr := strconv.FormatInt(otid, 10)
	msgID := ""
	var rejectedReason string
	var taskFailedReason string
	extractSendResp := func(r *table.LSTable, curOtid string) {
		if r == nil {
			return
		}
		for _, rep := range r.LSReplaceOptimsiticMessage {
			if rep.OfflineThreadingId == curOtid {
				msgID = rep.MessageId
				break
			}
		}
		if msgID == "" {
			for _, failed := range r.LSMarkOptimisticMessageFailed {
				rejectedReason = failed.Message
				break
			}
			for _, failed := range r.LSHandleFailedTask {
				taskFailedReason = failed.Message
				break
			}
		}
	}
	extractSendResp(resp, otidStr)

	if msgID == "" && (rejectedReason != "" || taskFailedReason != "") {
		if createResp, createErr := cli.ExecuteTasks(ctx, &socket.CreateThreadTask{
			ThreadFBID: threadID,
			SyncGroup:  1,
		}); createErr == nil && createResp != nil {
			m.mu.Lock()
			m.ingestTableLocked(createResp, false)
			th = m.threads[threadID]
			isEncrypted = th != nil && th.Encrypted
			m.mu.Unlock()
			if isEncrypted {
				return m.sendE2EE(ctx, th, userID, userName, text, replyToID, replySenderID, replySender, replyText)
			}
		}

		rejectedReason = ""
		taskFailedReason = ""
		otid = methods.GenerateEpochID()
		otidStr = strconv.FormatInt(otid, 10)
		task.Otid = otid
		resp, err = cli.ExecuteTasks(ctx, task)
		if err != nil {
			return nil, fmt.Errorf("send message: %w", err)
		}
		extractSendResp(resp, otidStr)
	}

	if msgID == "" && rejectedReason != "" && threadID != MetaAIMessengerID {
		m.mu.RLock()
		curTh := m.threads[threadID]
		hasE2EE := m.e2eeCli != nil
		m.mu.RUnlock()
		isOneToOne := curTh == nil || curTh.ThreadType == 0 || table.ThreadType(curTh.ThreadType).IsOneToOne()
		if isOneToOne && hasE2EE {
			m.mu.Lock()
			curTh = m.threads[threadID]
			if curTh == nil {
				m.upsertThreadLocked(threadID, m.contacts[threadID], "", time.Now().UnixMilli(), 0, false, table.ENCRYPTED_OVER_WA_ONE_TO_ONE, nil, false)
				curTh = m.threads[threadID]
			} else {
				curTh.ThreadType = int64(table.ENCRYPTED_OVER_WA_ONE_TO_ONE)
				curTh.Encrypted = true
			}
			m.mu.Unlock()
			return m.sendE2EE(ctx, curTh, userID, userName, text, replyToID, replySenderID, replySender, replyText)
		}
	}

	if msgID == "" && (rejectedReason != "" || taskFailedReason != "") {
		m.mu.RLock()
		curTh := m.threads[threadID]
		var threadType int64
		var enc bool
		if curTh != nil {
			threadType = curTh.ThreadType
			enc = curTh.Encrypted
		}
		m.mu.RUnlock()
		reason := rejectedReason
		if reason == "" {
			reason = taskFailedReason
		}
		m.logger.Warn().
			Int64("thread_id", threadID).
			Int64("thread_type", threadType).
			Bool("encrypted", enc).
			Str("reason", reason).
			Msg("Send message rejected")
		if rejectedReason != "" {
			return nil, fmt.Errorf("message rejected: %s", rejectedReason)
		}
		return nil, fmt.Errorf("task failed: %s", taskFailedReason)
	}
	if msgID == "" {
		msgID = "local." + otidStr
	}

	ts := time.Now().UnixMilli()
	if parsedTS, parseErr := methods.ParseMessageID(msgID); parseErr == nil && parsedTS > 0 {
		ts = parsedTS
	}

	msg := &Message{
		ID:            msgID,
		ThreadID:      threadID,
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
	if m.threads[threadID] == nil && threadID > 0 {
		m.upsertThreadLocked(threadID, m.contacts[threadID], text, ts, 0, false, table.ONE_TO_ONE, nil, false)
	}
	m.upsertMessageLocked(msg, false)
	if resp != nil {
		m.ingestTableLocked(resp, false)
	}
	m.mu.Unlock()
	m.schedulePersistCacheSnapshot()

	out := *msg
	return &out, nil
}

// SendMedia uploads a local photo or file and sends it to a standard or E2EE thread.
func (m *Manager) SendMedia(ctx context.Context, threadID int64, filePath string) (*Message, error) {
	return m.SendMediaWithOptions(ctx, threadID, filePath, false, 0)
}

// SendMediaWithOptions uploads a local photo, file, or voice note to a standard or E2EE thread.
func (m *Manager) SendMediaWithOptions(ctx context.Context, threadID int64, filePath string, isVoice bool, durationMS int) (*Message, error) {
	return m.sendMediaInternal(ctx, threadID, filePath, isVoice, durationMS, false, false, "")
}

// SendMediaCompressed uploads media and optionally resizes/re-encodes images before sending.
func (m *Manager) SendMediaCompressed(ctx context.Context, threadID int64, filePath string, isVoice bool, durationMS int, compress bool) (*Message, error) {
	return m.sendMediaInternal(ctx, threadID, filePath, isVoice, durationMS, false, compress, "")
}

// SendMediaFull uploads media with optional compression and text caption.
func (m *Manager) SendMediaFull(ctx context.Context, threadID int64, filePath string, isVoice bool, durationMS int, compress bool, caption string) (*Message, error) {
	return m.sendMediaInternal(ctx, threadID, filePath, isVoice, durationMS, false, compress, caption)
}

func (m *Manager) sendMediaInternal(ctx context.Context, threadID int64, filePath string, isVoice bool, durationMS int, allowInternal bool, compress bool, caption string) (*Message, error) {
	if threadID <= 0 {
		return nil, fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	if !allowInternal {
		blockedDir := ""
		if m.store != nil {
			blockedDir = m.store.Dir()
		}
		if isBlockedOutgoingPath(filePath, blockedDir) {
			return nil, fmt.Errorf("%w: access to internal path is denied", ErrBadInput)
		}
	}
	// Pin the originating session before file I/O and compression.
	m.mu.RLock()
	gen := m.sessionGen
	m.mu.RUnlock()
	media, err := readOutgoingMedia(filePath)
	if err != nil {
		return nil, err
	}
	if compress && !isVoice {
		compressOutgoingImage(media)
	}
	if isVoice {
		media.isVoice = true
		media.durationMS = durationMS
		if !strings.HasPrefix(media.mimeType, "audio/") {
			media.mimeType = "audio/ogg"
		}
		media.fileName = "voice_note.ogg"
	}

	m.mu.RLock()
	if !m.loggedIn || m.cli == nil || m.sessionGen != gen {
		m.mu.RUnlock()
		return nil, ErrNotLoggedIn
	}
	th := m.threads[threadID]
	isEncrypted := th != nil && th.Encrypted
	threadType := int64(0)
	if th != nil {
		threadType = th.ThreadType
	}
	cli := m.cli
	e2ee := m.e2eeCli
	e2eeReady := m.e2eeConnected
	nativeSession := m.nativeSession
	userID := m.userID
	userName := m.userName
	m.mu.RUnlock()

	current := func() bool {
		m.mu.RLock()
		defer m.mu.RUnlock()
		return m.loggedIn && m.sessionGen == gen && m.cli == cli && m.userID == userID
	}
	var msgID string
	if isEncrypted {
		if e2ee == nil || !e2eeReady || !e2ee.IsConnected() {
			var waitErr error
			e2ee, waitErr = m.waitForE2EE(ctx, gen, 8*time.Second)
			if waitErr != nil {
				return nil, waitErr
			}
		}
		mediaType := whatsmeow.MediaDocument
		if media.isVideo || strings.EqualFold(media.mimeType, "image/gif") {
			mediaType = whatsmeow.MediaVideo
		} else if media.isImage {
			mediaType = whatsmeow.MediaImage
		} else if media.isVoice || strings.HasPrefix(media.mimeType, "audio/") {
			mediaType = whatsmeow.MediaAudio
		}
		up, upErr := e2ee.Upload(ctx, media.data, mediaType)
		if upErr != nil {
			return nil, fmt.Errorf("upload E2EE media: %w", upErr)
		}
		content, wrapErr := wrapOutgoingE2EEMediaWithCaption(media, up, strings.TrimSpace(caption))
		if wrapErr != nil {
			return nil, fmt.Errorf("wrap E2EE media: %w", wrapErr)
		}
		server := waTypes.MessengerServer
		if threadType == int64(table.ENCRYPTED_OVER_WA_GROUP) {
			server = waTypes.GroupServer
		}
		chatJID := waTypes.JID{
			User:   strconv.FormatInt(threadID, 10),
			Server: server,
		}
		msgID = newWAMessageID()
		waMsg := &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content{
						Content: content,
					},
				},
			},
		}
		if _, err := m.sendFBMessageForSession(ctx, gen, chatJID, waMsg, &waMsgApplication.MessageApplication_Metadata{}, whatsmeow.SendRequestExtra{
			ID: msgID,
		}); err != nil {
			return nil, fmt.Errorf("send E2EE media: %w", err)
		}
	} else {
		if err := cli.WaitUntilCanSendMessages(ctx, connectWaitTimeout); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrNotConnected, err)
		}
		if !current() {
			return nil, ErrNotLoggedIn
		}
		var fbid int64
		if nativeSession != nil && nativeSession.AccessToken != "" {
			fbid, err = cli.GetHTTP().SendRUploadRequest(ctx, nativeSession, &httpclient.RUploadMedia{
				Filename:    media.fileName,
				MimeType:    media.mimeType,
				MediaData:   media.data,
				IsVoiceClip: media.isVoice,
				DurationMS:  media.durationMS,
			})
			if err != nil {
				return nil, fmt.Errorf("rupload media: %w", err)
			}
		} else {
			resp, upErr := cli.GetHTTP().SendMercuryUploadRequest(ctx, threadID, &httpclient.MercuryUploadMedia{
				Filename:    media.fileName,
				MimeType:    media.mimeType,
				MediaData:   media.data,
				IsVoiceClip: media.isVoice,
			})
			if upErr != nil {
				return nil, fmt.Errorf("mercury upload: %w", upErr)
			}
			if resp != nil && resp.Payload.RealMetadata != nil {
				fbid = resp.Payload.RealMetadata.GetFbId()
			}
		}
		if fbid == 0 {
			return nil, fmt.Errorf("upload succeeded without attachment fbid")
		}
		otid := methods.GenerateEpochID()
		task := &socket.SendMessageTask{
			ThreadId:         threadID,
			Otid:             otid,
			Source:           table.MESSENGER_INBOX_IN_THREAD,
			InitiatingSource: table.FACEBOOK_INBOX,
			SendType:         table.MEDIA,
			AttachmentFBIds:  []int64{fbid},
			SyncGroup:        1,
		}
		if cleanCap := strings.TrimSpace(caption); cleanCap != "" {
			task.Text = cleanCap
		}
		if !current() {
			return nil, ErrNotLoggedIn
		}
		resp, sendErr := cli.ExecuteTasks(ctx, task)
		if sendErr != nil {
			return nil, fmt.Errorf("send media: %w", sendErr)
		}
		otidStr := strconv.FormatInt(otid, 10)
		if resp != nil {
			for _, rep := range resp.LSReplaceOptimsiticMessage {
				if rep.OfflineThreadingId == otidStr {
					msgID = rep.MessageId
					break
				}
			}
		}
		if msgID == "" {
			msgID = "local." + otidStr
		}
	}

	if !current() {
		return nil, ErrNotLoggedIn
	}
	ts := time.Now().UnixMilli()
	msg := &Message{
		ID:          msgID,
		ThreadID:    threadID,
		SenderID:    userID,
		SenderName:  userName,
		Text:        strings.TrimSpace(caption),
		TimestampMs: ts,
		IsSelf:      true,
	}
	dir := m.mediaDir()
	if media.isImage {
		if saved, err := saveMediaBytes(dir, "sent-"+msgID, media.mimeType, media.data); err == nil {
			msg.ImagePath = saved
		}
	} else {
		if media.isVoice {
			msg.Kind = "voice"
			msg.AudioDurationMs = int64(media.durationMS)
		} else if strings.HasPrefix(strings.ToLower(media.mimeType), "audio/") {
			msg.Kind = "audio"
			msg.AudioDurationMs = int64(media.durationMS)
		} else {
			msg.Kind = "file"
		}
		msg.FileName = media.fileName
		msg.FileSize = int64(len(media.data))
		msg.FileMime = media.mimeType
		if saved, err := saveFileBytes(dir, "sent-file-"+msgID, media.fileName, media.mimeType, media.data); err == nil {
			msg.FilePath = saved
		}
	}

	m.mu.Lock()
	if !m.loggedIn || m.sessionGen != gen || m.cli != cli || m.userID != userID {
		m.mu.Unlock()
		return nil, ErrNotLoggedIn
	}
	m.upsertMessageLocked(msg, false)
	out := *msg
	m.mu.Unlock()
	m.schedulePersistCacheSnapshot()

	return &out, nil
}

func (m *Manager) resolveHybridFBThreadKeyLocked(threadID int64) int64 {
	var best int64
	for fbKey, waKey := range m.waThreadMap {
		if fbKey > 0 && waKey == threadID && (best == 0 || fbKey < best) {
			best = fbKey
		}
	}
	return best
}

func lsReadWatermarkMs(watermark int64) int64 {
	// WA timestamps only have 1-second precision; Lightspeed watermarks use ms.
	if watermark > 0 && watermark%1000 == 0 {
		return watermark + 999
	}
	return watermark
}

func extractHybridFBThreadKeyFromTable(resp *table.LSTable, waThreadID int64) (int64, []socket.Task) {
	if resp == nil {
		return 0, nil
	}
	var fbThreadKey int64
	var subtasks []socket.Task
	if len(resp.LSIssueNewTask) > 0 {
		subtasks = make([]socket.Task, 0, len(resp.LSIssueNewTask))
		for _, task := range resp.LSIssueNewTask {
			if task == nil {
				continue
			}
			if fbThreadKey == 0 && task.GetLabel() == socket.TaskLabels["CreateThreadTask"] {
				var createThread struct {
					ThreadFBID int64 `json:"thread_fbid"`
				}
				if json.Unmarshal([]byte(task.TaskValue), &createThread) == nil && createThread.ThreadFBID > 0 {
					fbThreadKey = createThread.ThreadFBID
				}
			}
			subtasks = append(subtasks, task)
		}
	}
	if fbThreadKey == 0 {
		for _, jid := range resp.LSUpdateThreadAuthorityAndMappingWithOTIDFromJID {
			if jid.ThreadJID == waThreadID && jid.ThreadKey > 0 {
				fbThreadKey = jid.ThreadKey
				break
			}
		}
	}
	if fbThreadKey == 0 {
		for _, jid := range resp.LSVerifyHybridThreadExists {
			if jid.ThreadJID == waThreadID && jid.ThreadKey > 0 {
				fbThreadKey = jid.ThreadKey
				break
			}
		}
	}
	return fbThreadKey, subtasks
}

func (m *Manager) fetchHybridFBThreadKey(ctx context.Context, cli *messagix.Client, threadID, bumpMs int64) int64 {
	m.mu.Lock()
	if fb := m.resolveHybridFBThreadKeyLocked(threadID); fb > 0 {
		m.mu.Unlock()
		return fb
	}
	if m.hybridKeyAttempted[threadID] {
		m.mu.Unlock()
		return 0
	}
	m.hybridKeyAttempted[threadID] = true
	m.mu.Unlock()

	resp, err := cli.ExecuteTasks(ctx, &socket.CreateWhatsAppThreadTask{
		WAJID:            threadID,
		OfflineThreadKey: methods.GenerateEpochID(),
		ThreadType:       table.ENCRYPTED_OVER_WA_ONE_TO_ONE,
		FolderType:       table.INBOX,
		BumpTimestampMS:  bumpMs,
		TAMThreadSubtype: 0,
	})
	if err != nil {
		m.mu.Lock()
		if m.cli == cli {
			delete(m.hybridKeyAttempted, threadID)
		}
		m.mu.Unlock()
		m.logger.Warn().Err(err).Int64("thread_id", threadID).Msg("Failed to fetch hybrid FB thread key")
		return 0
	}

	fbKey, subtasks := extractHybridFBThreadKeyFromTable(resp, threadID)
	if len(subtasks) > 0 {
		if _, subErr := cli.ExecuteTasks(ctx, subtasks...); subErr != nil {
			m.logger.Warn().Err(subErr).Int64("thread_id", threadID).Msg("Failed to run hybrid thread subtasks")
		}
	}
	if fbKey > 0 {
		m.mu.Lock()
		if m.cli == cli {
			m.waThreadMap[fbKey] = threadID
		}
		m.mu.Unlock()
		m.schedulePersistCacheSnapshot()
		m.logger.Info().Int64("thread_id", threadID).Int64("fb_thread_key", fbKey).Msg("Fetched hybrid FB thread key")
		return fbKey
	}

	m.mu.Lock()
	if m.cli == cli {
		delete(m.hybridKeyAttempted, threadID)
	}
	m.mu.Unlock()
	return 0
}

// MarkRead clears local unread state and syncs read receipt to Meta.
func (m *Manager) MarkRead(ctx context.Context, threadID int64) error {
	if threadID <= 0 {
		return fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	// Inbox activity can describe a message whose row hasn't arrived yet.
	watermark := th.SelfReadWatermarkMs
	if messages := m.messages[threadID]; len(messages) > 0 {
		watermark = max(watermark, messages[len(messages)-1].TimestampMs)
	}
	th.SelfReadWatermarkMs = watermark
	if th.UnreadCount != 0 {
		th.UnreadCount = 0
		cp := *th
		m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	}
	isEncrypted := th.Encrypted
	threadType := th.ThreadType
	isRequest := th.Folder == "pending" || th.Folder == "other"
	var fbThreadKey int64
	if isEncrypted {
		fbThreadKey = m.resolveHybridFBThreadKeyLocked(threadID)
	}
	hasActivity := th.LastActivityMs > 0 || len(m.messages[threadID]) > 0
	var e2eeBySender map[int64][]waTypes.MessageID
	if isEncrypted && hasActivity {
		msgs := m.messages[threadID]
		isGroup := threadType == int64(table.ENCRYPTED_OVER_WA_GROUP)
		collected := 0
		for i := len(msgs) - 1; i >= 0 && collected < 20; i-- {
			msg := msgs[i]
			if msg == nil || msg.IsSelf || msg.ID == "" {
				continue
			}
			if isGroup && msg.SenderID <= 0 {
				continue
			}
			senderKey := int64(0)
			if isGroup {
				senderKey = msg.SenderID
			}
			if e2eeBySender == nil {
				e2eeBySender = make(map[int64][]waTypes.MessageID)
			}
			e2eeBySender[senderKey] = append(e2eeBySender[senderKey], waTypes.MessageID(msg.ID))
			collected++
		}
	}
	e2ee := m.e2eeCli
	cli := m.cli
	connected := m.connected
	sendReceipts := m.sendReadReceipts
	m.mu.Unlock()

	if !hasActivity {
		return nil
	}

	m.schedulePersistCacheSnapshot()

	if !sendReceipts {
		return nil
	}

	readCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	if isEncrypted {
		if e2ee != nil && e2ee.IsConnected() && len(e2eeBySender) > 0 {
			server := waTypes.MessengerServer
			if threadType == int64(table.ENCRYPTED_OVER_WA_GROUP) {
				server = waTypes.GroupServer
			}
			chatJID := waTypes.JID{
				User:   strconv.FormatInt(threadID, 10),
				Server: server,
			}
			readAt := time.Now()
			for senderID, ids := range e2eeBySender {
				senderJID := waTypes.EmptyJID
				if threadType == int64(table.ENCRYPTED_OVER_WA_GROUP) && senderID > 0 {
					senderJID = waTypes.JID{
						User:   strconv.FormatInt(senderID, 10),
						Server: waTypes.MessengerServer,
					}
				}
				if err := e2ee.MarkRead(readCtx, ids, readAt, chatJID, senderJID); err != nil {
					m.logger.Warn().Err(err).Int64("thread_id", threadID).Msg("E2EE MarkRead failed")
				}
			}
		}
		if fbThreadKey == 0 && threadType == int64(table.ENCRYPTED_OVER_WA_ONE_TO_ONE) && !isRequest && connected && cli != nil {
			fbThreadKey = m.fetchHybridFBThreadKey(readCtx, cli, threadID, watermark)
		}
		if connected && cli != nil && fbThreadKey > 0 {
			if _, err := cli.ExecuteTasks(readCtx, &socket.ThreadMarkReadTask{
				ThreadId:            fbThreadKey,
				LastReadWatermarkTs: lsReadWatermarkMs(watermark),
				SyncGroup:           95,
			}); err != nil {
				m.logger.Warn().Err(err).Int64("thread_id", threadID).Int64("fb_thread_key", fbThreadKey).Msg("Hybrid E2EE MarkRead task failed")
			}
		}
		m.logger.Info().Int64("thread_id", threadID).Int64("fb_thread_key", fbThreadKey).Bool("encrypted", isEncrypted).Int("e2ee_senders", len(e2eeBySender)).Int64("watermark", watermark).Msg("MarkRead synced")
		return nil
	}

	if connected && cli != nil && watermark > 0 {
		if _, err := cli.ExecuteTasks(readCtx, &socket.ThreadMarkReadTask{
			ThreadId:            threadID,
			LastReadWatermarkTs: watermark,
			SyncGroup:           1,
		}); err != nil {
			m.logger.Warn().Err(err).Int64("thread_id", threadID).Msg("MarkRead task failed")
			return fmt.Errorf("mark read: %w", err)
		}
	}
	m.logger.Info().Int64("thread_id", threadID).Int64("fb_thread_key", 0).Bool("encrypted", isEncrypted).Int("e2ee_senders", 0).Int64("watermark", watermark).Msg("MarkRead synced")
	return nil
}

// React toggles or sets a reaction emoji on a message and syncs to Meta.
// Logs returns recent daemon log lines.
func (m *Manager) Logs() string {
	if m.logs == nil {
		return ""
	}
	return m.logs.String()
}

// EventStreamID identifies the sequence space for this running daemon.
func (m *Manager) EventStreamID() string { return m.eventStreamID }

// TouchUIActivity records that an interactive UI client is actively polling the daemon.
func (m *Manager) TouchUIActivity() {
	m.lastUIActivity.Store(time.Now().Unix())
}

// MarkHeadlessConsumer records that the background headless service is polling /events.
func (m *Manager) MarkHeadlessConsumer() {
	m.headlessConsumerSeen.Store(true)
}

func (m *Manager) isUIActive() bool {
	last := m.lastUIActivity.Load()
	if last > 0 {
		return time.Now().Unix()-last <= 180
	}
	// If no headless consumer has identified itself yet (e.g., unit tests or standalone UI),
	// treat UI as active so presence events stay backward-compatible.
	return !m.headlessConsumerSeen.Load()
}

// WaitEvents returns events with Seq > sinceSeq, waiting up to timeout if none are ready.
func (m *Manager) WaitEvents(ctx context.Context, sinceSeq uint64, timeout time.Duration) (uint64, []Event) {
	// Subscribe before checking the cursor. A concurrent publish either
	// appears in the snapshot or closes this channel.
	m.mu.RLock()
	ch := m.notify
	m.mu.RUnlock()
	if evts, cur, ok := m.eventsSince(sinceSeq); ok {
		return cur, evts
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
	case <-ctx.Done():
	}
	// Never advance the cursor past events racing with timeout/cancellation.
	evts, cur, _ := m.eventsSince(sinceSeq)
	if evts == nil {
		evts = []Event{}
	}
	return cur, evts
}

func (m *Manager) eventsSince(sinceSeq uint64) ([]Event, uint64, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cur := m.seq
	if sinceSeq > cur {
		// Daemon restarted and sequence reset below the client's cursor; force immediate resync.
		out := make([]Event, 0, len(m.events)+1)
		out = append(out, Event{Type: "resync", Seq: cur})
		out = append(out, m.events...)
		return out, cur, true
	}
	if cur <= sinceSeq {
		return nil, cur, false
	}
	var out []Event
	if sinceSeq > 0 && len(m.events) > 0 && m.events[0].Seq > sinceSeq+1 {
		out = append(out, Event{Type: "resync", Seq: m.events[0].Seq - 1})
	}
	for _, ev := range m.events {
		if ev.Seq > sinceSeq {
			out = append(out, ev)
		}
	}
	if out == nil {
		out = []Event{}
	}
	return out, cur, true
}

// ClaimMessageNotification gives the foreground UI and headless service one
// shared delivery decision, including when either consumer starts polling.
func (m *Manager) ClaimMessageNotification(seq uint64, threadID int64, messageID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.events) - 1; i >= 0; i-- {
		event := &m.events[i]
		if event.Seq < seq {
			return false
		}
		if event.Seq != seq {
			continue
		}
		if !event.Notify || event.notificationClaimed || event.Message == nil ||
			event.Message.IsSelf || event.ThreadID != threadID || event.Message.ID != messageID {
			return false
		}
		if thread := m.threads[threadID]; thread != nil && messageReadByWatermark(event.Message.TimestampMs, thread.SelfReadWatermarkMs, thread.Encrypted) {
			return false
		}
		event.notificationClaimed = true
		return true
	}
	return false
}

// messageReadByWatermark reports whether msgTsMs is at or before watermarkMs.
// WhatsApp E2EE timestamps are truncated to whole seconds (.000ms), so when a
// millisecond Lightspeed watermark falls in the same second, keep the E2EE row unread.
func messageReadByWatermark(msgTsMs, watermarkMs int64, isE2EE bool) bool {
	if watermarkMs <= 0 {
		return false
	}
	if isE2EE && msgTsMs > 0 && msgTsMs%1000 == 0 && watermarkMs%1000 != 0 {
		return msgTsMs < (watermarkMs/1000)*1000
	}
	return msgTsMs <= watermarkMs
}

// On success the caller holds m.mu for the validation and subsequent update.
func (m *Manager) lockForLightspeedEvent(source *messagix.Client) bool {
	m.mu.Lock()
	if source != nil && (!m.loggedIn || m.cli != source) {
		m.mu.Unlock()
		return false
	}
	return true
}

func (m *Manager) handleEvent(ctx context.Context, source *messagix.Client, rawEvt any) {
	if SyncTraceEnabled() {
		m.logger.Info().Type("event", rawEvt).Msg("[SYNC_TRACE] LS dispatch")
	}
	switch evt := rawEvt.(type) {
	case *table.LSTable:
		hasChanges := len(evt.LSInsertMessage) > 0 ||
			len(evt.LSUpsertMessage) > 0 ||
			len(evt.LSDeleteThenInsertMessage) > 0 ||
			len(evt.LSDeleteThenInsertThread) > 0 ||
			len(evt.LSUpdateThreadSnippet) > 0 ||
			len(evt.LSUpsertReaction) > 0 ||
			len(evt.LSDeleteReaction) > 0 ||
			len(evt.LSEditMessage) > 0 ||
			len(evt.LSSetPinnedMessage) > 0 ||
			len(evt.LSClearPinnedMessages) > 0 ||
			len(evt.LSDeleteMessage) > 0 ||
			len(evt.LSDeleteThread) > 0 ||
			len(evt.LSMarkThreadRead) > 0 ||
			len(evt.LSMarkThreadReadV2) > 0
		if !m.lockForLightspeedEvent(source) {
			return
		}
		if !hasChanges {
			for _, receipt := range evt.LSUpdateReadReceipt {
				if receipt.ContactId == m.userID {
					hasChanges = true
					break
				}
			}
		}
		cli := m.cli
		cursorResume := messagix.IsLightspeedCursorResume(ctx)
		m.ingestLightspeedTableWithModeLocked(evt, false, messagix.IsUnsolicitedLightspeed(ctx), cursorResume, messagix.IsLightspeedLiveResync(ctx) || cursorResume)
		m.mu.Unlock()
		if cli != nil {
			cli.PostHandlePublishResponse(evt)
		}
		if hasChanges {
			m.schedulePersistCacheSnapshot()
		}
	case *messagix.ConnectedEvent:
		if !m.lockForLightspeedEvent(source) {
			return
		}
		m.connected = true
		m.lastError = ""
		m.mu.Unlock()
		m.publishStatusLockedOut()
		go m.connectE2EE()
		go m.connectRPSignaling()
		go m.backfillMissingAvatars(true)
		go m.backfillMissingSnippets()
		go m.repairCommunityMedia(0)
		go m.fetchPendingPolls()
		go m.resolveCommunityFolders()
		go m.reportPresenceIfVisible()
		go m.connectPresenceStream()
		go m.syncCookiesIfChanged()
	case *messagix.ReconnectedEvent:
		if !m.lockForLightspeedEvent(source) {
			return
		}
		m.connected = true
		m.lastError = ""
		needE2EE := m.e2eeCli == nil
		e2eeBusy := m.e2eeStatus == "reconnecting" || m.e2eeStatus == "connecting" || m.e2eeStatus == "registering"
		needE2EEReconnect := m.e2eeCli != nil && (!m.e2eeConnected || !m.e2eeCli.IsConnected())
		netDropRecent := !m.lastNetDropAt.IsZero() && time.Since(m.lastNetDropAt) < 60*time.Second
		if !needE2EEReconnect && m.e2eeCli != nil && !e2eeBusy &&
			netDropRecent &&
			time.Since(m.lastE2EEKickAt) >= 30*time.Second {
			needE2EEReconnect = true
			m.lastE2EEKickAt = time.Now()
		}
		if netDropRecent {
			m.lastNetDropAt = time.Time{}
		}
		gen := m.sessionGen
		m.logger.Info().Bool("missing", needE2EE).Bool("busy", e2eeBusy).
			Bool("restarting", needE2EEReconnect).Bool("network_drop", netDropRecent).
			Msg("E2EE check on Messenger reconnect")
		needRTC := m.rtcSock == nil
		needPresence := m.presenceSock == nil
		presenceSock := m.presenceSock
		kickPresence := m.presenceSock != nil && (m.presenceStream == nil || netDropRecent)
		kickRTC := m.rtcSock != nil && (m.rtcStream == nil || netDropRecent)
		m.mu.Unlock()
		m.publishStatusLockedOut()
		go m.reportPresenceIfVisible()
		if needPresence {
			go m.connectPresenceStream()
		} else if kickPresence && presenceSock != nil {
			presenceSock.ForceReconnect()
		}
		if needE2EE {
			go m.connectE2EE()
		} else if needE2EEReconnect {
			go m.ReconnectE2EE()
		}
		time.AfterFunc(15*time.Second, func() {
			m.mu.RLock()
			defer m.mu.RUnlock()
			if m.sessionGen != gen || !m.loggedIn || !m.connected {
				return
			}
			socket := m.e2eeCli != nil && m.e2eeCli.IsConnected()
			auth := m.e2eeCli != nil && m.e2eeCli.IsLoggedIn()
			level := zerolog.InfoLevel
			if !socket || !auth || !m.e2eeConnected {
				level = zerolog.WarnLevel
			}
			m.logger.WithLevel(level).Bool("socket", socket).Bool("authenticated", auth).
				Bool("manager_connected", m.e2eeConnected).Msg("E2EE state 15s after Messenger reconnect")
		})
		if needRTC {
			go m.connectRPSignaling()
		} else if kickRTC {
			m.kickRPSignaling()
		}
		go m.fetchPendingPolls()
		go m.resolveCommunityFolders()
		go m.syncCookiesIfChanged()
	case *messagix.TransientDisconnectEvent:
		errStr := ""
		if evt.Err != nil {
			errStr = evt.Err.Error()
		}
		if !m.lockForLightspeedEvent(source) {
			return
		}
		m.connected = false
		m.lastError = errStr
		if isNetworkDropError(errStr) {
			m.lastNetDropAt = time.Now()
		}
		m.mu.Unlock()
		m.publishStatusLockedOut()
	case *messagix.PermanentErrorEvent:
		errStr := ""
		if evt.Err != nil {
			errStr = evt.Err.Error()
		}
		isAuthBlock := errors.Is(evt.Err, httpclient.ErrTokenInvalidated) ||
			errors.Is(evt.Err, httpclient.ErrTokenInvalidatedRedirect) ||
			errors.Is(evt.Err, httpclient.ErrCheckpointRequired) ||
			errors.Is(evt.Err, httpclient.ErrChallengeRequired) ||
			errors.Is(evt.Err, httpclient.ErrConsentRequired) ||
			errors.Is(evt.Err, httpclient.ErrAccountSuspended)
		if isAuthBlock {
			m.tripAuthCircuitBreaker(errStr, source)
			return
		}
		if !m.lockForLightspeedEvent(source) {
			return
		}
		m.connected = false
		m.lastError = errStr
		m.mu.Unlock()
		m.publishStatusLockedOut()
	}
}

func (m *Manager) publishStatusLockedOut() {
	st := m.Status()
	m.mu.Lock()
	m.pushEventLocked(Event{Type: "status", Status: &st})
	m.mu.Unlock()
}

func (m *Manager) pushEventLocked(ev Event) {
	if (ev.Type == "typing" || ev.Type == "media_progress") && !m.isUIActive() {
		return
	}
	if ev.Thread != nil {
		cp := *ev.Thread
		cp.PeerNickname = m.resolvePeerNicknameLocked(ev.Thread)
		cp.Snippet = m.threadPreviewLocked(&cp)
		ev.Thread = &cp
	}
	if ev.Message != nil && ev.Message.SenderID != 0 {
		if nicks := m.threadNicknames[ev.Message.ThreadID]; len(nicks) > 0 {
			cp := cloneMessage(ev.Message)
			cp.SenderNickname = nicks[cp.SenderID]
			ev.Message = &cp
		}
	}
	m.seq++
	ev.Seq = m.seq
	if SyncTraceEnabled() && ev.Message != nil {
		m.logger.Info().Str("ref", syncRef(ev.Message.ID)).Uint64("seq", ev.Seq).
			Str("event", ev.Type).Bool("self", ev.Message.IsSelf).Bool("notify", ev.Notify).Msg("[SYNC_TRACE] event queued")
	}
	m.events = append(m.events, ev)
	if len(m.events) > maxBufferedEvents {
		m.events = m.events[len(m.events)-maxBufferedEvents:]
	}
	close(m.notify)
	m.notify = make(chan struct{})
}

func (m *Manager) addThreadParticipantLocked(threadKey, contactID int64) {
	if threadKey <= 0 || contactID <= 0 || contactID == m.userID {
		return
	}
	cur := m.threadParticipants[threadKey]
	if slices.Contains(cur, contactID) {
		return
	}
	m.threadParticipants[threadKey] = append(cur, contactID)
	if m.contactOnline[contactID] {
		if th := m.threads[threadKey]; th != nil && th.ThreadType != 6 && th.ThreadType != 17 && !th.Online {
			th.Online = true
			cp := *th
			m.pushEventLocked(Event{Type: "thread_update", Thread: &cp})
		}
	}
}

func (m *Manager) groupParticipantCandidatesLocked(threadID int64) []int64 {
	var out []int64
	seen := make(map[int64]bool)
	for _, pid := range m.threadParticipants[threadID] {
		if pid != 0 && pid != m.userID && !seen[pid] {
			seen[pid] = true
			out = append(out, pid)
		}
	}
	for _, msg := range m.messages[threadID] {
		if msg != nil && msg.SenderID != 0 && msg.SenderID != m.userID && !seen[msg.SenderID] {
			seen[msg.SenderID] = true
			out = append(out, msg.SenderID)
			if len(out) >= 4 {
				break
			}
		}
	}
	return out
}

func (m *Manager) ensureGroupPlaceholderLocked(threadID int64, isInitial bool) {
	th, ok := m.threads[threadID]
	if !ok || m.threadCustomPic[threadID] || th.AvatarPath != "" {
		return
	}
	dir := m.mediaDir()
	mockPath := findCachedMedia(dir, "grp_mock_v1")
	if mockPath == "" {
		pngBytes, err := buildGroupPlaceholderPNG()
		if err != nil {
			return
		}
		saved, err := saveMediaBytes(dir, "grp_mock_v1", "image/png", pngBytes)
		if err != nil {
			return
		}
		mockPath = saved
	}
	sqMockPath := squareAvatarFilePath(dir, "grp_mock_v1")
	if sqInfo, sqErr := os.Stat(sqMockPath); sqErr != nil || sqInfo.Size() == 0 {
		if sqBytes, err := buildGroupPlaceholderSquarePNG(); err == nil {
			_, _ = writeMediaAtomic(dir, mediaFileBase("grp_mock_v1")+"_sq.png", sqBytes)
		}
	}
	delete(m.threadAvatarURL, threadID)
	th.AvatarPath = mockPath
	if !isInitial {
		cp := *th
		m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	}
}

func (m *Manager) refreshGroupCollage(threadID int64) {
	m.mu.RLock()
	if !m.loggedIn || m.threadCustomPic[threadID] {
		m.mu.RUnlock()
		return
	}
	th := m.threads[threadID]
	if th == nil || table.ThreadType(th.ThreadType).IsOneToOne() {
		m.mu.RUnlock()
		return
	}
	pids := m.groupParticipantCandidatesLocked(threadID)
	memberCount := int(th.MemberCount)
	if n := len(m.threadParticipants[threadID]) + 1; n > memberCount {
		memberCount = n
	}
	if n := len(pids) + 1; n > memberCount {
		memberCount = n
	}
	var candLists [][]string
	for _, pid := range pids {
		if urls := m.contactAvatars[pid]; len(urls) > 0 {
			candLists = append(candLists, append([]string(nil), urls...))
			if len(candLists) >= 3 {
				break
			}
		}
	}
	m.mu.RUnlock()

	if len(candLists) < 2 {
		m.mu.Lock()
		prev := ""
		if t := m.threads[threadID]; t != nil {
			prev = t.AvatarPath
		}
		m.ensureGroupPlaceholderLocked(threadID, false)
		changed := m.threads[threadID] != nil && m.threads[threadID].AvatarPath != prev
		m.mu.Unlock()
		if changed {
			m.schedulePersistCacheSnapshot()
		}
		return
	}

	var paths []string
	for _, urls := range candLists {
		var lp string
		for _, rawURL := range urls {
			lp = m.downloadHTTPImage(context.Background(), rawURL, "", "avatar-"+rawURL)
			if lp != "" {
				break
			}
		}
		if lp != "" {
			paths = append(paths, lp)
		}
	}
	if len(paths) < 2 {
		m.mu.Lock()
		prev := ""
		if t := m.threads[threadID]; t != nil {
			prev = t.AvatarPath
		}
		m.ensureGroupPlaceholderLocked(threadID, false)
		changed := m.threads[threadID] != nil && m.threads[threadID].AvatarPath != prev
		m.mu.Unlock()
		if changed {
			m.schedulePersistCacheSnapshot()
		}
		return
	}

	dir := m.mediaDir()
	colKey := fmt.Sprintf("grp_col_v2_%d_%d_%s_%s", threadID, memberCount, filepath.Base(paths[0]), filepath.Base(paths[1]))
	colPath := findCachedMedia(dir, colKey)
	if colPath == "" {
		pngBytes, err := buildGroupCollagePNG(paths[0], paths[1])
		if err != nil {
			m.logger.Warn().Err(err).Int64("thread_id", threadID).Msg("Build group collage failed")
			return
		}
		saved, err := saveMediaBytes(dir, colKey, "image/png", pngBytes)
		if err != nil {
			m.logger.Warn().Err(err).Int64("thread_id", threadID).Msg("Save group collage failed")
			return
		}
		colPath = saved
	}
	sqUpdated := false
	sqPath := squareAvatarFilePath(dir, colKey)
	if sqInfo, sqErr := os.Stat(sqPath); sqErr != nil || sqInfo.Size() == 0 {
		if sqBytes, err := buildGroupCollageSquarePNG(paths, memberCount); err == nil {
			if _, err := writeMediaAtomic(dir, mediaFileBase(colKey)+"_sq.png", sqBytes); err == nil {
				sqUpdated = true
			}
		}
	}

	m.mu.Lock()
	if !m.loggedIn || m.threadCustomPic[threadID] {
		m.mu.Unlock()
		return
	}
	curTh, ok := m.threads[threadID]
	if !ok || (curTh.AvatarPath == colPath && !sqUpdated) {
		m.mu.Unlock()
		return
	}
	curTh.AvatarPath = colPath
	cp := *curTh
	m.pushEventLocked(Event{Type: "thread_update", ThreadID: curTh.ID, Thread: &cp})
	m.mu.Unlock()
	m.schedulePersistCacheSnapshot()
}

func (m *Manager) ingestTaskTable(tbl *table.LSTable) {
	if tbl == nil {
		return
	}
	m.mu.Lock()
	m.ingestTableLocked(tbl, false)
	m.mu.Unlock()
	m.schedulePersistCacheSnapshot()
}

var (
	backfillInitialDelay = 10 * time.Second
	backfillStepDelay    = 1500 * time.Millisecond
)

func (m *Manager) backfillMissingAvatars(_ bool) {
	m.avatarBackfillMu.Lock()
	defer m.avatarBackfillMu.Unlock()

	if backfillInitialDelay > 0 {
		time.Sleep(backfillInitialDelay)
	}

	m.mu.RLock()
	cli := m.cli
	loggedIn := m.loggedIn
	connected := m.connected
	authBlocked := m.authBlocked
	selfID := m.userID
	var cachedSelfURLs []string
	var triedSelf bool
	needSelfAvatar := selfID > 0 && m.userAvatarPath == ""
	if needSelfAvatar {
		cachedSelfURLs = m.contactAvatars[selfID]
		triedSelf = m.avatarLookupsTried[selfID]
	}
	m.mu.RUnlock()
	if authBlocked || !loggedIn || !connected || cli == nil {
		return
	}
	// Backfill square BBM variants for already-cached group placeholder & collage avatars.
	dir := m.mediaDir()
	if findCachedMedia(dir, "grp_mock_v1") != "" {
		sqMockPath := squareAvatarFilePath(dir, "grp_mock_v1")
		if sqInfo, sqErr := os.Stat(sqMockPath); sqErr != nil || sqInfo.Size() == 0 {
			if sqBytes, err := buildGroupPlaceholderSquarePNG(); err == nil {
				_, _ = writeMediaAtomic(dir, mediaFileBase("grp_mock_v1")+"_sq.png", sqBytes)
			}
		}
	}
	var sqGroupBackfill []int64
	m.mu.RLock()
	for tid, th := range m.threads {
		if th == nil || m.threadCustomPic[tid] || !strings.Contains(th.AvatarPath, "grp_col_") {
			continue
		}
		stem := strings.TrimSuffix(th.AvatarPath, filepath.Ext(th.AvatarPath))
		sqInfo, sqErr := os.Stat(stem + "_sq.png")
		if sqErr != nil || sqInfo.Size() == 0 || !strings.Contains(th.AvatarPath, "grp_col_v2_") {
			sqGroupBackfill = append(sqGroupBackfill, tid)
		}
	}
	m.mu.RUnlock()
	for _, tid := range sqGroupBackfill {
		m.refreshGroupCollage(tid)
	}
	if needSelfAvatar {
		if len(cachedSelfURLs) > 0 {
			m.mu.Lock()
			if m.loggedIn && m.userID == selfID {
				m.queueSelfAvatarLocked(cachedSelfURLs)
			}
			m.mu.Unlock()
		} else if !triedSelf {
			m.mu.Lock()
			m.avatarLookupsTried[selfID] = true
			m.mu.Unlock()
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			tbl, err := cli.ExecuteTasks(ctx, &socket.GetContactsFullTask{ContactID: selfID})
			cancel()
			if err == nil {
				m.ingestTaskTable(tbl)
			}
		}
	}

	m.mu.Lock()
	if m.authBlocked || !m.loggedIn || m.cli != cli {
		m.mu.Unlock()
		return
	}
	ordered := m.sortedThreadsLocked()
	var targets []Thread
	for _, th := range ordered {
		if m.avatarLookupsTried[th.ID] {
			continue
		}
		isDM := table.ThreadType(th.ThreadType).IsOneToOne() || th.ThreadType == 0
		if isDM {
			if th.AvatarPath != "" {
				continue
			}
		} else {
			if m.threadCustomPic[th.ID] || strings.HasPrefix(filepath.Base(th.AvatarPath), "grp_col_") {
				continue
			}
		}
		m.avatarLookupsTried[th.ID] = true
		targets = append(targets, th)
		if len(targets) >= 8 {
			break
		}
	}
	m.mu.Unlock()

	m.logger.Info().Int("targets", len(targets)).Msg("Avatar backfill: resolving missing threads")

	for i, th := range targets {
		m.mu.RLock()
		stillOK := !m.authBlocked && m.loggedIn && m.connected && m.cli == cli
		curTh := m.threads[th.ID]
		isDM := curTh != nil && (table.ThreadType(curTh.ThreadType).IsOneToOne() || curTh.ThreadType == 0)
		doneDM := isDM && curTh.AvatarPath != ""
		doneGrp := curTh != nil && !isDM && (m.threadCustomPic[th.ID] || strings.HasPrefix(filepath.Base(curTh.AvatarPath), "grp_col_"))
		m.mu.RUnlock()
		if !stillOK {
			return
		}
		if doneDM || doneGrp {
			continue
		}
		if i > 0 && backfillStepDelay > 0 {
			time.Sleep(backfillStepDelay)
		}

		if isDM {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			tbl, err := cli.ExecuteTasks(ctx, &socket.GetContactsFullTask{ContactID: th.ID})
			cancel()
			if err != nil {
				m.logger.Warn().Err(err).Int64("contact_id", th.ID).Msg("Avatar backfill: GetContactsFullTask failed, stopping batch")
				return
			}
			m.ingestTaskTable(tbl)
			continue
		}

		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		tbl, err := cli.ExecuteTasks(ctx, &socket.FetchAdditionalThreadData{ThreadKey: th.ID})
		cancel()
		if err != nil {
			m.logger.Warn().Err(err).Int64("thread_id", th.ID).Msg("Avatar backfill: FetchAdditionalThreadData failed, stopping batch")
			return
		}
		m.ingestTaskTable(tbl)

		m.mu.RLock()
		hasCustom := m.threadCustomPic[th.ID]
		pids := m.groupParticipantCandidatesLocked(th.ID)
		var fetchPIDs []int64
		for _, pid := range pids {
			if len(m.contactAvatars[pid]) == 0 {
				fetchPIDs = append(fetchPIDs, pid)
			}
			if len(fetchPIDs) >= 2 {
				break
			}
		}
		m.mu.RUnlock()
		if hasCustom {
			continue
		}

		for _, pid := range fetchPIDs {
			pCtx, pCancel := context.WithTimeout(context.Background(), 8*time.Second)
			pTbl, pErr := cli.ExecuteTasks(pCtx, &socket.GetContactsFullTask{ContactID: pid})
			pCancel()
			if pErr == nil {
				m.ingestTaskTable(pTbl)
			}
		}
		m.refreshGroupCollage(th.ID)
	}
}

func (m *Manager) collectSnippetBackfillTargetsLocked(maxTargets int) []Thread {
	hasHistDev := m.historyDevice != nil && m.historyDevice.ID != ""
	ordered := m.sortedThreadsLocked()
	var targets []Thread
	for _, th := range ordered {
		if strings.TrimSpace(th.Snippet) != "" {
			continue
		}
		if m.snippetBackfillTried[th.ID] || len(m.messages[th.ID]) > 0 {
			continue
		}
		if th.Encrypted && !hasHistDev {
			continue
		}
		m.snippetBackfillTried[th.ID] = true
		targets = append(targets, th)
		if maxTargets > 0 && len(targets) >= maxTargets {
			break
		}
	}
	return targets
}

func (m *Manager) backfillMissingSnippets() {
	m.snippetBackfillMu.Lock()
	defer m.snippetBackfillMu.Unlock()

	if backfillInitialDelay > 0 {
		time.Sleep(backfillInitialDelay)
	}

	m.mu.RLock()
	cli := m.cli
	loggedIn := m.loggedIn
	connected := m.connected
	authBlocked := m.authBlocked
	m.mu.RUnlock()
	if authBlocked || !loggedIn || !connected || cli == nil {
		return
	}

	m.mu.Lock()
	if m.authBlocked || !m.loggedIn || m.cli != cli {
		m.mu.Unlock()
		return
	}
	targets := m.collectSnippetBackfillTargetsLocked(5)
	m.mu.Unlock()
	if len(targets) == 0 {
		return
	}

	m.logger.Info().Int("targets", len(targets)).Msg("Snippet backfill: loading previews for empty threads")
	updatedAny := false
	for i, th := range targets {
		m.mu.RLock()
		stillOK := !m.authBlocked && m.loggedIn && m.connected && m.cli == cli
		curTh := m.threads[th.ID]
		alreadyHasSnippet := curTh == nil || strings.TrimSpace(curTh.Snippet) != ""
		m.mu.RUnlock()
		if !stillOK {
			break
		}
		if alreadyHasSnippet {
			continue
		}

		if curTh.Encrypted {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			_, _, _ = m.loadEncryptedHistory(ctx, th.ID, curTh, false)
			cancel()
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			_, _, _ = m.LoadHistory(ctx, th.ID)
			cancel()
		}

		m.mu.Lock()
		if cur := m.threads[th.ID]; cur != nil {
			if strings.TrimSpace(cur.Snippet) == "" {
				cur.Snippet = m.latestMessageSnippetLocked(th.ID)
			}
			if strings.TrimSpace(cur.Snippet) != "" {
				updatedAny = true
				cp := *cur
				m.pushEventLocked(Event{Type: "thread_update", ThreadID: cur.ID, Thread: &cp})
			}
		}
		m.mu.Unlock()

		if i+1 < len(targets) && backfillStepDelay > 0 {
			time.Sleep(backfillStepDelay)
		}
	}
	if updatedAny {
		m.schedulePersistCacheSnapshot()
	}
}

func (m *Manager) mapThreadKeyLocked(key int64) int64 {
	if mapped, ok := m.waThreadMap[key]; ok && mapped > 0 {
		return mapped
	}
	return key
}

func (m *Manager) migrateThreadKeyLocked(fbKey, waKey int64) {
	if fbKey == 0 || waKey == 0 || fbKey == waKey {
		return
	}
	if oldTh, ok := m.threads[fbKey]; ok {
		if _, exists := m.threads[waKey]; !exists {
			oldTh.ID = waKey
			m.threads[waKey] = oldTh
		}
		delete(m.threads, fbKey)
	}
	if avURL, ok := m.threadAvatarURL[fbKey]; ok {
		if m.threadAvatarURL[waKey] == "" {
			m.threadAvatarURL[waKey] = avURL
		}
		delete(m.threadAvatarURL, fbKey)
	}
	if pids, ok := m.threadParticipants[fbKey]; ok {
		for _, pid := range pids {
			m.addThreadParticipantLocked(waKey, pid)
		}
		delete(m.threadParticipants, fbKey)
	}
	if admins, ok := m.threadAdmins[fbKey]; ok {
		if m.threadAdmins[waKey] == nil {
			m.threadAdmins[waKey] = admins
		}
		delete(m.threadAdmins, fbKey)
	}
	if nicks, ok := m.threadNicknames[fbKey]; ok {
		if m.threadNicknames[waKey] == nil {
			m.threadNicknames[waKey] = nicks
		}
		delete(m.threadNicknames, fbKey)
	}
	if reads, ok := m.threadReadMs[fbKey]; ok {
		if m.threadReadMs[waKey] == nil {
			m.threadReadMs[waKey] = reads
		}
		delete(m.threadReadMs, fbKey)
	}
	if delivs, ok := m.threadDeliveredMs[fbKey]; ok {
		if m.threadDeliveredMs[waKey] == nil {
			m.threadDeliveredMs[waKey] = delivs
		}
		delete(m.threadDeliveredMs, fbKey)
	}
	if m.threadCustomPic[fbKey] {
		m.threadCustomPic[waKey] = true
		delete(m.threadCustomPic, fbKey)
	}
	if oldMsgs, ok := m.messages[fbKey]; ok {
		if m.msgSeen == nil {
			m.msgSeen = make(map[int64]map[string]struct{})
		}
		dstSeen := m.msgSeen[waKey]
		if dstSeen == nil {
			dstSeen = make(map[string]struct{}, len(m.messages[waKey])+len(oldMsgs))
			for _, existing := range m.messages[waKey] {
				if existing != nil && existing.ID != "" {
					dstSeen[existing.ID] = struct{}{}
				}
			}
			m.msgSeen[waKey] = dstSeen
		}
		dst := m.messages[waKey]
		for _, msg := range oldMsgs {
			if msg == nil {
				continue
			}
			msg.ThreadID = waKey
			if msg.ID != "" {
				if _, dup := dstSeen[msg.ID]; dup {
					continue
				}
				dstSeen[msg.ID] = struct{}{}
			}
			dst = append(dst, msg)
		}
		sort.Slice(dst, func(i, j int) bool {
			if dst[i].TimestampMs != dst[j].TimestampMs {
				return dst[i].TimestampMs < dst[j].TimestampMs
			}
			return dst[i].ID < dst[j].ID
		})
		m.messages[waKey] = dst
		delete(m.messages, fbKey)
	}
	delete(m.msgSeen, fbKey)
	m.pushEventLocked(Event{Type: "thread_migrated", ThreadID: waKey, FromThreadID: fbKey})
	if th, ok := m.threads[waKey]; ok && th != nil {
		cp := *th
		m.pushEventLocked(Event{Type: "thread_update", ThreadID: waKey, Thread: &cp})
	}
}

func uniqueNonEmpty(vals ...string) []string {
	var out []string
	seen := make(map[string]bool, len(vals))
	for _, v := range vals {
		if v == "" || strings.HasPrefix(v, "/messaging/lightspeed/media_fallback/") || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func (m *Manager) applyContactAvatarLocked(contactID int64, urls []string) {
	if contactID == 0 || len(urls) == 0 {
		return
	}
	var prevPrimary string
	if prev := m.contactAvatars[contactID]; len(prev) > 0 {
		prevPrimary = prev[0]
	}
	m.contactAvatars[contactID] = urls
	if m.userID > 0 && contactID == m.userID {
		m.queueSelfAvatarLocked(urls)
	}

	targets := []int64{contactID}
	if mapped := m.mapThreadKeyLocked(contactID); mapped != contactID {
		targets = append(targets, mapped)
	}
	for _, tid := range targets {
		if th, ok := m.threads[tid]; ok {
			curURL := m.threadAvatarURL[tid]
			if curURL == "" || curURL == prevPrimary || th.AvatarPath == "" {
				m.queueThreadAvatarLocked(th, urls)
			}
		}
	}
	for tid, pids := range m.threadParticipants {
		if slices.Contains(pids, contactID) && !m.threadCustomPic[tid] {
			if th, ok := m.threads[tid]; ok && !strings.HasPrefix(filepath.Base(th.AvatarPath), "grp_col_") {
				go m.refreshGroupCollage(tid)
			}
		}
	}
}

func (m *Manager) queueThreadAvatarLocked(th *Thread, urls []string) {
	if th == nil || th.ID <= 0 || len(urls) == 0 {
		return
	}
	primary := urls[0]
	if m.threadAvatarURL[th.ID] == primary && th.AvatarPath != "" {
		return
	}
	m.threadAvatarURL[th.ID] = primary
	dir := m.mediaDir()
	for _, rawURL := range urls {
		if cached := findCachedMedia(dir, "avatar-circ-"+rawURL); cached != "" {
			if th.AvatarPath != cached {
				th.AvatarPath = cached
				if m.loggedIn {
					cp := *th
					m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
				}
			}
			return
		}
	}
	flightKey := fmt.Sprintf("%d:%s", th.ID, primary)
	if m.avatarInFlight[flightKey] {
		return
	}
	m.avatarInFlight[flightKey] = true
	cpURLs := append([]string(nil), urls...)
	go m.asyncDownloadThreadAvatar(th.ID, cpURLs, flightKey)
}

func (m *Manager) asyncDownloadThreadAvatar(threadID int64, urls []string, flightKey string) {
	defer func() {
		m.mu.Lock()
		delete(m.avatarInFlight, flightKey)
		m.mu.Unlock()
	}()

	if m.avatarSem != nil {
		m.avatarSem <- struct{}{}
		defer func() { <-m.avatarSem }()
	}

	var localPath string
	backoffs := []time.Duration{0, 1500 * time.Millisecond, 4 * time.Second}
	for attempt, wait := range backoffs {
		if attempt > 0 {
			time.Sleep(wait)
		}
		m.mu.RLock()
		loggedIn := m.loggedIn
		m.mu.RUnlock()
		if !loggedIn {
			return
		}
		for _, rawURL := range urls {
			localPath = m.downloadCircleAvatar(context.Background(), rawURL, "avatar-circ-"+rawURL)
			if localPath != "" {
				break
			}
		}
		if localPath != "" {
			break
		}
	}
	if localPath == "" {
		m.logger.Warn().Int64("thread_id", threadID).Int("candidates", len(urls)).Msg("Thread avatar download failed")
		m.mu.Lock()
		if len(urls) > 0 && m.threadAvatarURL[threadID] == urls[0] {
			delete(m.threadAvatarURL, threadID)
		}
		m.mu.Unlock()
		return
	}

	m.mu.Lock()
	if !m.loggedIn || len(urls) == 0 || m.threadAvatarURL[threadID] != urls[0] {
		m.mu.Unlock()
		return
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return
	}
	if th.AvatarPath == localPath {
		m.mu.Unlock()
		return
	}
	th.AvatarPath = localPath
	cp := *th
	m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()
}

func (m *Manager) queueSelfAvatarLocked(urls []string) {
	if m.userID <= 0 || len(urls) == 0 {
		return
	}
	primary := urls[0]
	if m.userAvatarURL == primary && m.userAvatarPath != "" {
		return
	}
	m.userAvatarURL = primary
	dir := m.mediaDir()
	for _, rawURL := range urls {
		if cached := findCachedMedia(dir, "avatar-circ-"+rawURL); cached != "" {
			m.userAvatarPath = cached
			return
		}
	}
	flightKey := fmt.Sprintf("self:%d:%s", m.userID, primary)
	if m.avatarInFlight[flightKey] {
		return
	}
	m.avatarInFlight[flightKey] = true
	cpURLs := append([]string(nil), urls...)
	go m.asyncDownloadSelfAvatar(cpURLs, flightKey)
}

func (m *Manager) asyncDownloadSelfAvatar(urls []string, flightKey string) {
	defer func() {
		m.mu.Lock()
		delete(m.avatarInFlight, flightKey)
		m.mu.Unlock()
	}()

	if m.avatarSem != nil {
		m.avatarSem <- struct{}{}
		defer func() { <-m.avatarSem }()
	}

	var localPath string
	for _, rawURL := range urls {
		localPath = m.downloadCircleAvatar(context.Background(), rawURL, "avatar-circ-"+rawURL)
		if localPath != "" {
			break
		}
	}
	if localPath == "" {
		m.mu.Lock()
		if len(urls) > 0 && m.userAvatarURL == urls[0] {
			m.userAvatarURL = ""
		}
		m.mu.Unlock()
		return
	}

	m.mu.Lock()
	if !m.loggedIn || len(urls) == 0 || m.userAvatarURL != urls[0] || m.userAvatarPath == localPath {
		m.mu.Unlock()
		return
	}
	m.userAvatarPath = localPath
	m.mu.Unlock()
	m.publishStatusLockedOut()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func (m *Manager) setContactNameLocked(contactID int64, name string, publish bool) {
	name = strings.TrimSpace(name)
	if contactID == 0 || name == "" {
		return
	}
	m.contacts[contactID] = name
	if th, ok := m.threads[contactID]; ok && (th.Name == "" || strings.HasPrefix(th.Name, "Thread ")) {
		th.Name = name
	}
	idStr := strconv.FormatInt(contactID, 10)
	for tid, msgs := range m.messages {
		for _, msg := range msgs {
			if msg == nil || msg.SenderID != contactID {
				continue
			}
			if msg.SenderName == "" || msg.SenderName == idStr {
				msg.SenderName = name
				if publish {
					cp := cloneMessage(msg)
					m.pushEventLocked(Event{Type: "message", ThreadID: tid, Message: &cp})
				}
			}
		}
	}
}

func (m *Manager) resolveUnknownSenders(threadID int64) {
	if threadID <= 0 {
		return
	}
	m.mu.Lock()
	// Backfill any already-known contact names on cached messages first.
	for _, msg := range m.messages[threadID] {
		if msg == nil || msg.SenderID <= 0 {
			continue
		}
		idStr := strconv.FormatInt(msg.SenderID, 10)
		if name := m.contacts[msg.SenderID]; name != "" && (msg.SenderName == "" || msg.SenderName == idStr) {
			msg.SenderName = name
			cp := cloneMessage(msg)
			m.pushEventLocked(Event{Type: "message", ThreadID: threadID, Message: &cp})
		}
	}
	if !m.connected || m.cli == nil {
		m.mu.Unlock()
		return
	}
	cli := m.cli
	var parentID int64
	if th := m.threads[threadID]; th != nil && th.ParentThreadKey > 0 && !m.communityMembersTried[th.ParentThreadKey] {
		parentID = th.ParentThreadKey
		m.communityMembersTried[parentID] = true
	}
	var missing []int64
	seen := make(map[int64]bool)
	for _, msg := range m.messages[threadID] {
		if msg == nil || msg.IsSelf || msg.SenderID <= 0 {
			continue
		}
		sid := msg.SenderID
		if seen[sid] || m.contacts[sid] != "" || m.contactFetchTried[sid] {
			continue
		}
		seen[sid] = true
		m.contactFetchTried[sid] = true
		missing = append(missing, sid)
		if len(missing) >= 16 {
			break
		}
	}
	m.mu.Unlock()

	if parentID == 0 && len(missing) == 0 {
		return
	}

	go func(tid, cid int64, ids []int64) {
		resolved := 0
		if cid > 0 {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			resp, err := cli.ExecuteTasks(ctx, &socket.FetchCommunityMemberList{
				CommunityID:     cid,
				Roles:           []int{0},
				FetchAdminsOnly: 0,
				Source:          7,
				ThreadKey:       tid,
				ThreadRoles:     []int{},
				RequestID:       methods.GenerateEpochID(),
			})
			cancel()
			if err != nil {
				m.logger.Warn().Err(err).Int64("community_id", cid).Int64("thread_id", tid).Msg("FetchCommunityMemberList failed")
				m.mu.Lock()
				delete(m.communityMembersTried, cid)
				m.mu.Unlock()
			} else if resp != nil {
				m.logger.Info().
					Int64("community_id", cid).
					Int("inserted", len(resp.LSInsertCommunityMember)).
					Int("upserted", len(resp.LSUpdateOrInsertCommunityMember)).
					Int("contacts", len(resp.LSDeleteThenInsertContact)).
					Msg("FetchCommunityMemberList completed")
				m.mu.Lock()
				m.ingestTableLocked(resp, false)
				m.mu.Unlock()
				resolved += len(resp.LSInsertCommunityMember) + len(resp.LSUpdateOrInsertCommunityMember) + len(resp.LSDeleteThenInsertContact)
			}
		}

		for _, id := range ids {
			m.mu.RLock()
			alreadyKnown := m.contacts[id] != ""
			m.mu.RUnlock()
			if alreadyKnown {
				resolved++
				continue
			}

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			resp, err := cli.ExecuteTasks(ctx, &socket.GetContactsFullTask{ContactID: id})
			cancel()
			if err != nil {
				m.logger.Warn().Err(err).Int64("contact_id", id).Msg("GetContactsFullTask failed")
				m.mu.Lock()
				delete(m.contactFetchTried, id)
				m.mu.Unlock()
				continue
			}
			if resp != nil {
				m.mu.Lock()
				m.ingestTableLocked(resp, false)
				resolvedNow := m.contacts[id] != ""
				m.mu.Unlock()
				if resolvedNow {
					resolved++
				}
			}
		}

		if resolved > 0 {
			m.logger.Info().Int64("thread_id", tid).Int("resolved", resolved).Int("requested", len(ids)).Msg("Resolved community/group sender names")
			m.schedulePersistCacheSnapshot()
		}
	}(threadID, parentID, missing)
}

func (m *Manager) ingestTableLocked(tbl *table.LSTable, isInitial bool) {
	m.ingestTableDeliveryLocked(tbl, isInitial, false)
}

func (m *Manager) ingestTableDeliveryLocked(tbl *table.LSTable, isInitial, push bool) {
	m.ingestLightspeedTableLocked(tbl, isInitial, push, false)
}

func (m *Manager) ingestLightspeedTableLocked(tbl *table.LSTable, isInitial, push, catchup bool) {
	m.ingestLightspeedTableWithModeLocked(tbl, isInitial, push, catchup, false)
}

func (m *Manager) ingestLightspeedTableWithModeLocked(tbl *table.LSTable, isInitial, push, catchup, liveResync bool) {
	if SyncTraceEnabled() {
		start, seq := time.Now(), m.seq
		defer func() {
			m.logger.Info().Bool("initial", isInitial).Uint64("session", m.sessionGen).
				Int("insert", len(tbl.LSInsertMessage)).Int("upsert", len(tbl.LSUpsertMessage)).
				Int("replace", len(tbl.LSDeleteThenInsertMessage)).Int("delete", len(tbl.LSDeleteMessage)).
				Int("ranges", len(tbl.LSInsertNewMessageRange)).Int("threads", len(tbl.LSDeleteThenInsertThread)).
				Int("receipts", len(tbl.LSUpdateReadReceipt)).Uint64("events", m.seq-seq).
				Int64("elapsed_ms", time.Since(start).Milliseconds()).Msg("[SYNC_TRACE] LS applied")
		}()
	}
	for _, c := range tbl.LSDeleteThenInsertContact {
		if c.Id == m.userID && strings.TrimSpace(c.Username) != "" {
			m.userUsername = strings.TrimSpace(c.Username)
		}
		m.setContactNameLocked(c.Id, c.Name, !isInitial)
		m.applyContactAvatarLocked(c.Id, uniqueNonEmpty(c.ProfilePictureUrl, c.ProfilePictureFallbackUrl, c.ProfilePictureLargeUrl, c.ProfilePictureLargeFallbackUrl))
	}
	for _, c := range tbl.LSVerifyContactRowExists {
		if c.ContactId == m.userID && strings.TrimSpace(c.GetUsername()) != "" {
			m.userUsername = strings.TrimSpace(c.GetUsername())
		}
		m.setContactNameLocked(c.ContactId, c.Name, !isInitial)
		m.applyContactAvatarLocked(c.ContactId, uniqueNonEmpty(c.ProfilePictureUrl, c.ProfilePictureFallbackUrl))
	}
	for _, c := range tbl.LSInsertCommunityMember {
		name := firstNonEmpty(c.Name, c.Nickname, c.FirstName)
		m.setContactNameLocked(c.ContactID, name, !isInitial)
		m.applyContactAvatarLocked(c.ContactID, uniqueNonEmpty(c.ProfilePictureURL, c.ProfilePictureURLFallback))
	}
	for _, c := range tbl.LSUpdateOrInsertCommunityMember {
		name := firstNonEmpty(c.Name, c.Nickname, c.FirstName)
		m.setContactNameLocked(c.ContactID, name, !isInitial)
		m.applyContactAvatarLocked(c.ContactID, uniqueNonEmpty(c.ProfilePictureURL, c.ProfilePictureURLFallback))
	}

	for _, jid := range tbl.LSUpdateThreadAuthorityAndMappingWithOTIDFromJID {
		if jid.ThreadKey != 0 && jid.ThreadJID != 0 {
			m.waThreadMap[jid.ThreadKey] = jid.ThreadJID
			m.migrateThreadKeyLocked(jid.ThreadKey, jid.ThreadJID)
		}
	}
	for _, jid := range tbl.LSVerifyHybridThreadExists {
		if jid.ThreadKey != 0 && jid.ThreadJID != 0 {
			m.waThreadMap[jid.ThreadKey] = jid.ThreadJID
			m.migrateThreadKeyLocked(jid.ThreadKey, jid.ThreadJID)
			avURLs := m.contactAvatars[jid.ThreadJID]
			if len(avURLs) == 0 {
				avURLs = m.contactAvatars[jid.ThreadKey]
			}
			m.upsertThreadLocked(jid.ThreadJID, "", "", jid.LastActivityTimestampMS, 0, false, jid.ThreadType, avURLs, isInitial)
		}
	}

	for _, f := range tbl.LSUpsertFolder {
		rawKey := normalizeCommunityFolderKey(f.ThreadKey)
		if rawKey == 0 || strings.TrimSpace(f.ThreadName) == "" {
			continue
		}
		key := m.mapThreadKeyLocked(rawKey)
		if existing := m.threads[key]; existing != nil && existing.ThreadType != 0 && existing.ThreadType != int64(table.COMMUNITY_FOLDER) {
			continue
		}
		customURLs := uniqueNonEmpty(f.ThreadPictureURL)
		if len(customURLs) > 0 {
			m.threadCustomPic[key] = true
		}
		m.logger.Info().
			Int64("community_id", key).
			Int64("raw_key", f.ThreadKey).
			Str("name", f.ThreadName).
			Bool("has_pic", len(customURLs) > 0).
			Msg("Ingested LSUpsertFolder")
		m.upsertThreadLocked(key, f.ThreadName, "", f.LastActivityTimestampMS, 0, false, table.COMMUNITY_FOLDER, customURLs, isInitial)
	}

	for _, cf := range tbl.LSPopulateCommunityFolderData {
		rawKey := normalizeCommunityFolderKey(cf.CommunityID)
		if rawKey == 0 {
			rawKey = normalizeCommunityFolderKey(cf.FolderThreadKey)
		}
		if rawKey == 0 {
			continue
		}
		key := m.mapThreadKeyLocked(rawKey)
		if existing := m.threads[key]; existing != nil && existing.ThreadType != 0 && existing.ThreadType != int64(table.COMMUNITY_FOLDER) && existing.ThreadType != int64(table.FOLDER) {
			continue
		}
		urls := uniqueNonEmpty(cf.PictureURL, cf.PictureURLFallback)
		if len(urls) > 0 {
			m.threadCustomPic[key] = true
		}
		m.upsertThreadLocked(key, cf.Name, "", cf.LastActivityTimestampMs, 0, false, table.COMMUNITY_FOLDER, urls, isInitial)
		if th := m.threads[key]; th != nil {
			if desc := strings.TrimSpace(cf.Description); desc != "" {
				th.Description = desc
			}
			if cf.MemberCount > 0 {
				th.MemberCount = cf.MemberCount
			}
		}
		m.logger.Info().
			Int64("community_id", key).
			Str("name", cf.Name).
			Bool("has_pic", len(urls) > 0).
			Msg("Ingested LSPopulateCommunityFolderData")
	}

	for _, ns := range tbl.LSUpdateThreadNullState {
		rawKey := normalizeCommunityFolderKey(ns.ThreadKey)
		if rawKey == 0 {
			continue
		}
		key := m.mapThreadKeyLocked(rawKey)
		if m.threadAvatarURL[key] != "" {
			continue
		}
		urls := uniqueNonEmpty(ns.ThreadPictureUrl, ns.ThreadPictureUrlFallback)
		if len(urls) == 0 {
			continue
		}
		m.threadCustomPic[key] = true
		if th := m.threads[key]; th != nil {
			m.queueThreadAvatarLocked(th, urls)
		} else {
			m.upsertThreadLocked(key, "", "", 0, 0, false, table.COMMUNITY_FOLDER, urls, isInitial)
		}
	}

	for _, t := range tbl.LSDeleteThenInsertThread {
		rawKey := t.ThreadKey
		if (t.ThreadType == table.COMMUNITY_FOLDER || t.ThreadType == table.FOLDER) && rawKey < -1000 {
			rawKey = -rawKey
		}
		key := m.mapThreadKeyLocked(rawKey)
		m.addThreadParticipantLocked(key, t.SnippetSenderContactId)
		customURLs := uniqueNonEmpty(t.ThreadPictureUrl, t.ThreadPictureUrlFallback)
		if t.ThreadType != 0 && !t.ThreadType.IsOneToOne() {
			if len(customURLs) > 0 {
				m.threadCustomPic[key] = true
				m.upsertThreadLocked(key, t.ThreadName, t.Snippet, t.LastActivityTimestampMs, t.UnreadMessageCount, true, t.ThreadType, customURLs, isInitial)
			} else {
				m.upsertThreadLocked(key, t.ThreadName, t.Snippet, t.LastActivityTimestampMs, t.UnreadMessageCount, true, t.ThreadType, nil, isInitial)
				if !m.threadCustomPic[key] && t.ThreadType != table.FOLDER && t.ThreadType != table.COMMUNITY_FOLDER {
					m.ensureGroupPlaceholderLocked(key, isInitial)
				}
			}
		} else {
			avURLs := customURLs
			if len(avURLs) == 0 {
				avURLs = m.contactAvatars[key]
				if len(avURLs) == 0 {
					avURLs = m.contactAvatars[t.ThreadKey]
				}
			}
			m.upsertThreadLocked(key, t.ThreadName, t.Snippet, t.LastActivityTimestampMs, t.UnreadMessageCount, true, t.ThreadType, avURLs, isInitial)
		}
		if th := m.threads[key]; th != nil && t.SnippetSenderContactId != 0 && m.userID != 0 {
			th.LastMessageIsSelf = (t.SnippetSenderContactId == m.userID)
		}
		if t.ParentThreadKey > 0 {
			if th := m.threads[key]; th != nil {
				th.ParentThreadKey = t.ParentThreadKey
			}
		} else if t.ParentThreadKey < -1000 {
			if th := m.threads[key]; th != nil {
				th.ParentThreadKey = -t.ParentThreadKey
			}
		}
		m.applyThreadMetaLocked(key, t.FolderName, t.MuteExpireTimeMs)
		extraChanged := m.applyThreadExtrasLocked(key, t.CustomEmoji, t.ThemeFbid, t.DisappearingSettingTtl, t.ThreadInviteLink, true)
		if m.applyThreadDetailsLocked(key, t.ThreadDescription, t.MemberCount, t.PendingJoinRequestsCount) {
			extraChanged = true
		}
		if extraChanged && !isInitial {
			if th := m.threads[key]; th != nil {
				cp := *th
				m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
			}
		}
	}
	for _, t := range tbl.LSUpdateOrInsertThread {
		rawKey := t.ThreadKey
		if (t.ThreadType == table.COMMUNITY_FOLDER || t.ThreadType == table.FOLDER) && rawKey < -1000 {
			rawKey = -rawKey
		}
		key := m.mapThreadKeyLocked(rawKey)
		m.addThreadParticipantLocked(key, t.SnippetSenderContactId)
		customURLs := uniqueNonEmpty(t.ThreadPictureUrl, t.ThreadPictureUrlFallback)
		if t.ThreadType != 0 && !t.ThreadType.IsOneToOne() {
			if len(customURLs) > 0 {
				m.threadCustomPic[key] = true
				m.upsertThreadLocked(key, t.ThreadName, t.Snippet, t.LastActivityTimestampMs, 0, false, t.ThreadType, customURLs, isInitial)
			} else {
				m.upsertThreadLocked(key, t.ThreadName, t.Snippet, t.LastActivityTimestampMs, 0, false, t.ThreadType, nil, isInitial)
				if !m.threadCustomPic[key] && t.ThreadType != table.FOLDER && t.ThreadType != table.COMMUNITY_FOLDER {
					m.ensureGroupPlaceholderLocked(key, isInitial)
				}
			}
		} else {
			avURLs := customURLs
			if len(avURLs) == 0 {
				avURLs = m.contactAvatars[key]
				if len(avURLs) == 0 {
					avURLs = m.contactAvatars[t.ThreadKey]
				}
			}
			m.upsertThreadLocked(key, t.ThreadName, t.Snippet, t.LastActivityTimestampMs, 0, false, t.ThreadType, avURLs, isInitial)
		}
		if th := m.threads[key]; th != nil && t.SnippetSenderContactId != 0 && m.userID != 0 {
			th.LastMessageIsSelf = (t.SnippetSenderContactId == m.userID)
		}
		if t.ParentThreadKey > 0 {
			if th := m.threads[key]; th != nil {
				th.ParentThreadKey = t.ParentThreadKey
			}
		} else if t.ParentThreadKey < -1000 {
			if th := m.threads[key]; th != nil {
				th.ParentThreadKey = -t.ParentThreadKey
			}
		}
		m.applyThreadMetaLocked(key, t.FolderName, t.MuteExpireTimeMs)
		extraChanged := m.applyThreadExtrasLocked(key, t.CustomEmoji, t.ThemeFbid, t.DisappearingSettingTtl, t.ThreadInviteLink, false)
		if m.applyThreadDetailsLocked(key, t.ThreadDescription, 0, -1) {
			extraChanged = true
		}
		if extraChanged && !isInitial {
			if th := m.threads[key]; th != nil {
				cp := *th
				m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
			}
		}
	}
	for _, inv := range tbl.LSUpdateThreadInviteLinksInfo {
		key := m.mapThreadKeyLocked(inv.ThreadKey)
		if th, ok := m.threads[key]; ok {
			link := strings.TrimSpace(inv.ThreadInviteLink)
			if th.InviteLink != link {
				th.InviteLink = link
				if !isInitial {
					cp := *th
					m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
				}
			}
		}
	}
	for _, mr := range tbl.LSDeleteThenInsertMessageRequest {
		key := m.mapThreadKeyLocked(mr.ThreadKey)
		if th, ok := m.threads[key]; ok && mr.MessageRequestStatus != 0 {
			if th.Folder != "pending" {
				th.Folder = "pending"
				if !isInitial {
					cp := *th
					m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
				}
			}
		}
	}
	for _, mv := range tbl.LSMoveThreadToInboxAndUpdateParent {
		key := m.mapThreadKeyLocked(mv.ThreadKey)
		if th, ok := m.threads[key]; ok {
			changed := th.Folder != "inbox"
			th.Folder = "inbox"
			if mv.ParentThreadKey > 0 && th.ParentThreadKey != mv.ParentThreadKey {
				th.ParentThreadKey = mv.ParentThreadKey
				changed = true
			}
			if changed && !isInitial {
				cp := *th
				m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
			}
		}
	}
	for _, p := range tbl.LSAddParticipantIdToGroupThread {
		key := m.mapThreadKeyLocked(p.ThreadKey)
		m.addThreadParticipantLocked(key, p.ContactId)
		if p.Nickname != "" {
			if m.threadNicknames[key] == nil {
				m.threadNicknames[key] = make(map[int64]string)
			}
			m.threadNicknames[key][p.ContactId] = p.Nickname
			if m.contacts[p.ContactId] == "" {
				m.setContactNameLocked(p.ContactId, p.Nickname, !isInitial)
			}
			if th := m.threads[key]; th != nil {
				newNick := m.resolvePeerNicknameLocked(th)
				if newNick != th.PeerNickname {
					th.PeerNickname = newNick
					if !isInitial {
						cp := *th
						m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
					}
				}
			}
		}
		if m.threadAdmins[key] == nil {
			m.threadAdmins[key] = make(map[int64]bool)
		}
		m.threadAdmins[key][p.ContactId] = p.IsAdmin || p.IsSuperAdmin || p.IsModerator
		if p.ContactId != m.userID {
			if p.ReadWatermarkTimestampMs > 0 {
				if m.threadReadMs[key] == nil {
					m.threadReadMs[key] = make(map[int64]int64)
				}
				if p.ReadWatermarkTimestampMs > m.threadReadMs[key][p.ContactId] {
					m.threadReadMs[key][p.ContactId] = p.ReadWatermarkTimestampMs
				}
				if th := m.threads[key]; th != nil && p.ReadWatermarkTimestampMs > th.ReadWatermarkMs {
					th.ReadWatermarkMs = p.ReadWatermarkTimestampMs
				}
			}
			if p.DeliveredWatermarkTimestampMs > 0 {
				if m.threadDeliveredMs[key] == nil {
					m.threadDeliveredMs[key] = make(map[int64]int64)
				}
				if p.DeliveredWatermarkTimestampMs > m.threadDeliveredMs[key][p.ContactId] {
					m.threadDeliveredMs[key][p.ContactId] = p.DeliveredWatermarkTimestampMs
				}
				if th := m.threads[key]; th != nil && p.DeliveredWatermarkTimestampMs > th.DeliveredWatermarkMs {
					th.DeliveredWatermarkMs = p.DeliveredWatermarkTimestampMs
				}
			}
		}
	}
	for _, adm := range tbl.LSUpdateThreadParticipantAdminStatus {
		key := m.mapThreadKeyLocked(adm.ThreadKey)
		if m.threadAdmins[key] == nil {
			m.threadAdmins[key] = make(map[int64]bool)
		}
		m.threadAdmins[key][adm.ContactId] = adm.IsAdmin
	}
	for _, utn := range tbl.LSSyncUpdateThreadName {
		key := m.mapThreadKeyLocked(utn.ThreadKey)
		newName := strings.TrimSpace(firstNonEmpty(utn.ThreadName, utn.ThreadName1))
		if th, ok := m.threads[key]; ok && newName != "" && th.Name != newName {
			th.Name = newName
			if !isInitial {
				cp := *th
				m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
			}
		}
	}
	for _, img := range tbl.LSSetThreadImageURL {
		key := m.mapThreadKeyLocked(img.ThreadKey)
		if th, ok := m.threads[key]; ok {
			urls := uniqueNonEmpty(img.ImageURL, img.ImageFallbackURL)
			if len(urls) > 0 {
				m.threadCustomPic[key] = true
				m.queueThreadAvatarLocked(th, urls)
				if !isInitial {
					cp := *th
					m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
				}
			}
		}
	}
	for _, rr := range tbl.LSUpdateReadReceipt {
		if rr.ContactId == m.userID {
			continue
		}
		key := m.mapThreadKeyLocked(rr.ThreadKey)
		if rr.ReadWatermarkTimestampMs > 0 {
			if m.threadReadMs[key] == nil {
				m.threadReadMs[key] = make(map[int64]int64)
			}
			if rr.ReadWatermarkTimestampMs > m.threadReadMs[key][rr.ContactId] {
				m.threadReadMs[key][rr.ContactId] = rr.ReadWatermarkTimestampMs
			}
			if th, ok := m.threads[key]; ok && rr.ReadWatermarkTimestampMs > th.ReadWatermarkMs {
				th.ReadWatermarkMs = rr.ReadWatermarkTimestampMs
				if !isInitial {
					cp := *th
					m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
				}
			}
		}
	}
	for _, dr := range tbl.LSUpdateDeliveryReceipt {
		if dr.ContactId == m.userID {
			continue
		}
		key := m.mapThreadKeyLocked(dr.ThreadKey)
		if dr.DeliveredWatermarkTimestampMs > 0 {
			if m.threadDeliveredMs[key] == nil {
				m.threadDeliveredMs[key] = make(map[int64]int64)
			}
			if dr.DeliveredWatermarkTimestampMs > m.threadDeliveredMs[key][dr.ContactId] {
				m.threadDeliveredMs[key][dr.ContactId] = dr.DeliveredWatermarkTimestampMs
			}
			if th, ok := m.threads[key]; ok && dr.DeliveredWatermarkTimestampMs > th.DeliveredWatermarkMs {
				th.DeliveredWatermarkMs = dr.DeliveredWatermarkTimestampMs
				if !isInitial {
					cp := *th
					m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
				}
			}
		}
	}
	for _, sn := range tbl.LSUpdateThreadSnippet {
		key := m.mapThreadKeyLocked(sn.ThreadKey)
		if th, ok := m.threads[key]; ok {
			if strings.TrimSpace(sn.Snippet) != "" {
				th.Snippet = sn.Snippet
			} else if strings.TrimSpace(th.Snippet) == "" {
				th.Snippet = m.latestMessageSnippetLocked(key)
			}
			if !isInitial {
				cp := *th
				m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
			}
		}
	}

	for _, rng := range tbl.LSInsertNewMessageRange {
		key := m.mapThreadKeyLocked(rng.ThreadKey)
		if page := m.historyFetch[key]; page != nil {
			page.applyRange(rng.MinTimestampMs, rng.MinMessageId, rng.HasMoreBefore)
		}
		r, ok := m.ranges[key]
		if !ok {
			r = &msgRange{}
			m.ranges[key] = r
		}
		if r.MinTimestampMs == 0 || (rng.MinTimestampMs > 0 && rng.MinTimestampMs < r.MinTimestampMs) {
			r.MinTimestampMs = rng.MinTimestampMs
			r.MinMessageID = rng.MinMessageId
			r.HasMoreBefore = rng.HasMoreBefore
		} else if rng.MinTimestampMs == r.MinTimestampMs {
			r.HasMoreBefore = rng.HasMoreBefore
		}
		m.signalHistoryWaitersLocked(key)
	}
	for _, rng := range tbl.LSUpdateExistingMessageRange {
		key := m.mapThreadKeyLocked(rng.ThreadKey)
		if r, ok := m.ranges[key]; ok {
			if rng.UnknownBool2 && !rng.UnknownBool3 {
				if page := m.historyFetch[key]; page != nil {
					page.hasMore = false
				}
				r.HasMoreBefore = false
			}
		}
		m.signalHistoryWaitersLocked(key)
	}

	if !isInitial && (len(tbl.LSInsertMessage) > 0 || len(tbl.LSUpsertMessage) > 0 || len(tbl.LSDeleteThenInsertMessage) > 0 || len(tbl.LSDeleteThenInsertThread) > 0 || len(tbl.LSUpdateThreadSnippet) > 0) {
		m.logger.Info().
			Int("ls_insert", len(tbl.LSInsertMessage)).
			Int("ls_upsert", len(tbl.LSUpsertMessage)).
			Int("ls_del_insert", len(tbl.LSDeleteThenInsertMessage)).
			Int("ls_ranges", len(tbl.LSInsertNewMessageRange)).
			Int("ls_threads", len(tbl.LSDeleteThenInsertThread)).
			Int("ls_snippets", len(tbl.LSUpdateThreadSnippet)).
			Msg("[MSG_TRACE] LS table")
	}
	m.applyLightspeedSelfReadsLocked(tbl)
	deliveries := m.lightspeedDeliveryInfoLocked(tbl, (push || catchup || liveResync) && !isInitial)
	ingest := func(wm *table.WrappedMessage) {
		if wm == nil || wm.LSInsertMessage == nil {
			return
		}
		tid := m.mapThreadKeyLocked(wm.ThreadKey)
		info := deliveries[tid]
		info.push = push
		info.catchup = catchup
		info.liveResync = liveResync
		m.ingestWrappedMessageDeliveryLocked(wm, isInitial, info)
	}
	upserts, inserts := tbl.WrapMessages()
	wrappedUpsertIDs := make(map[string]struct{}, len(tbl.LSUpsertMessage))
	for _, um := range upserts {
		for _, wm := range um.Messages {
			if wm != nil && wm.MessageId != "" {
				wrappedUpsertIDs[wm.MessageId] = struct{}{}
			}
			ingest(wm)
		}
	}
	for _, wm := range inserts {
		if wm != nil && wm.MessageId != "" {
			wrappedUpsertIDs[wm.MessageId] = struct{}{}
		}
		ingest(wm)
	}
	for _, raw := range tbl.LSUpsertMessage {
		if raw == nil || raw.MessageId == "" {
			continue
		}
		if _, done := wrappedUpsertIDs[raw.MessageId]; done {
			continue
		}
		wrappedUpsertIDs[raw.MessageId] = struct{}{}
		if !isInitial {
			m.logger.Warn().
				Int64("raw_tid", raw.ThreadKey).
				Str("msg_id", raw.MessageId).
				Msg("[MSG_TRACE] LS orphan upsert")
		}
		ingest(&table.WrappedMessage{LSInsertMessage: raw.ToInsert(), IsUpsert: true})
	}
	for _, cta := range tbl.LSApplyAdminMessageCTAV2 {
		m.applyAdminPollCTALocked(cta, isInitial)
	}
	for _, pd := range tbl.WrapPollData() {
		m.applyPollSnapshotLocked(pd, !isInitial)
	}
	for _, r := range tbl.LSUpsertReaction {
		m.applyReactionLocked(m.mapThreadKeyLocked(r.ThreadKey), r.MessageId, strconv.FormatInt(r.ActorId, 10), r.Reaction, !isInitial)
	}
	for _, r := range tbl.LSDeleteReaction {
		m.applyReactionLocked(m.mapThreadKeyLocked(r.ThreadKey), r.MessageId, strconv.FormatInt(r.ActorId, 10), "", !isInitial)
	}
	for _, ed := range tbl.LSEditMessage {
		if ed == nil || ed.MessageID == "" || ed.Text == "" {
			continue
		}
		m.applyMessageEditLocked(0, ed.MessageID, ed.Text, ed.EditCount, 0, !isInitial)
	}
	for _, cl := range tbl.LSClearPinnedMessages {
		key := m.mapThreadKeyLocked(cl.ThreadKey)
		if th, ok := m.threads[key]; ok && (th.PinnedMessageID != "" || th.PinnedMessageText != "") {
			th.PinnedMessageID = ""
			th.PinnedMessageText = ""
			th.PinnedMessageSender = ""
			if !isInitial {
				cp := *th
				m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
			}
		}
	}
	for _, pm := range tbl.LSSetPinnedMessage {
		key := m.mapThreadKeyLocked(pm.ThreadKey)
		if th, ok := m.threads[key]; ok && pm.MessageId != "" {
			th.PinnedMessageID = pm.MessageId
			th.PinnedMessageText = ""
			th.PinnedMessageSender = ""
			for _, msg := range m.messages[key] {
				if msg != nil && msg.ID == pm.MessageId {
					th.PinnedMessageText = messageSnippet(msg)
					th.PinnedMessageSender = msg.SenderName
					break
				}
			}
			if !isInitial {
				cp := *th
				m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
			}
		}
	}
	if len(tbl.LSTruncatePresenceDatabase) > 0 {
		m.logger.Info().Bool("initial", isInitial).Msg("Lightspeed presence database truncated")
		m.contactOnline = make(map[int64]bool)
		for _, th := range m.threads {
			if th.Online {
				th.Online = false
				if !isInitial {
					cp := *th
					m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
				}
			}
		}
	}
	nowMs := time.Now().UnixMilli()
	onlineCount := 0
	for _, p := range tbl.LSDeleteThenInsertContactPresence {
		expMs := p.ExpirationTimestampMs
		if expMs > 0 && expMs < 1_000_000_000_000 {
			expMs *= 1000
		}
		online := p.Status > 0 && (expMs == 0 || expMs > nowMs-30_000)
		if online {
			onlineCount++
		}
		m.applyContactPresenceLocked(p.ContactId, online, p.LastActiveTimestampMs, !isInitial)
	}
	if len(tbl.LSDeleteThenInsertContactPresence) > 0 {
		m.logger.Info().Int("total", len(tbl.LSDeleteThenInsertContactPresence)).Int("online", onlineCount).Bool("initial", isInitial).Msg("Lightspeed presence batch")
	}
	if !isInitial {
		for _, ti := range tbl.LSUpdateTypingIndicator {
			if ti.ThreadKey <= 0 || ti.SenderId == m.userID {
				continue
			}
			tid := m.mapThreadKeyLocked(ti.ThreadKey)
			m.pushEventLocked(Event{
				Type:     "typing",
				ThreadID: tid,
				Typing: &TypingEvent{
					ThreadID:   tid,
					SenderID:   ti.SenderId,
					SenderName: m.contacts[ti.SenderId],
					IsTyping:   ti.IsTyping,
				},
			})
		}
	}
}

func (m *Manager) applyThreadMetaLocked(key int64, folderName string, muteExpireMs int64) {
	th, ok := m.threads[key]
	if !ok || th == nil {
		return
	}
	if folderName != "" {
		lower := strings.ToLower(strings.TrimSpace(folderName))
		if lower == "pending" || lower == "other" || lower == "spam" {
			th.Folder = lower
		} else if lower == "inbox" || lower == "archived" {
			th.Folder = lower
		}
	}
	th.MuteExpireMs = muteExpireMs
}

func (m *Manager) applyThreadExtrasLocked(
	key int64,
	customEmoji string,
	themeFbid int64,
	disappearingTtl int64,
	inviteLink string,
	overwriteEmptyEmoji bool,
) bool {
	th, ok := m.threads[key]
	if !ok || th == nil {
		return false
	}
	changed := false
	ce := strings.TrimSpace(customEmoji)
	if (ce != "" || overwriteEmptyEmoji) && th.CustomEmoji != ce {
		th.CustomEmoji = ce
		changed = true
	}
	if themeFbid > 0 && th.ThemeFbid != themeFbid {
		th.ThemeFbid = themeFbid
		changed = true
	}
	if (disappearingTtl > 0 || (overwriteEmptyEmoji && disappearingTtl == 0)) && th.DisappearingTtl != disappearingTtl {
		th.DisappearingTtl = disappearingTtl
		changed = true
	}
	if il := strings.TrimSpace(inviteLink); il != "" && th.InviteLink != il {
		th.InviteLink = il
		changed = true
	}
	return changed
}

func (m *Manager) applyThreadDetailsLocked(key int64, description string, memberCount, pendingJoinCount int64) bool {
	th, ok := m.threads[key]
	if !ok || th == nil {
		return false
	}
	changed := false
	if d := strings.TrimSpace(description); d != "" && th.Description != d {
		th.Description = d
		changed = true
	}
	if memberCount > 0 && th.MemberCount != memberCount {
		th.MemberCount = memberCount
		changed = true
	}
	if pendingJoinCount >= 0 && th.PendingJoinRequestsCount != pendingJoinCount {
		th.PendingJoinRequestsCount = pendingJoinCount
		changed = true
	}
	return changed
}

func (m *Manager) applyContactPresenceLocked(contactID int64, online bool, lastActiveMs int64, publish bool) {
	if contactID <= 0 || contactID == m.userID {
		return
	}
	if lastActiveMs > 0 && lastActiveMs < 1_000_000_000_000 {
		lastActiveMs *= 1000
	}
	prevOnline := m.contactOnline[contactID]
	if !online && prevOnline && lastActiveMs == 0 {
		lastActiveMs = time.Now().UnixMilli()
	}
	m.contactOnline[contactID] = online
	if lastActiveMs > 0 {
		m.contactLastActive[contactID] = lastActiveMs
	}
	mapped := m.mapThreadKeyLocked(contactID)
	for _, th := range m.threads {
		if th == nil || th.ThreadType == 6 || th.ThreadType == 17 {
			continue
		}
		isOneToOne := th.ThreadType == 0 || table.ThreadType(th.ThreadType).IsOneToOne()
		if !isOneToOne {
			if !slices.Contains(m.threadParticipants[th.ID], contactID) {
				continue
			}
			groupOnline := false
			for _, pid := range m.threadParticipants[th.ID] {
				if pid > 0 && pid != m.userID && m.contactOnline[pid] {
					groupOnline = true
					break
				}
			}
			if th.Online != groupOnline {
				th.Online = groupOnline
				if publish && m.isUIActive() {
					cp := *th
					m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
				}
			}
			continue
		}
		matches := th.ID == contactID || (mapped > 0 && th.ID == mapped) || slices.Contains(m.threadParticipants[th.ID], contactID)
		if !matches {
			continue
		}
		changed := th.Online != online
		th.Online = online
		if lastActiveMs > 0 && lastActiveMs != th.LastActiveMs {
			th.LastActiveMs = lastActiveMs
			changed = true
		}
		if changed && publish && m.isUIActive() {
			cp := *th
			m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
		}
	}
}

func (m *Manager) subscribePresenceForThread(threadID int64) {
	if threadID <= 0 {
		return
	}
	m.mu.Lock()
	e2ee := m.e2eeCli
	ready := m.e2eeConnected
	if e2ee == nil || !ready {
		m.mu.Unlock()
		return
	}
	th := m.threads[threadID]
	if th != nil && th.ThreadType != 0 && !table.ThreadType(th.ThreadType).IsOneToOne() {
		m.mu.Unlock()
		return
	}
	seen := make(map[int64]struct{})
	var targets []int64
	addTarget := func(id int64) {
		if id <= 0 || id == m.userID || m.presenceSubscribed[id] {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		m.presenceSubscribed[id] = true
		targets = append(targets, id)
	}
	addTarget(threadID)
	for _, pid := range m.threadParticipants[threadID] {
		addTarget(pid)
	}
	for fbID, waID := range m.waThreadMap {
		if waID == threadID {
			addTarget(fbID)
		}
	}
	m.mu.Unlock()

	if len(targets) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, id := range targets {
			jid := waTypes.JID{User: strconv.FormatInt(id, 10), Server: waTypes.MessengerServer}
			if err := e2ee.SubscribePresence(ctx, jid); err != nil {
				m.logger.Warn().Err(err).Int64("contact_id", id).Msg("E2EE SubscribePresence failed")
			}
		}
	}()
}

func (m *Manager) upsertThreadLocked(
	key int64,
	name string,
	snippet string,
	lastActivity int64,
	unread int64,
	hasUnread bool,
	tt table.ThreadType,
	avatarURLs []string,
	isInitial bool,
) {
	if key <= 0 {
		return
	}
	th, exists := m.threads[key]
	if !exists {
		th = &Thread{ID: key}
		m.threads[key] = th
	}
	if name != "" {
		th.Name = name
	} else if th.Name == "" || strings.HasPrefix(th.Name, "Thread ") {
		if cname := m.contacts[key]; cname != "" {
			th.Name = cname
		} else if th.Name == "" {
			th.Name = fmt.Sprintf("Thread %d", key)
		}
	}
	if snippet != "" || !exists {
		th.Snippet = snippet
	}
	if lastActivity > th.LastActivityMs {
		th.LastActivityMs = lastActivity
	}
	if hasUnread {
		th.UnreadCount = unread
	}
	if tt != 0 {
		if tt.IsWhatsApp() {
			th.ThreadType = int64(tt)
			th.Encrypted = true
		} else if !th.Encrypted {
			th.ThreadType = int64(tt)
		}
	}
	if th.ThreadType == 0 || table.ThreadType(th.ThreadType).IsOneToOne() {
		if m.contactOnline[key] {
			th.Online = true
		} else {
			for _, pid := range m.threadParticipants[key] {
				if pid > 0 && pid != m.userID && m.contactOnline[pid] {
					th.Online = true
					break
				}
			}
		}
		if la := m.contactLastActive[key]; la > th.LastActiveMs {
			th.LastActiveMs = la
		} else {
			for _, pid := range m.threadParticipants[key] {
				if pid > 0 && pid != m.userID {
					if la := m.contactLastActive[pid]; la > th.LastActiveMs {
						th.LastActiveMs = la
						break
					}
				}
			}
		}
	} else if th.ThreadType != 6 && th.ThreadType != 17 {
		groupOnline := false
		for _, pid := range m.threadParticipants[key] {
			if pid > 0 && pid != m.userID && m.contactOnline[pid] {
				groupOnline = true
				break
			}
		}
		th.Online = groupOnline
	}
	m.queueThreadAvatarLocked(th, avatarURLs)
	if !isInitial {
		cp := *th
		m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	}
}

func extractAISuggestions(xma *table.WrappedXMA) []string {
	if xma == nil || xma.LSInsertXmaAttachment == nil {
		return nil
	}
	raw := []string{
		xma.Cta1Title,
		xma.Cta2Title,
		xma.Cta3Title,
		xma.DefaultCtaTitle,
		xma.ListItemTitleText1,
		xma.ListItemTitleText2,
		xma.ListItemTitleText3,
	}
	if xma.CTA != nil {
		raw = append(raw, xma.CTA.Title)
	}
	var out []string
	seen := make(map[string]bool)
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s == "" || len([]rune(s)) > 80 {
			continue
		}
		lower := strings.ToLower(s)
		if lower == "view" || lower == "open" || lower == "learn more" || lower == "see more" {
			continue
		}
		if seen[lower] {
			continue
		}
		seen[lower] = true
		out = append(out, s)
		if len(out) >= 4 {
			break
		}
	}
	return out
}

func extractMetaAIRichText(xmaDataclass string) string {
	raw := strings.TrimSpace(xmaDataclass)
	if raw == "" || !strings.HasPrefix(raw, "{") {
		return ""
	}
	type primitive struct {
		TypeName string `json:"__typename"`
		Text     string `json:"text"`
	}
	type section struct {
		Primitive *primitive `json:"primitive"`
		ViewModel *struct {
			Primitive *primitive `json:"primitive"`
		} `json:"view_model"`
	}
	var payload struct {
		Content *struct {
			CustomTemplateData *struct {
				Sections        []section `json:"sections"`
				UnifiedResponse *struct {
					Sections []section `json:"sections"`
				} `json:"unified_response"`
			} `json:"custom_template_data"`
		} `json:"content"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil || payload.Content == nil || payload.Content.CustomTemplateData == nil {
		return ""
	}
	ctd := payload.Content.CustomTemplateData
	var secs []section
	if ctd.UnifiedResponse != nil && len(ctd.UnifiedResponse.Sections) > 0 {
		secs = ctd.UnifiedResponse.Sections
	} else {
		secs = ctd.Sections
	}
	var parts []string
	for _, s := range secs {
		var p *primitive
		if s.ViewModel != nil && s.ViewModel.Primitive != nil {
			p = s.ViewModel.Primitive
		} else if s.Primitive != nil {
			p = s.Primitive
		}
		if p == nil || p.TypeName == "GenAIBotProgressStatusPrimitive" {
			continue
		}
		txt := strings.TrimSpace(p.Text)
		if txt != "" {
			parts = append(parts, txt)
		}
	}
	return strings.Join(parts, "\n\n")
}

func (m *Manager) ingestWrappedMessageLocked(wm *table.WrappedMessage, isInitial bool) {
	m.ingestWrappedMessageDeliveryLocked(wm, isInitial, lightspeedDeliveryInfo{})
}

func (m *Manager) ingestWrappedMessageDeliveryLocked(wm *table.WrappedMessage, isInitial bool, delivery lightspeedDeliveryInfo) {
	if wm == nil || wm.LSInsertMessage == nil || wm.ThreadKey <= 0 || wm.MessageId == "" {
		if !isInitial {
			m.logger.Warn().Bool("nil_wm", wm == nil).Msg("[MSG_TRACE] LS skipped: invalid message")
		}
		return
	}
	threadID := m.mapThreadKeyLocked(wm.ThreadKey)
	text := wm.Text
	th := m.threads[threadID]
	community := th != nil && th.ThreadType == int64(table.COMMUNITY_GROUP)
	if community && (strings.TrimSpace(text) == "" || isMediaPlaceholder(text)) {
		if caption := communityPhotoCaption(wm); caption != "" {
			text = caption
		}
	}
	isMetaAI := (threadID == MetaAIMessengerID || wm.SenderId == MetaAIMessengerID) && wm.SenderId != m.userID
	if isMetaAI {
		text = cleanAIMarkdown(text)
	}
	var (
		kind, callType                                                    string
		callMissed                                                        bool
		needPollFetch                                                     bool
		pollID                                                            int64
		pollQuestion                                                      string
		pollOptions                                                       []PollOptionView
		suggestions                                                       []string
		imgURL, imgMime, xmaURL, xmaTitle, xmaDesc, xmaPreviewURL, xmaMime string
		fileURL, fileName, fileMime                                       string
		fileSize                                                          int64
	)
	if wm.PollID != 0 {
		var pollText string
		var isAnchor bool
		pollText, isAnchor, needPollFetch = m.ingestPollWrappedMessageLocked(threadID, wm, isInitial)
		if pollText != "" {
			text = pollText
		}
		if isAnchor {
			kind = "poll"
			pollID = wm.PollID
			if ps := m.polls[wm.PollID]; ps != nil {
				pollQuestion = ps.Question
				pollOptions = buildPollOptionViews(ps.Options, ps.Votes, m.userID)
			}
		} else {
			kind = "system"
		}
	}

	var audioDurMs int64
	for _, blob := range wm.BlobAttachments {
		isAnim := isAnimatedBlob(blob.AttachmentType, blob.PlayableUrlMimeType, blob.AttachmentMimeType, blob.PreviewUrlMimeType)
		if isAnim && kind == "" {
			kind = "gif"
		}
		if isAnim && blob.PlayableUrl != "" && strings.HasPrefix(strings.ToLower(blob.PlayableUrlMimeType), "video/") {
			fileURL = blob.PlayableUrl
			fileMime = blob.PlayableUrlMimeType
			fileSize = blob.Filesize
			fileName = "gif" + extForFile(blob.Filename, fileMime, nil)
			if blob.PreviewUrl != "" {
				imgURL = blob.PreviewUrl
				imgMime = blob.PreviewUrlMimeType
			}
			break
		}
		if strings.HasPrefix(blob.PlayableUrlMimeType, "image/") && blob.PlayableUrl != "" {
			imgURL = blob.PlayableUrl
			imgMime = blob.PlayableUrlMimeType
			break
		}
		if blob.PlayableUrl != "" && (blob.Filename != "" || blob.PlayableUrlMimeType != "" ||
			blob.AttachmentType == table.AttachmentTypeFile || blob.AttachmentType == table.AttachmentTypeVideo || blob.AttachmentType == table.AttachmentTypeAudio) {
			fileURL = blob.PlayableUrl
			fileMime = blob.PlayableUrlMimeType
			if fileMime == "" {
				fileMime = blob.AttachmentMimeType
			}
			fileSize = blob.Filesize
			fileName = sanitizeFileName(blob.Filename)
			if fileName == "" {
				fileName = defaultAttachmentName(fileMime, blob.AttachmentType)
			}
			if blob.AttachmentType == table.AttachmentTypeAudio || strings.HasPrefix(strings.ToLower(fileMime), "audio/") {
				if kind == "" {
					kind = "audio"
				}
				audioDurMs = blob.PlayableDurationMs
			}
			if imgURL == "" && blob.PreviewUrl != "" {
				imgURL = blob.PreviewUrl
				imgMime = blob.PreviewUrlMimeType
			}
			break
		}
		if blob.PreviewUrl != "" || (community && blob.AttachmentType == table.AttachmentTypeImage && firstNonEmpty(blob.PreviewUrlLarge, blob.PreviewUrlFallback) != "") {
			imgURL = firstNonEmpty(blob.PreviewUrl, blob.PreviewUrlLarge, blob.PreviewUrlFallback)
			imgMime = blob.PreviewUrlMimeType
			break
		}
	}
	if imgURL == "" && fileURL == "" {
		for _, att := range wm.Attachments {
			isAnim := isAnimatedBlob(att.AttachmentType, att.PlayableUrlMimeType, att.AttachmentMimeType, att.ImageUrlMimeType, att.PreviewUrlMimeType)
			if isAnim && kind == "" {
				kind = "gif"
			}
			if isAnim && att.PlayableUrl != "" {
				if strings.HasPrefix(strings.ToLower(att.PlayableUrlMimeType), "video/") {
					fileURL = att.PlayableUrl
					fileMime = att.PlayableUrlMimeType
					fileSize = att.Filesize
					fileName = "gif" + extForFile(att.Filename, fileMime, nil)
					imgURL = firstNonEmpty(att.PreviewUrl, att.ImageUrl)
					imgMime = firstNonEmpty(att.PreviewUrlMimeType, att.ImageUrlMimeType)
				} else {
					imgURL = att.PlayableUrl
					imgMime = firstNonEmpty(att.PlayableUrlMimeType, "image/gif")
				}
				break
			}
			if att.PlayableUrl != "" && strings.HasPrefix(att.PlayableUrlMimeType, "image/") {
				imgURL = att.PlayableUrl
				imgMime = att.PlayableUrlMimeType
				break
			}
			if att.ImageUrl != "" {
				imgURL = att.ImageUrl
				imgMime = att.ImageUrlMimeType
				break
			}
			if att.PlayableUrl != "" {
				fileURL = att.PlayableUrl
				fileMime = att.PlayableUrlMimeType
				if fileMime == "" {
					fileMime = att.AttachmentMimeType
				}
				fileSize = att.Filesize
				fileName = sanitizeFileName(att.Filename)
				if fileName == "" {
					fileName = defaultAttachmentName(fileMime, att.AttachmentType)
				}
				if att.AttachmentType == table.AttachmentTypeAudio || strings.HasPrefix(strings.ToLower(fileMime), "audio/") {
					if kind == "" {
						kind = "audio"
					}
					audioDurMs = att.PlayableDurationMs
				}
				if imgURL == "" {
					if att.PreviewUrl != "" {
						imgURL = att.PreviewUrl
						imgMime = att.PreviewUrlMimeType
					} else if att.ImageUrl != "" {
						imgURL = att.ImageUrl
						imgMime = att.ImageUrlMimeType
					}
				}
				break
			}
			if att.PreviewUrl != "" {
				imgURL = att.PreviewUrl
				imgMime = att.PreviewUrlMimeType
				break
			}
		}
	}
	isSticker := false
	if imgURL == "" && fileURL == "" {
		for _, st := range wm.Stickers {
			if st.PlayableUrl != "" {
				imgURL = st.PlayableUrl
				imgMime = st.PlayableUrlMimeType
				isSticker = true
				break
			}
			if st.PreviewUrl != "" {
				imgURL = st.PreviewUrl
				imgMime = st.PreviewUrlMimeType
				isSticker = true
				break
			}
			if st.ImageUrl != "" {
				imgURL = st.ImageUrl
				imgMime = st.ImageUrlMimeType
				isSticker = true
				break
			}
		}
	}
	for _, xma := range wm.XMAAttachments {
		if wm.PollID != 0 && xma.CTA != nil && strings.HasPrefix(xma.CTA.Type_, "xma_poll_") {
			continue
		}
		if ok, ct, cm, csum := parseWrappedXMACall(xma); ok {
			kind = "call"
			callType = ct
			callMissed = cm
			if text == "" {
				text = csum
			}
			break
		}
		if community && xma.ActionUrl == "" && xma.CTA == nil && (xma.CaptionBodyText != "" || xma.AttachmentType == table.AttachmentTypeImage) {
			if imgURL == "" {
				imgURL = firstNonEmpty(xma.PreviewUrl, xma.ImageUrl, xma.PreviewUrlLarge)
				imgMime = xma.PreviewUrlMimeType
			}
			if imgURL != "" {
				continue
			}
		}
		if isMetaAI {
			for _, sg := range extractAISuggestions(xma) {
				if !slices.Contains(suggestions, sg) {
					suggestions = append(suggestions, sg)
					if len(suggestions) >= 4 {
						break
					}
				}
			}
			if text == "" {
				body := strings.TrimSpace(extractMetaAIRichText(xma.XmaDataclass))
				if body == "" {
					fallbackTitle := ""
					if xma.ActionUrl == "" {
						fallbackTitle = xma.TitleText
					}
					body = strings.TrimSpace(firstNonEmpty(xma.CaptionBodyText, xma.BodyText, xma.DescriptionText, fallbackTitle))
				}
				if body != "" {
					text = cleanAIMarkdown(body)
				}
			}
			bestAIImg := firstNonEmpty(xma.PreviewUrlLarge, xma.PreviewUrl, xma.HeaderImageUrl)
			if imgURL == "" && bestAIImg != "" && xma.ActionUrl == "" {
				imgURL = bestAIImg
				imgMime = firstNonEmpty(xma.PreviewUrlMimeType, xma.HeaderImageUrlMimeType, "image/jpeg")
				continue
			}
			if xma.ActionUrl == "" && text != "" {
				continue
			}
		}
		bestPreview := firstNonEmpty(
			xma.PreviewUrlLarge,
			xma.PreviewUrl,
			xma.ImageUrl,
			xma.PreviewUrlFallback,
			xma.ImageUrlFallback,
			xma.HeaderImageUrl,
			xma.HeaderImageUrlFallback,
		)
		bestMime := firstNonEmpty(xma.PreviewUrlMimeType, xma.HeaderImageUrlMimeType, "image/jpeg")
		if xma.TitleText != "" || xma.ActionUrl != "" || bestPreview != "" {
			xmaURL = extractWrappedXMAURL(xma)
			xmaTitle = xma.TitleText
			xmaDesc = xma.SubtitleText
			if xmaTitle == "" && xmaURL == "" && imgURL == "" && fileURL == "" {
				imgURL = bestPreview
				imgMime = bestMime
			} else {
				xmaPreviewURL = bestPreview
				xmaMime = bestMime
			}
			break
		}
	}
	if xmaURL == "" && text != "" && kind != "call" {
		xmaURL = extractFirstHTTPURL(text)
	}
	if xmaURL == "" && xmaTitle != "" && kind != "call" {
		var ctaAction, ctaNative, actionURL, xmaType1, contentType string
		var targetID int64
		if len(wm.XMAAttachments) > 0 && wm.XMAAttachments[0] != nil {
			x0 := wm.XMAAttachments[0]
			actionURL = x0.ActionUrl
			targetID = x0.TargetId
			xmaType1 = x0.XMATypeOne
			contentType = x0.LoggingGenericXMAContentType
			if x0.CTA != nil {
				ctaAction = x0.CTA.ActionUrl
				ctaNative = x0.CTA.NativeUrl
			}
		}
		m.logger.Info().
			Int64("thread_id", threadID).
			Str("msg_id", wm.MessageId).
			Int("xma_title_len", len(xmaTitle)).
			Bool("has_action_url", actionURL != "").
			Bool("has_cta_action", ctaAction != "").
			Bool("has_cta_native", ctaNative != "").
			Int64("target_id", targetID).
			Str("xma_type1", xmaType1).
			Str("content_type", contentType).
			Msg("XMA share preview missing HTTP link URL")
	}

	mediaDir := m.mediaDir()
	imgKey := "fb-img-" + wm.MessageId
	if isSticker {
		imgKey = "fb-stk2-" + wm.MessageId
	}
	xmaKey := "fb-xma-" + wm.MessageId
	fileKey := "fb-file-" + wm.MessageId
	cachedImg := ""
	if imgURL != "" {
		cachedImg = findCachedMedia(mediaDir, imgKey)
	}
	cachedXMA := ""
	if xmaPreviewURL != "" {
		cachedXMA = findCachedMedia(mediaDir, xmaKey)
	}
	cachedFile := ""
	if fileURL != "" {
		cachedFile = findCachedFile(mediaDir, fileKey)
		if kind == "" {
			kind = "file"
		}
	}

	if wm.IsUnsent {
		text = "Message unsent"
		kind = "unsent"
		callType = ""
		callMissed = false
		fileName = ""
		fileSize = 0
		fileMime = ""
		cachedFile = ""
		cachedImg = ""
		xmaURL = ""
		xmaTitle = ""
		xmaDesc = ""
		cachedXMA = ""
	} else if text == "" {
		switch {
		case kind == "call":
			// Summary populated above.
		case cachedFile != "" || fileURL != "":
			if cachedFile == "" && fileName == "" {
				fileName = "Attachment"
			}
		case cachedImg != "" || imgURL != "":
			if cachedImg == "" {
				text = "[image]"
			}
		case xmaTitle != "" || xmaURL != "":
			// Link preview card carries the title/URL.
		case len(wm.Stickers) > 0 || wm.StickerId != 0:
			text = "[sticker]"
		case len(wm.BlobAttachments) > 0 || len(wm.Attachments) > 0 || len(wm.XMAAttachments) > 0:
			text = "[attachment]"
		default:
			m.logger.Warn().
				Int64("thread_id", threadID).
				Str("msg_id", wm.MessageId).
				Msg("Dropping Lightspeed message with empty content")
			return
		}
	}

	var reactions map[string]string
	if len(wm.Reactions) > 0 {
		reactions = make(map[string]string, len(wm.Reactions))
		for _, r := range wm.Reactions {
			if r != nil && r.Reaction != "" {
				reactions[strconv.FormatInt(r.ActorId, 10)] = r.Reaction
			}
		}
		if len(reactions) == 0 {
			reactions = nil
		}
	}

	if kind == "" && (wm.IsAdminMessage || isPollAdminText(text)) {
		kind = "system"
	}

	var replyToID, replyToSender, replyToText string
	if wm.ReplySourceId != "" {
		replyToID, replyToSender, replyToText = m.resolveReplyFieldsLocked(
			threadID,
			wm.ReplySourceId,
			wm.ReplyToUserId,
			firstNonEmpty(wm.ReplyMessageText, wm.ReplySnippet),
			wm.ReplyAttachmentType,
			wm.ReplyMediaUrl,
		)
	}
	senderName := m.resolveSenderNameLocked(wm.SenderId, wm.SenderId == m.userID, "")
	msg := &Message{
		ID:              wm.MessageId,
		ThreadID:        threadID,
		SenderID:        wm.SenderId,
		SenderName:      senderName,
		Text:            text,
		EditCount:       wm.EditCount,
		Kind:            kind,
		CallType:        callType,
		CallMissed:      callMissed,
		PollID:          pollID,
		PollQuestion:    pollQuestion,
		PollOptions:     pollOptions,
		FileName:        fileName,
		FileSize:        fileSize,
		FileMime:        fileMime,
		FilePath:        cachedFile,
		ImagePath:       cachedImg,
		LinkURL:         xmaURL,
		LinkTitle:       xmaTitle,
		LinkDesc:        xmaDesc,
		LinkImagePath:   cachedXMA,
		AudioDurationMs: audioDurMs,
		ReplyToID:       replyToID,
		ReplyToSender:   replyToSender,
		ReplyToText:     replyToText,
		Suggestions:     suggestions,
		Reactions:       reactions,
		TimestampMs:     wm.TimestampMs,
		IsSelf:          wm.SenderId == m.userID,
	}
	alreadySeen := false
	if seen := m.msgSeen[threadID]; seen != nil {
		_, alreadySeen = seen[msg.ID]
	}
	group := th != nil && isLightspeedGroup(th.ThreadType)
	page := m.historyFetch[threadID]
	historical := delivery.isOlderRange(msg) || (page != nil && page.older(msg.TimestampMs, msg.ID)) ||
		(delivery.evictedThrough > 0 && msg.TimestampMs <= delivery.evictedThrough)
	unread := msg.IsSelf || msg.TimestampMs > delivery.readThrough
	live := delivery.push && !wm.IsUpsert
	if delivery.push && wm.IsUpsert && !historical {
		if group {
			live = !wm.IsAdminMessage
		} else if !wm.IsAdminMessage {
			live = (delivery.previousTail > 0 && msg.TimestampMs > delivery.previousTail) ||
				(delivery.previousTail == 0 && msg.TimestampMs > 0 && time.Now().UnixMilli()-msg.TimestampMs <= (10*time.Minute).Milliseconds())
		}
	}
	// A live-triggered db=1 resync or reconnect cursor-resume recovers messages
	// Meta omitted from live pushes; notify for genuinely new unread rows newer
	// than our cached tail (capped at 30m on cursor-resume to avoid boot floods).
	if !live && delivery.liveResync && !isInitial && !historical && !alreadySeen && !msg.IsSelf && unread && !wm.IsAdminMessage && msg.Kind != "unsent" {
		ageMs := time.Now().UnixMilli() - msg.TimestampMs
		freshForResume := !delivery.catchup || (msg.TimestampMs > 0 && ageMs <= (30*time.Minute).Milliseconds())
		if freshForResume && ((delivery.previousTail > 0 && msg.TimestampMs > delivery.previousTail) ||
			(delivery.previousTail == 0 && msg.TimestampMs > 0 && ageMs <= (10*time.Minute).Milliseconds())) {
			live = true
		}
	}
	// Only an identified forward sync that did not already notify may reserve an
	// unseen recent row for a later push. Startup snapshots and history never do.
	msg.AwaitingLightspeedPush = !live && group && delivery.catchup && !isInitial && !alreadySeen &&
		!historical && !msg.IsSelf && unread && !wm.IsAdminMessage && msg.Kind != "unsent" &&
		delivery.previousTail > 0 && msg.TimestampMs > delivery.previousTail
	awaitingPush := false
	var prefetched *Message
	if group && alreadySeen && live && !historical {
		for _, existing := range m.messages[threadID] {
			if existing.ID == msg.ID {
				awaitingPush = existing.AwaitingLightspeedPush && existing.Kind != "unsent"
				existing.AwaitingLightspeedPush = false
				prefetched = existing
				break
			}
		}
	}
	newDelivery := !isInitial && !historical && (!alreadySeen || awaitingPush) && live && msg.Kind != "unsent" && unread && !msg.IsSelf
	if SyncTraceEnabled() && !isInitial {
		m.logger.Info().Str("ref", syncRef(msg.ID)).Str("chat_ref", syncRef(strconv.FormatInt(threadID, 10))).
			Bool("upsert", wm.IsUpsert).Bool("historical", historical).Bool("seen", alreadySeen).
			Bool("group", group).Bool("awaited_push", awaitingPush).
			Bool("push", delivery.push).Bool("live_resync", delivery.liveResync).Bool("live", live).Bool("self", msg.IsSelf).Bool("notify", newDelivery).
			Int64("previous_tail_ms", delivery.previousTail).Int64("self_read_through_ms", delivery.readThrough).
			Int64("age_ms", time.Now().UnixMilli()-msg.TimestampMs).Msg("[SYNC_TRACE] LS delivery decision")
	}
	m.upsertMessageLocked(msg, !isInitial, newDelivery && !alreadySeen)
	if newDelivery && awaitingPush {
		cp := cloneMessage(prefetched)
		m.pushEventLocked(Event{Type: "message", ThreadID: threadID, Message: &cp, Notify: true})
	}
	if newDelivery && !msg.IsSelf {
		if th := m.threads[threadID]; th != nil {
			changed := false
			if th.UnreadCount == 0 {
				th.UnreadCount = 1
				changed = true
			}
			if wm.TimestampMs > th.LastActivityMs {
				th.LastActivityMs = wm.TimestampMs
				th.Snippet = messageSnippet(msg)
				changed = true
			}
			if changed {
				cp := *th
				m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
			}
		}
	}
	if !isInitial && !alreadySeen {
		m.logger.Info().
			Int64("raw_tid", wm.ThreadKey).
			Int64("tid", threadID).
			Str("msg_id", wm.MessageId).
			Int64("sender_id", wm.SenderId).
			Str("kind", msg.Kind).
			Int64("ts_ms", wm.TimestampMs).
			Int("text_len", len(msg.Text)).
			Int("blobs", len(wm.BlobAttachments)).
			Int("atts", len(wm.Attachments)).
			Int("xmas", len(wm.XMAAttachments)).
			Msg("[MSG_TRACE] LS ingested")
	}
	m.signalHistoryWaitersLocked(threadID)
	if needPollFetch {
		go m.fetchPollDetails(wm.ThreadKey, threadID, wm.PollID)
	}
	if !isInitial && wm.SenderId != m.userID && wm.SenderId > 0 && m.contacts[wm.SenderId] == "" {
		go m.resolveUnknownSenders(threadID)
	}

	if kind != "unsent" && imgURL != "" && cachedImg == "" {
		target := "image"
		if fileURL != "" {
			// The bubble tracks the actual attachment, not its thumbnail.
			target = "thumbnail"
		}
		go m.asyncDownloadMessageAttachmentForSession(threadID, wm.MessageId, imgURL, "", imgMime, imgKey, target, 0, m.sessionGen, m.userID)
	}
	if kind != "unsent" && xmaPreviewURL != "" && cachedXMA == "" {
		go m.asyncDownloadMessageAttachmentForSession(threadID, wm.MessageId, xmaPreviewURL, "", xmaMime, xmaKey, "link_preview", 0, m.sessionGen, m.userID)
	}
	if kind != "unsent" && fileURL != "" && cachedFile == "" {
		go m.asyncDownloadMessageAttachmentForSession(threadID, wm.MessageId, fileURL, fileName, fileMime, fileKey, "file", fileSize, m.sessionGen, m.userID)
	}
}

func isAnimatedBlob(attType table.AttachmentType, mimes ...string) bool {
	if attType == table.AttachmentTypeAnimatedImage {
		return true
	}
	for _, m := range mimes {
		if strings.Contains(strings.ToLower(m), "image/gif") {
			return true
		}
	}
	return false
}

func defaultAttachmentName(mimeType string, attType table.AttachmentType) string {
	ext := extForFile("", mimeType, nil)
	switch {
	case attType == table.AttachmentTypeAudio || strings.HasPrefix(strings.ToLower(mimeType), "audio/"):
		return "audio" + ext
	case attType == table.AttachmentTypeVideo || strings.HasPrefix(strings.ToLower(mimeType), "video/"):
		return "video" + ext
	default:
		return "file" + ext
	}
}

func parseWrappedXMACall(xma *table.WrappedXMA) (ok bool, callType string, missed bool, summary string) {
	if xma == nil || xma.CTA == nil || !strings.HasPrefix(strings.ToLower(xma.CTA.Type_), "xma_rtc_") {
		return false, "", false, ""
	}
	ctaType := strings.ToLower(xma.CTA.Type_)
	isVideo := strings.Contains(ctaType, "video")
	missed = strings.Contains(ctaType, "missed")
	ongoing := strings.Contains(ctaType, "ongoing")
	callType = "audio"
	if isVideo {
		callType = "video"
	}
	title := strings.TrimSpace(xma.TitleText)
	sub := strings.TrimSpace(xma.SubtitleText)
	switch {
	case title != "" && sub != "":
		summary = title + " (" + sub + ")"
	case title != "":
		summary = title
	default:
		summary = formatCallSummary(isVideo, missed, ongoing, 0)
	}
	return true, callType, missed, summary
}

func (m *Manager) refreshUnencryptedLatest(threadID int64) {
	m.mu.Lock()
	if !m.loggedIn || !m.connected || m.cli == nil {
		m.mu.Unlock()
		return
	}
	if m.lastUnencRefresh == nil {
		m.lastUnencRefresh = make(map[int64]time.Time)
	}
	if time.Since(m.lastUnencRefresh[threadID]) < 30*time.Second {
		m.mu.Unlock()
		return
	}
	msgs := m.messages[threadID]
	if len(msgs) == 0 {
		m.mu.Unlock()
		return
	}
	newest := msgs[len(msgs)-1]
	cli := m.cli
	gen := m.sessionGen
	m.lastUnencRefresh[threadID] = time.Now()
	m.mu.Unlock()
	defer m.repairCommunityMedia(threadID)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	task := &socket.FetchMessagesTask{
		ThreadKey:            threadID,
		Direction:            1,
		ReferenceTimestampMs: newest.TimestampMs,
		ReferenceMessageId:   newest.ID,
		SyncGroup:            1,
		Cursor:               cli.GetCursor(1),
	}
	tbl, err := cli.ExecuteTasks(ctx, task)
	if err != nil {
		m.logger.Debug().Err(err).Int64("thread_id", threadID).Msg("refreshUnencryptedLatest failed")
		return
	}
	if tbl != nil && (len(tbl.LSInsertMessage) > 0 || len(tbl.LSUpsertMessage) > 0 || len(tbl.LSDeleteThenInsertMessage) > 0 || len(tbl.LSInsertNewMessageRange) > 0 || len(tbl.LSUpdateExistingMessageRange) > 0) {
		m.mu.Lock()
		if !m.loggedIn || m.cli != cli || m.sessionGen != gen {
			m.mu.Unlock()
			return
		}
		m.ingestLightspeedTableLocked(tbl, false, false, true)
		m.mu.Unlock()
		m.schedulePersistCacheSnapshot()
	}
}

func (m *Manager) asyncDownloadMessageAttachment(threadID int64, msgID, rawURL, fileName, mimeType, cacheKey, target string) {
	m.mu.RLock()
	gen := m.sessionGen
	expectedUID := m.userID
	m.mu.RUnlock()
	m.asyncDownloadMessageAttachmentForSession(threadID, msgID, rawURL, fileName, mimeType, cacheKey, target, 0, gen, expectedUID)
}

func (m *Manager) asyncDownloadMessageAttachmentForSession(threadID int64, msgID, rawURL, fileName, mimeType, cacheKey, target string, fileSize int64, gen uint64, expectedUID int64) {
	m.mu.RLock()
	current := m.sessionGen == gen && m.userID == expectedUID
	permFailed := m.permanentMediaFailed != nil && m.permanentMediaFailed[cacheKey]
	m.mu.RUnlock()
	if !current || permFailed {
		return
	}
	ctx := context.Background()
	if target == "file" || target == "image" {
		ctx = m.lightspeedDownloadContext(ctx, gen, threadID, msgID, target, fileSize)
	}
	var localPath string
	var dlErr error
	backoffs := []time.Duration{0, 1500 * time.Millisecond, 4 * time.Second}
	for attempt, wait := range backoffs {
		if wait > 0 {
			time.Sleep(wait)
			m.mu.RLock()
			ok := m.loggedIn && m.sessionGen == gen && m.userID == expectedUID
			m.mu.RUnlock()
			if !ok {
				return
			}
		}
		if target == "file" {
			localPath, dlErr = m.downloadHTTPFileErr(ctx, rawURL, fileName, mimeType, cacheKey)
		} else {
			localPath, dlErr = m.downloadHTTPImageErr(ctx, rawURL, mimeType, cacheKey)
		}
		if localPath != "" {
			break
		}
		if errors.Is(dlErr, errPermanentMedia) {
			m.mu.Lock()
			if m.sessionGen == gen && m.userID == expectedUID {
				if m.permanentMediaFailed == nil || len(m.permanentMediaFailed) >= 512 {
					m.permanentMediaFailed = make(map[string]bool)
				}
				m.permanentMediaFailed[cacheKey] = true
			}
			m.mu.Unlock()
			break
		}
		if attempt < len(backoffs)-1 {
			m.logger.Debug().Str("key", cacheKey).Int("attempt", attempt+1).Msg("Retrying message attachment download")
		}
	}
	if SyncTraceEnabled() && target == "file" {
		m.logger.Info().Str("ref", syncRef(msgID)).Bool("saved", localPath != "").
			Msg("[SYNC_TRACE] LS file download finished")
	}
	if localPath == "" {
		return
	}
	m.mu.Lock()
	if m.sessionGen != gen || m.userID != expectedUID {
		m.mu.Unlock()
		return
	}
	var updated *Message
	for _, existing := range m.messages[threadID] {
		if existing.ID == msgID {
			if existing.Kind == "unsent" {
				break
			}
			switch target {
			case "link_preview":
				existing.LinkImagePath = localPath
			case "file":
				existing.FilePath = localPath
				if existing.Kind == "" {
					existing.Kind = "file"
				}
				if isMediaPlaceholder(existing.Text) {
					existing.Text = ""
				}
			default:
				existing.ImagePath = localPath
				if isMediaPlaceholder(existing.Text) {
					existing.Text = ""
				}
			}
			cp := cloneMessage(existing)
			updated = &cp
			break
		}
	}
	if updated != nil {
		m.pushEventLocked(Event{Type: "message", ThreadID: threadID, Message: updated})
	}
	m.mu.Unlock()
	if updated != nil {
		m.schedulePersistCacheSnapshot()
	}
}

func (m *Manager) applyReactionLocked(threadID int64, targetMsgID, actorID, emoji string, publish bool) bool {
	if threadID <= 0 || targetMsgID == "" || actorID == "" {
		return false
	}
	for _, msg := range m.messages[threadID] {
		if msg.ID != targetMsgID {
			continue
		}
		if emoji == "" {
			if _, exists := msg.Reactions[actorID]; !exists {
				return false
			}
			delete(msg.Reactions, actorID)
			if len(msg.Reactions) == 0 {
				msg.Reactions = nil
			}
		} else {
			if msg.Reactions == nil {
				msg.Reactions = make(map[string]string)
			} else if msg.Reactions[actorID] == emoji {
				return false
			}
			msg.Reactions[actorID] = emoji
		}
		if publish {
			cp := cloneMessage(msg)
			m.pushEventLocked(Event{Type: "message", ThreadID: threadID, Message: &cp})
			if emoji != "" && msg.IsSelf {
				if actorNum, err := strconv.ParseInt(actorID, 10, 64); err == nil && actorNum != 0 && actorNum != m.userID {
					if th := m.threads[threadID]; th != nil {
						actorName := strings.TrimSpace(m.resolveSenderNameLocked(actorNum, false, ""))
						if (actorName == "" || actorName == actorID) && (th.ThreadType == 0 || table.ThreadType(th.ThreadType).IsOneToOne()) && th.Name != "" {
							actorName = th.Name
						}
						if actorName != "" {
							th.Snippet = fmt.Sprintf("%s reacted %s to your message", actorName, emoji)
							nowMs := time.Now().UnixMilli()
							if nowMs > th.LastActivityMs {
								th.LastActivityMs = nowMs
							}
							thCp := *th
							m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &thCp})
						}
					}
				}
			}
		}
		return true
	}
	return false
}

func isMediaPlaceholder(text string) bool {
	return text == "[E2EE message]" ||
		text == "[E2EE image]" ||
		text == "[E2EE sticker]" ||
		text == "[E2EE attachment]" ||
		text == "[E2EE file]" ||
		text == "[E2EE audio]" ||
		text == "[E2EE video]" ||
		text == "[image]" ||
		text == "[sticker]" ||
		text == "[video]" ||
		text == "[audio]" ||
		text == "[attachment]" ||
		text == "[Message could not be decrypted]"
}

func isAudioMessage(msg *Message) bool {
	if msg == nil {
		return false
	}
	if msg.Kind == "audio" || msg.Kind == "voice" {
		return true
	}
	lowerMime := strings.ToLower(msg.FileMime)
	if strings.HasPrefix(lowerMime, "audio/") {
		return true
	}
	lowerName := strings.ToLower(msg.FileName)
	return strings.HasPrefix(lowerName, "voice_note") ||
		strings.HasSuffix(lowerName, ".ogg") ||
		strings.HasSuffix(lowerName, ".opus") ||
		strings.HasSuffix(lowerName, ".m4a") ||
		strings.HasSuffix(lowerName, ".mp3") ||
		strings.HasSuffix(lowerName, ".wav") ||
		strings.HasSuffix(lowerName, ".aac")
}

func isVoiceMessage(msg *Message) bool {
	name := strings.ToLower(strings.TrimSpace(msg.FileName))
	return msg.Kind == "voice" || (isAudioMessage(msg) &&
		(name == "voice message" || strings.HasPrefix(name, "voice_note.")))
}

func messageSnippet(msg *Message) string {
	if msg == nil {
		return ""
	}
	if msg.Text != "" {
		return msg.Text
	}
	if msg.Kind == "call" {
		return formatCallSummary(msg.CallType == "video", msg.CallMissed, false, 0)
	}
	if isVoiceMessage(msg) {
		if msg.AudioDurationMs >= 500 {
			sec := int((msg.AudioDurationMs + 500) / 1000)
			return fmt.Sprintf("🎤 Voice message (%d:%02d)", sec/60, sec%60)
		}
		return "🎤 Voice message"
	}
	if msg.FileName != "" {
		return "[File] " + msg.FileName
	}
	if msg.FilePath != "" || msg.Kind == "audio" {
		return "[File]"
	}
	if msg.ImagePath != "" {
		return "[Image]"
	}
	if msg.LinkTitle != "" {
		return msg.LinkTitle
	}
	return msg.LinkURL
}

func (m *Manager) latestMessageSnippetLocked(threadID int64) string {
	list := m.messages[threadID]
	if len(list) == 0 {
		return ""
	}
	return messageSnippet(list[len(list)-1])
}

func (m *Manager) refreshThreadSnippetFromMsgLocked(msg *Message, publish bool) {
	if msg == nil {
		return
	}
	th, ok := m.threads[msg.ThreadID]
	if !ok {
		return
	}
	list := m.messages[msg.ThreadID]
	isLatest := len(list) > 0 && list[len(list)-1].ID == msg.ID
	if msg.TimestampMs < th.LastActivityMs && !(isLatest && strings.TrimSpace(th.Snippet) == "") {
		return
	}
	changed := false
	if msg.TimestampMs > th.LastActivityMs {
		th.LastActivityMs = msg.TimestampMs
		changed = true
	}
	if (msg.TimestampMs >= th.LastActivityMs || isLatest) && th.LastMessageIsSelf != msg.IsSelf {
		th.LastMessageIsSelf = msg.IsSelf
		changed = true
	}
	if snippet := messageSnippet(msg); snippet != "" && th.Snippet != snippet {
		th.Snippet = snippet
		changed = true
	}
	// The raw snippet can stay the same when metadata arrives for the latest
	// message. Publish if that metadata changes how the inbox should show it.
	if isLatest && m.threadPreviewLocked(th) != th.Snippet {
		changed = true
	}
	if changed && publish {
		cp := *th
		m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
	}
}

func clearMessageForUnsent(msg *Message) {
	if msg == nil {
		return
	}
	msg.Text = "Message unsent"
	msg.Kind = "unsent"
	msg.CallType = ""
	msg.CallMissed = false
	msg.FileName = ""
	msg.FileSize = 0
	msg.FileMime = ""
	msg.FilePath = ""
	msg.ImagePath = ""
	msg.LinkURL = ""
	msg.LinkTitle = ""
	msg.LinkDesc = ""
	msg.LinkImagePath = ""
	msg.ReplyToID = ""
	msg.ReplyToSender = ""
	msg.ReplyToText = ""
	msg.Reactions = nil
}

func (m *Manager) markMessageUnsentLocked(threadID int64, messageID string, publish bool) bool {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return false
	}
	apply := func(tid int64, msgs []*Message) bool {
		for _, msg := range msgs {
			if msg == nil || msg.ID != messageID {
				continue
			}
			clearMessageForUnsent(msg)
			m.refreshThreadSnippetFromMsgLocked(msg, publish)
			if publish {
				cp := cloneMessage(msg)
				m.pushEventLocked(Event{Type: "message", ThreadID: tid, Message: &cp})
			}
			return true
		}
		return false
	}
	if threadID > 0 {
		if apply(threadID, m.messages[threadID]) {
			return true
		}
	}
	for tid, msgs := range m.messages {
		if tid == threadID {
			continue
		}
		if apply(tid, msgs) {
			return true
		}
	}
	return false
}

func (m *Manager) applyMessageEditLocked(threadID int64, messageID, newText string, editCount, editedAtMs int64, publish bool) bool {
	if messageID == "" || newText == "" {
		return false
	}
	updateMsg := func(tid int64, msgs []*Message) bool {
		for _, msg := range msgs {
			if msg == nil || msg.ID != messageID {
				continue
			}
			if msg.Kind == "unsent" || (editCount > 0 && editCount < msg.EditCount) ||
				(editedAtMs > 0 && editedAtMs < msg.EditedAtMs) {
				return false
			}
			edText := newText
			if (tid == MetaAIMessengerID || msg.SenderID == MetaAIMessengerID) && !msg.IsSelf {
				edText = cleanAIMarkdown(edText)
			}
			if editCount == 0 && editedAtMs == 0 {
				editCount = 1
			}
			if msg.Text == edText && editCount <= msg.EditCount && editedAtMs <= msg.EditedAtMs {
				return false
			}
			msg.Text = edText
			msg.EditCount = max(msg.EditCount, editCount)
			msg.EditedAtMs = max(msg.EditedAtMs, editedAtMs)
			m.refreshThreadSnippetFromMsgLocked(msg, publish)
			if publish {
				cp := cloneMessage(msg)
				m.pushEventLocked(Event{Type: "message", ThreadID: tid, Message: &cp})
			}
			return true
		}
		return false
	}
	if threadID > 0 {
		if updateMsg(threadID, m.messages[threadID]) {
			return true
		}
	}
	for tid, msgs := range m.messages {
		if tid == threadID {
			continue
		}
		if updateMsg(tid, msgs) {
			return true
		}
	}
	return false
}

func (m *Manager) backfillRepliesToMsgLocked(target *Message, publish bool) {
	if target == nil || target.ID == "" {
		return
	}
	snippet := messageSnippet(target)
	if snippet == "" {
		return
	}
	for _, other := range m.messages[target.ThreadID] {
		if other == nil || other.ReplyToID != target.ID {
			continue
		}
		updated := false
		if other.ReplyToSender == "" && target.SenderName != "" {
			other.ReplyToSender = target.SenderName
			updated = true
		}
		if other.ReplyToText == "" || other.ReplyToText == "[Message]" || other.ReplyToText == "[message]" {
			other.ReplyToText = snippet
			updated = true
		}
		if updated && publish {
			cp := cloneMessage(other)
			m.pushEventLocked(Event{Type: "message", ThreadID: other.ThreadID, Message: &cp})
		}
	}
}

func (m *Manager) upsertMessageLocked(msg *Message, publish bool, notify ...bool) {
	shouldNotify := len(notify) > 0 && notify[0] && !msg.IsSelf
	m.enrichCallMessageDurationLocked(msg)
	if page := m.historyFetch[msg.ThreadID]; page != nil {
		page.add(msg)
	}
	if m.messages == nil {
		m.messages = make(map[int64][]*Message)
	}
	if m.msgSeen == nil {
		m.msgSeen = make(map[int64]map[string]struct{})
	}
	seen, ok := m.msgSeen[msg.ThreadID]
	if !ok {
		seen = make(map[string]struct{})
		m.msgSeen[msg.ThreadID] = seen
	}
	if _, dup := seen[msg.ID]; dup {
		for _, existing := range m.messages[msg.ThreadID] {
			if existing.ID != msg.ID {
				continue
			}
			if msg.Kind == "unsent" {
				if existing.Kind != "unsent" || existing.LinkURL != "" || existing.LinkTitle != "" || existing.ImagePath != "" || existing.FilePath != "" {
					clearMessageForUnsent(existing)
					m.refreshThreadSnippetFromMsgLocked(existing, publish)
					if publish {
						cp := cloneMessage(existing)
						m.pushEventLocked(Event{Type: "message", ThreadID: msg.ThreadID, Message: &cp})
					}
				}
				return
			}
			if existing.Kind == "unsent" {
				return
			}
			changed := false
			if strings.TrimSpace(existing.Text) == "" && existing.ImagePath == "" && existing.FilePath == "" && msg.Text == "[image]" {
				existing.Text = msg.Text
				changed = true
			}
			if existing.Kind == "call" && !existing.CallMissed && !hasCallDuration(existing.Text) && hasCallDuration(msg.Text) {
				existing.Text = msg.Text
				changed = true
			}
			acceptText := (existing.EditCount == 0 && existing.EditedAtMs == 0) ||
				msg.EditCount > existing.EditCount || msg.EditedAtMs > existing.EditedAtMs
			if acceptText && existing.Kind != "call" && msg.Text != "" && !isMediaPlaceholder(msg.Text) &&
				(msg.Text != existing.Text || msg.EditCount > existing.EditCount || msg.EditedAtMs > existing.EditedAtMs) {
				existing.Text = msg.Text
				existing.EditCount = max(existing.EditCount, msg.EditCount)
				existing.EditedAtMs = max(existing.EditedAtMs, msg.EditedAtMs)
				changed = true
			}
			if strings.HasPrefix(msg.Text, "[Poll]") && msg.Text != existing.Text {
				existing.Text = msg.Text
				changed = true
			}
			if msg.Kind == "poll" || msg.PollID != 0 {
				if existing.Kind != "poll" {
					existing.Kind = "poll"
					changed = true
				}
				if msg.PollID != 0 && existing.PollID != msg.PollID {
					existing.PollID = msg.PollID
					changed = true
				}
				if msg.PollQuestion != "" && existing.PollQuestion != msg.PollQuestion {
					existing.PollQuestion = msg.PollQuestion
					changed = true
				}
				if !slices.Equal(existing.PollOptions, msg.PollOptions) && len(msg.PollOptions) > 0 {
					existing.PollOptions = slices.Clone(msg.PollOptions)
					changed = true
				}
			}
			if existing.Kind == "" && msg.Kind != "" {
				existing.Kind = msg.Kind
				if existing.CallType == "" {
					existing.CallType = msg.CallType
				}
				existing.CallMissed = msg.CallMissed
				if isMediaPlaceholder(existing.Text) && msg.Kind != "call" {
					existing.Text = ""
				}
				changed = true
			}
			if existing.FileName == "" && msg.FileName != "" {
				existing.FileName = msg.FileName
				if isMediaPlaceholder(existing.Text) {
					existing.Text = ""
				}
				changed = true
			}
			if existing.FileSize == 0 && msg.FileSize > 0 {
				existing.FileSize = msg.FileSize
				changed = true
			}
			if existing.FileMime == "" && msg.FileMime != "" {
				existing.FileMime = msg.FileMime
				changed = true
			}
			if existing.FilePath == "" && msg.FilePath != "" {
				existing.FilePath = msg.FilePath
				if isMediaPlaceholder(existing.Text) {
					existing.Text = ""
				}
				changed = true
			}
			if existing.ImagePath == "" && msg.ImagePath != "" {
				existing.ImagePath = msg.ImagePath
				if isMediaPlaceholder(existing.Text) {
					existing.Text = ""
				}
				changed = true
			}
			if existing.LinkURL == "" && msg.LinkURL != "" {
				existing.LinkURL = msg.LinkURL
				changed = true
			}
			if existing.LinkTitle == "" && msg.LinkTitle != "" {
				existing.LinkTitle = msg.LinkTitle
				if isMediaPlaceholder(existing.Text) {
					existing.Text = ""
				}
				changed = true
			}
			if existing.LinkDesc == "" && msg.LinkDesc != "" {
				existing.LinkDesc = msg.LinkDesc
				changed = true
			}
			if len(msg.Suggestions) > 0 && !slices.Equal(existing.Suggestions, msg.Suggestions) {
				existing.Suggestions = slices.Clone(msg.Suggestions)
				changed = true
			}
			if existing.LinkImagePath == "" && msg.LinkImagePath != "" {
				existing.LinkImagePath = msg.LinkImagePath
				changed = true
			}
			if len(msg.Reactions) > 0 {
				if existing.Reactions == nil {
					existing.Reactions = make(map[string]string, len(msg.Reactions))
				}
				for actor, emoji := range msg.Reactions {
					if emoji != "" && existing.Reactions[actor] != emoji {
						existing.Reactions[actor] = emoji
						changed = true
					}
				}
			}
			if existing.ReplyToID == "" && msg.ReplyToID != "" {
				existing.ReplyToID = msg.ReplyToID
				changed = true
			}
			if existing.ReplyToSender == "" && msg.ReplyToSender != "" {
				existing.ReplyToSender = msg.ReplyToSender
				changed = true
			}
			isGenericReply := existing.ReplyToText == "" || existing.ReplyToText == "[Message]" || existing.ReplyToText == "[message]"
			msgHasRealReply := msg.ReplyToText != "" && msg.ReplyToText != "[Message]" && msg.ReplyToText != "[message]"
			if isGenericReply && msgHasRealReply {
				existing.ReplyToText = msg.ReplyToText
				changed = true
			}
			if changed {
				m.backfillRepliesToMsgLocked(existing, publish)
				m.refreshThreadSnippetFromMsgLocked(existing, publish)
				if publish {
					cp := cloneMessage(existing)
					m.pushEventLocked(Event{Type: "message", ThreadID: msg.ThreadID, Message: &cp})
				}
			}
			if publish && changed {
				m.logger.Info().
					Int64("tid", msg.ThreadID).
					Str("msg_id", msg.ID).
					Str("existing_kind", existing.Kind).
					Str("new_kind", msg.Kind).
					Bool("changed", changed).
					Int("existing_text_len", len(existing.Text)).
					Int("new_text_len", len(msg.Text)).
					Msg("[MSG_TRACE] upsert dup")
			}
			break
		}
		return
	}
	seen[msg.ID] = struct{}{}

	msgLess := func(a, b *Message) bool {
		if a.TimestampMs != b.TimestampMs {
			return a.TimestampMs < b.TimestampMs
		}
		return a.ID < b.ID
	}
	list := m.messages[msg.ThreadID]
	if n := len(list); n == 0 || !msgLess(msg, list[n-1]) {
		list = append(list, msg)
	} else {
		idx := sort.Search(n, func(i int) bool { return msgLess(msg, list[i]) })
		list = append(list, nil)
		copy(list[idx+1:], list[idx:])
		list[idx] = msg
	}
	capLen := maxMessagesPerChat
	if m.historyCap != nil && m.historyCap[msg.ThreadID] > capLen {
		capLen = m.historyCap[msg.ThreadID]
	}
	if len(list) > capLen {
		dropped := list[:len(list)-capLen]
		if th := m.threads[msg.ThreadID]; th != nil {
			th.EvictedMessageThroughMs = max(th.EvictedMessageThroughMs, dropped[len(dropped)-1].TimestampMs)
		}
		for i, d := range dropped {
			delete(seen, d.ID)
			dropped[i] = nil
		}
		list = list[len(list)-capLen:]
		if r := m.ranges[msg.ThreadID]; r != nil && len(list) > 0 && list[0] != nil {
			if r.MinTimestampMs == 0 || r.MinTimestampMs < list[0].TimestampMs {
				r.MinTimestampMs = list[0].TimestampMs
				r.MinMessageID = list[0].ID
				r.HasMoreBefore = true
			}
		}
		if publish {
			_, retained := seen[msg.ID]
			m.logger.Info().
				Int64("tid", msg.ThreadID).
				Bool("incoming_evicted", !retained).
				Int("evicted", len(dropped)).
				Int("kept", len(list)).
				Msg("[MSG_TRACE] upsert evicted")
		}
	}
	m.messages[msg.ThreadID] = list

	m.refreshThreadSnippetFromMsgLocked(msg, publish)
	m.backfillRepliesToMsgLocked(msg, publish)
	if th := m.threads[msg.ThreadID]; th != nil && th.PinnedMessageID == msg.ID && th.PinnedMessageText == "" {
		th.PinnedMessageText = messageSnippet(msg)
		th.PinnedMessageSender = msg.SenderName
		if publish {
			cp := *th
			m.pushEventLocked(Event{Type: "thread_update", ThreadID: th.ID, Thread: &cp})
		}
	}

	if publish {
		cp := cloneMessage(msg)
		m.pushEventLocked(Event{Type: "message", ThreadID: msg.ThreadID, Message: &cp, Notify: shouldNotify})
		m.logger.Info().
			Int64("tid", msg.ThreadID).
			Str("msg_id", msg.ID).
			Str("kind", msg.Kind).
			Int64("ts_ms", msg.TimestampMs).
			Int("list_len", len(list)).
			Uint64("seq", m.seq).
			Msg("[MSG_TRACE] upsert new")
		if msg.LinkURL != "" && (msg.LinkTitle == "" || msg.LinkDesc == "" || msg.LinkImagePath == "") {
			go m.scheduleLinkPreview(msg.ThreadID, msg.ID, msg.LinkURL)
		}
	}
}
