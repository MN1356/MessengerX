package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"messenger-bb10/backend/internal/client"
	"messenger-bb10/backend/internal/store"
)

// Service defines the backend operations exposed by the HTTP API.
type Service interface {
	Status() client.Status
	Login(ctx context.Context, xs, cUser, datr string) (*client.Status, error)
	LoginRaw(ctx context.Context, raw string) (*client.Status, error)
	StartNativeLogin(ctx context.Context, platform string) (*client.NativeLoginStep, error)
	SubmitNativeLogin(ctx context.Context, inputs map[string]string, cookiesRaw string) (*client.NativeLoginStep, error)
	CancelNativeLogin(ctx context.Context) (*client.NativeLoginStep, error)
	Logout() error
	Threads() ([]client.Thread, error)
	LoadMoreThreads(ctx context.Context) ([]client.Thread, error)
	Messages(ctx context.Context, threadID int64) ([]client.Message, bool, error)
	LoadHistory(ctx context.Context, threadID int64) ([]client.Message, bool, error)
	Send(ctx context.Context, threadID int64, text, replyToID string) (*client.Message, error)
	SendWithOptions(ctx context.Context, threadID int64, text, replyToID string, hotEmojiSize int32) (*client.Message, error)
	SendWithMentions(ctx context.Context, threadID int64, text, replyToID string, hotEmojiSize int32, mentions []client.MentionInput) (*client.Message, error)
	SendMediaWithOptions(ctx context.Context, threadID int64, filePath string, isVoice bool, durationMS int) (*client.Message, error)
	SendMediaCompressed(ctx context.Context, threadID int64, filePath string, isVoice bool, durationMS int, compress bool) (*client.Message, error)
	SendMediaFull(ctx context.Context, threadID int64, filePath string, isVoice bool, durationMS int, compress bool, caption string) (*client.Message, error)
	ExtractGifFrames(rawPath string) (*client.GifFramesResult, error)
	RotateImage90(rawPath string) (string, error)
	MarkRead(ctx context.Context, threadID int64) error
	React(ctx context.Context, threadID int64, messageID, emoji string) error
	EditMessage(ctx context.Context, threadID int64, messageID, newText string) error
	ForwardMessage(ctx context.Context, fromThreadID int64, messageID string, toThreadID int64) error
	SearchContacts(ctx context.Context, query string) ([]client.ContactView, error)
	SearchMessages(query string, limit int) ([]client.MessageSearchResult, error)
	RecentCalls(limit int) []client.CallHistoryEntry
	SearchGifs(ctx context.Context, query, apiKey string, limit int) ([]client.GifItem, error)
	SearchStickers(ctx context.Context, query, apiKey string, limit int) ([]client.GifItem, error)
	SendGifURL(ctx context.Context, threadID int64, gifURL string) (*client.Message, error)
	ListAccounts() []store.AccountSummary
	SwitchAccount(ctx context.Context, userID int64) (*client.Status, error)
	DeleteAccount(userID int64) error
	VotePoll(ctx context.Context, threadID, pollID int64, selectedOptionIDs []int64, addedOptions ...string) error
	CreatePoll(ctx context.Context, threadID int64, question string, options []string) error
	CreateGroup(ctx context.Context, participantIDs []int64, name string) (*client.Thread, error)
	Unsend(ctx context.Context, threadID int64, messageID string) error
	SetTyping(ctx context.Context, threadID int64, typing bool) error
	WaitEvents(ctx context.Context, sinceSeq uint64, timeout time.Duration) (uint64, []client.Event)
	ReconnectE2EE()
	ForceReconnect()
	ForceReconnectAll()
	RestoreHistoryPIN(ctx context.Context, pin string) error
	StartCall(ctx context.Context, threadID int64, callType string) (*client.CallEvent, error)
	AcceptCall(ctx context.Context) (*client.CallEvent, error)
	HangupCall(ctx context.Context) error
	SetCallMediaState(ctx context.Context, audioEnabled, videoEnabled *bool) error
	StreamCallAudioRx(ctx context.Context, w io.Writer, flush func()) error
	StreamCallVideoRx(ctx context.Context, w io.Writer, flush func()) error
	WriteCallAudioTx(ctx context.Context, r io.Reader) error
	WriteCallVideoTx(ctx context.Context, r io.Reader) error
	CheckUpdate(ctx context.Context, currentVersion string, force bool) (*client.UpdateInfo, error)
	DownloadUpdate(ctx context.Context, currentVersion string) (*client.UpdateInfo, error)
	Logs() string
	GetThreadParticipants(threadID int64) ([]client.ParticipantView, error)
	RenameThread(ctx context.Context, threadID int64, name string) error
	SetThreadImage(ctx context.Context, threadID int64, filePath string) error
	AddParticipants(ctx context.Context, threadID int64, contactIDs []int64) error
	RemoveParticipant(ctx context.Context, threadID int64, contactID int64) error
	UpdateAdmin(ctx context.Context, threadID int64, contactID int64, isAdmin bool) error
	MuteThread(ctx context.Context, threadID int64, expireMs int64) error
	AcceptMessageRequest(ctx context.Context, threadID int64) error
	DeleteThread(ctx context.Context, threadID int64) error
	DeleteMessageForMe(ctx context.Context, threadID int64, messageID string) error
	SetUserBlockStatus(ctx context.Context, userID int64, block bool) error
	SetActiveStatus(ctx context.Context, visible bool) error
	ActiveStatusVisible() bool
	SetNickname(ctx context.Context, threadID, contactID int64, nickname string) error
	SetQuickEmoji(ctx context.Context, threadID int64, emoji string) error
	SetPinnedMessage(ctx context.Context, threadID int64, messageID string, pinned bool) error
	BumpMessage(ctx context.Context, threadID int64, messageID string) error
	SetDisappearing(ctx context.Context, threadID int64, ttlSeconds int64) error
	MarkUnread(ctx context.Context, threadID int64) error
	RestrictThread(ctx context.Context, threadID int64, restrict bool) error
	SetReadReceipts(enabled bool)
	ReadReceiptsEnabled() bool
	RefreshThreadInfo(ctx context.Context, threadID int64) (*client.Thread, error)
	CacheStats() (int64, int)
	ClearMediaCache() (int64, int, error)
	Stories(ctx context.Context, force bool) ([]client.StoryBucket, error)
	StoryBucketCards(ctx context.Context, bucketID string, force bool) (*client.StoryBucket, []client.StoryCard, error)
	DownloadStoryMedia(ctx context.Context, bucketID, cardID string) (*client.StoryCard, error)
	HydrateStoryPreviews(ctx context.Context, bucketIDs []string) ([]client.StoryPreviewInfo, error)
}

// NewHandler returns an http.Handler serving all daemon REST and long-poll endpoints without auth.
func NewHandler(svc Service) http.Handler {
	return NewHandlerWithToken(svc, "")
}

// NewHandlerWithToken returns an http.Handler that enforces X-MessengerX-Token when authToken is non-empty.
func NewHandlerWithToken(svc Service, authToken string) http.Handler {
	mux := http.NewServeMux()
	h := &handler{svc: svc}
	mux.HandleFunc("GET /health", h.health)
	mux.HandleFunc("POST /login", h.login)
	mux.HandleFunc("POST /login/native/start", h.nativeLoginStart)
	mux.HandleFunc("POST /login/native/step", h.nativeLoginStep)
	mux.HandleFunc("POST /login/native/cancel", h.nativeLoginCancel)
	mux.HandleFunc("POST /logout", h.logout)
	mux.HandleFunc("GET /threads", h.threads)
	mux.HandleFunc("POST /threads/more", h.moreThreads)
	mux.HandleFunc("GET /threads/{id}/messages", h.messages)
	mux.HandleFunc("POST /threads/{id}/history", h.history)
	mux.HandleFunc("POST /threads/{id}/send", h.send)
	mux.HandleFunc("POST /threads/{id}/send-media", h.sendMedia)
	mux.HandleFunc("POST /threads/{id}/read", h.markRead)
	mux.HandleFunc("POST /threads/{id}/react", h.react)
	mux.HandleFunc("POST /threads/{id}/edit", h.edit)
	mux.HandleFunc("POST /threads/{id}/forward", h.forward)
	mux.HandleFunc("GET /contacts", h.contacts)
	mux.HandleFunc("GET /search", h.searchMessages)
	mux.HandleFunc("GET /calls", h.recentCalls)
	mux.HandleFunc("GET /gifs", h.searchGifs)
	mux.HandleFunc("GET /stickers", h.searchStickers)
	mux.HandleFunc("GET /gif-frames", h.gifFrames)
	mux.HandleFunc("POST /media/rotate", h.rotateMedia)
	mux.HandleFunc("POST /threads/{id}/send-gif", h.sendGif)
	mux.HandleFunc("GET /accounts", h.listAccounts)
	mux.HandleFunc("POST /accounts/switch", h.switchAccount)
	mux.HandleFunc("DELETE /accounts/{id}", h.deleteAccount)
	mux.HandleFunc("POST /threads/{id}/poll/vote", h.votePoll)
	mux.HandleFunc("POST /threads/{id}/poll", h.createPoll)
	mux.HandleFunc("POST /groups", h.createGroup)
	mux.HandleFunc("POST /threads/{id}/unsend", h.unsend)
	mux.HandleFunc("POST /threads/{id}/delete-for-me", h.deleteForMe)
	mux.HandleFunc("POST /threads/{id}/typing", h.typing)
	mux.HandleFunc("GET /threads/{id}/participants", h.participants)
	mux.HandleFunc("POST /threads/{id}/rename", h.renameThread)
	mux.HandleFunc("POST /threads/{id}/image", h.setThreadImage)
	mux.HandleFunc("POST /threads/{id}/participants/add", h.addParticipants)
	mux.HandleFunc("POST /threads/{id}/participants/remove", h.removeParticipant)
	mux.HandleFunc("POST /threads/{id}/admin", h.updateAdmin)
	mux.HandleFunc("POST /threads/{id}/mute", h.muteThread)
	mux.HandleFunc("POST /threads/{id}/accept", h.acceptRequest)
	mux.HandleFunc("POST /threads/{id}/delete", h.deleteThread)
	mux.HandleFunc("POST /users/{id}/block", h.blockUser)
	mux.HandleFunc("POST /settings/presence", h.setPresence)
	mux.HandleFunc("POST /settings/read-receipts", h.setReadReceipts)
	mux.HandleFunc("POST /threads/{id}/nickname", h.setNickname)
	mux.HandleFunc("POST /threads/{id}/emoji", h.setQuickEmoji)
	mux.HandleFunc("POST /threads/{id}/pin", h.setPinnedMessage)
	mux.HandleFunc("POST /threads/{id}/messages/{msgId}/bump", h.bumpMessage)
	mux.HandleFunc("POST /threads/{id}/disappearing", h.setDisappearing)
	mux.HandleFunc("POST /threads/{id}/unread", h.markUnread)
	mux.HandleFunc("POST /threads/{id}/restrict", h.restrictThread)
	mux.HandleFunc("POST /threads/{id}/refresh-info", h.refreshThreadInfo)
	mux.HandleFunc("GET /cache/stats", h.cacheStats)
	mux.HandleFunc("POST /cache/clear", h.clearCache)
	mux.HandleFunc("GET /stories", h.stories)
	mux.HandleFunc("POST /stories/previews", h.storyPreviews)
	mux.HandleFunc("GET /stories/{id}", h.storyBucket)
	mux.HandleFunc("POST /stories/{id}/media", h.storyMedia)
	mux.HandleFunc("POST /e2ee/reconnect", h.reconnectE2EE)
	mux.HandleFunc("POST /reconnect", h.reconnect)
	mux.HandleFunc("POST /e2ee/pin", h.restorePIN)
	mux.HandleFunc("POST /call/start", h.startCall)
	mux.HandleFunc("POST /call/accept", h.acceptCall)
	mux.HandleFunc("POST /call/hangup", h.hangupCall)
	mux.HandleFunc("POST /call/media", h.callMedia)
	mux.HandleFunc("GET /call/audio/rx", h.callAudioRx)
	mux.HandleFunc("GET /call/video/rx", h.callVideoRx)
	mux.HandleFunc("POST /call/audio/tx", h.callAudioTx)
	mux.HandleFunc("POST /call/video/tx", h.callVideoTx)
	mux.HandleFunc("GET /update/check", h.checkUpdate)
	mux.HandleFunc("POST /update/download", h.downloadUpdate)
	mux.HandleFunc("GET /logs", h.logs)
	mux.HandleFunc("GET /selftest", h.selfTest)
	mux.HandleFunc("GET /events", h.events)
	mux.HandleFunc("POST /events/{seq}/claim-notification", h.claimMessageNotification)
	secured := recoverMiddleware(mux)
	if authToken == "" {
		return secured
	}
	expected := []byte(authToken)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("X-MessengerX-Token")
		if subtle.ConstantTimeCompare([]byte(got), expected) != 1 {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		secured.ServeHTTP(w, r)
	})
}

type handler struct {
	svc Service
}

func (h *handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, struct {
		client.Status
		CPUSeconds float64 `json:"cpu_seconds"`
	}{
		Status:     h.svc.Status(),
		CPUSeconds: cpuSeconds(),
	})
}

func (h *handler) selfTest(w http.ResponseWriter, r *http.Request) {
	steps := runSelfTest(r.Context())
	allOK := true
	for _, s := range steps {
		if !s.OK {
			allOK = false
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          allOK,
		"cpu_seconds": cpuSeconds(),
		"steps":       steps,
	})
}

type loginRequest struct {
	XS    string `json:"xs"`
	CUser string `json:"c_user"`
	Datr  string `json:"datr"`
	Raw   string `json:"raw"`
}

func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<18)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	var (
		st  *client.Status
		err error
	)
	if strings.TrimSpace(req.Raw) != "" {
		st, err = h.svc.LoginRaw(r.Context(), req.Raw)
	} else {
		st, err = h.svc.Login(r.Context(), req.XS, req.CUser, req.Datr)
	}
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

type nativeLoginStartRequest struct {
	Platform string `json:"platform"`
}

func (h *handler) nativeLoginStart(w http.ResponseWriter, r *http.Request) {
	var req nativeLoginStartRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	step, err := h.svc.StartNativeLogin(r.Context(), req.Platform)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, step)
}

type nativeLoginStepRequest struct {
	Inputs     map[string]string `json:"inputs"`
	CookiesRaw string            `json:"cookies_raw"`
}

func (h *handler) nativeLoginStep(w http.ResponseWriter, r *http.Request) {
	var req nativeLoginStepRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<18)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	step, err := h.svc.SubmitNativeLogin(r.Context(), req.Inputs, req.CookiesRaw)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, step)
}

func (h *handler) nativeLoginCancel(w http.ResponseWriter, r *http.Request) {
	step, err := h.svc.CancelNativeLogin(r.Context())
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, step)
}

func (h *handler) logout(w http.ResponseWriter, _ *http.Request) {
	if err := h.svc.Logout(); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) reconnectE2EE(w http.ResponseWriter, _ *http.Request) {
	h.svc.ReconnectE2EE()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) reconnect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Soft bool `json:"soft"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}
	if body.Soft {
		go h.svc.ForceReconnect()
	} else {
		go h.svc.ForceReconnectAll()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

type pinRequest struct {
	PIN string `json:"pin"`
}

func (h *handler) restorePIN(w http.ResponseWriter, r *http.Request) {
	var req pinRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.RestoreHistoryPIN(r.Context(), req.PIN); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.svc.Status())
}

func (h *handler) logs(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"logs": h.svc.Logs()})
}

func (h *handler) threads(w http.ResponseWriter, _ *http.Request) {
	list, err := h.svc.Threads()
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	if list == nil {
		list = []client.Thread{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": list})
}

func (h *handler) moreThreads(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.LoadMoreThreads(r.Context())
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	if list == nil {
		list = []client.Thread{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": list})
}

func (h *handler) messages(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	msgs, hasMore, err := h.svc.Messages(r.Context(), threadID)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	if msgs == nil {
		msgs = []client.Message{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"messages": msgs,
		"has_more": hasMore,
	})
}

func (h *handler) history(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	msgs, hasMore, err := h.svc.LoadHistory(r.Context(), threadID)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	if msgs == nil {
		msgs = []client.Message{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"messages": msgs,
		"has_more": hasMore,
	})
}

type sendRequest struct {
	Text         string                `json:"text"`
	ReplyToID    string                `json:"reply_to_id"`
	HotEmojiSize int32                 `json:"hot_emoji_size,omitempty"`
	Mentions     []client.MentionInput `json:"mentions,omitempty"`
}

func (h *handler) send(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req sendRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	var msg *client.Message
	switch {
	case len(req.Mentions) > 0:
		msg, err = h.svc.SendWithMentions(r.Context(), threadID, req.Text, req.ReplyToID, req.HotEmojiSize, req.Mentions)
	case req.HotEmojiSize > 0:
		msg, err = h.svc.SendWithOptions(r.Context(), threadID, req.Text, req.ReplyToID, req.HotEmojiSize)
	default:
		msg, err = h.svc.Send(r.Context(), threadID, req.Text, req.ReplyToID)
	}
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, msg)
}

type sendMediaRequest struct {
	Path       string `json:"path"`
	IsVoice    bool   `json:"is_voice"`
	DurationMS int    `json:"duration_ms"`
	Compress   bool   `json:"compress"`
	Caption    string `json:"caption,omitempty"`
}

func (h *handler) sendMedia(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req sendMediaRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	msg, err := h.svc.SendMediaFull(r.Context(), threadID, req.Path, req.IsVoice, req.DurationMS, req.Compress, req.Caption)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, msg)
}

func (h *handler) markRead(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.svc.MarkRead(r.Context(), threadID); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type reactRequest struct {
	MessageID string `json:"message_id"`
	Emoji     string `json:"emoji"`
}

func (h *handler) react(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req reactRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.React(r.Context(), threadID, req.MessageID, req.Emoji); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type votePollRequest struct {
	PollID          string   `json:"poll_id"`
	SelectedOptions []string `json:"selected_options"`
	AddedOptions    []string `json:"added_options"`
}

func (h *handler) votePoll(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req votePollRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<13)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	pollID, err := strconv.ParseInt(strings.TrimSpace(req.PollID), 10, 64)
	if err != nil || pollID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid poll_id")
		return
	}
	optionIDs := make([]int64, 0, len(req.SelectedOptions))
	for _, raw := range req.SelectedOptions {
		oid, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || oid <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid option id")
			return
		}
		optionIDs = append(optionIDs, oid)
	}
	if err := h.svc.VotePoll(r.Context(), threadID, pollID, optionIDs, req.AddedOptions...); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) createPoll(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		Question string   `json:"question"`
		Options  []string `json:"options"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.CreatePoll(r.Context(), threadID, req.Question, req.Options); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) createGroup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ParticipantIDs []json.RawMessage `json:"participant_ids"`
		Name           string            `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	ids := make([]int64, 0, len(req.ParticipantIDs))
	for _, raw := range req.ParticipantIDs {
		s := strings.TrimSpace(strings.Trim(string(raw), `"`))
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil || id <= 0 {
			writeErr(w, http.StatusBadRequest, "invalid participant_id")
			return
		}
		ids = append(ids, id)
	}
	th, err := h.svc.CreateGroup(r.Context(), ids, req.Name)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, th)
}

type unsendRequest struct {
	MessageID string `json:"message_id"`
}

func (h *handler) unsend(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req unsendRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.Unsend(r.Context(), threadID, req.MessageID); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type editRequest struct {
	MessageID string `json:"message_id"`
	Text      string `json:"text"`
}

func (h *handler) edit(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req editRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.EditMessage(r.Context(), threadID, req.MessageID, req.Text); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type forwardRequest struct {
	MessageID      string `json:"message_id"`
	TargetThreadID string `json:"target_thread_id"`
}

func (h *handler) forward(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req forwardRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	targetID, err := strconv.ParseInt(strings.TrimSpace(req.TargetThreadID), 10, 64)
	if err != nil || targetID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid target_thread_id")
		return
	}
	if err := h.svc.ForwardMessage(r.Context(), threadID, req.MessageID, targetID); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) contacts(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.SearchContacts(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"contacts": items})
}

func (h *handler) searchMessages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	limit := 30
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	items, err := h.svc.SearchMessages(q, limit)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": items})
}

func (h *handler) recentCalls(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	items := h.svc.RecentCalls(limit)
	writeJSON(w, http.StatusOK, map[string]any{"calls": items})
}

func (h *handler) searchGifs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	limit := 18
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	apiKey := r.Header.Get("X-Giphy-Key")
	items, err := h.svc.SearchGifs(r.Context(), q, apiKey, limit)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"gifs": items})
}

func (h *handler) searchStickers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	limit := 18
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	apiKey := r.Header.Get("X-Giphy-Key")
	items, err := h.svc.SearchStickers(r.Context(), q, apiKey, limit)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"gifs": items})
}

func (h *handler) sendGif(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		GifURL string `json:"gif_url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	msg, err := h.svc.SendGifURL(r.Context(), threadID, req.GifURL)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, msg)
}

func (h *handler) listAccounts(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"accounts": h.svc.ListAccounts()})
}

func (h *handler) switchAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID json.RawMessage `json:"user_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	raw := strings.TrimSpace(strings.Trim(string(req.UserID), `"`))
	uid, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || uid <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid user_id")
		return
	}
	st, err := h.svc.SwitchAccount(r.Context(), uid)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (h *handler) deleteAccount(w http.ResponseWriter, r *http.Request) {
	uid, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid user_id")
		return
	}
	if err := h.svc.DeleteAccount(uid); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type typingRequest struct {
	Typing bool `json:"typing"`
}

func (h *handler) typing(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req typingRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.SetTyping(r.Context(), threadID, req.Typing); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) participants(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	items, err := h.svc.GetThreadParticipants(threadID)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"participants": items})
}

func (h *handler) renameThread(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.RenameThread(r.Context(), threadID, req.Name); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) setThreadImage(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<13)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.SetThreadImage(r.Context(), threadID, req.Path); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func parseIDSlice(raws []json.RawMessage) ([]int64, error) {
	ids := make([]int64, 0, len(raws))
	for _, raw := range raws {
		s := strings.TrimSpace(strings.Trim(string(raw), `"`))
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil || id <= 0 {
			return nil, errors.New("invalid participant_id")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (h *handler) addParticipants(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		ParticipantIDs []json.RawMessage `json:"participant_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	ids, err := parseIDSlice(req.ParticipantIDs)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.svc.AddParticipants(r.Context(), threadID, ids); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) removeParticipant(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		ContactID json.RawMessage `json:"contact_id"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid json body")
			return
		}
	}
	var contactID int64
	if raw := strings.TrimSpace(strings.Trim(string(req.ContactID), `"`)); raw != "" && raw != "null" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			writeErr(w, http.StatusBadRequest, "invalid contact_id")
			return
		}
		contactID = v
	}
	if err := h.svc.RemoveParticipant(r.Context(), threadID, contactID); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) updateAdmin(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		ContactID json.RawMessage `json:"contact_id"`
		IsAdmin   bool            `json:"is_admin"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	raw := strings.TrimSpace(strings.Trim(string(req.ContactID), `"`))
	contactID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || contactID <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid contact_id")
		return
	}
	if err := h.svc.UpdateAdmin(r.Context(), threadID, contactID, req.IsAdmin); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) muteThread(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		ExpireMs int64 `json:"expire_ms"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.MuteThread(r.Context(), threadID, req.ExpireMs); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) acceptRequest(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.svc.AcceptMessageRequest(r.Context(), threadID); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) deleteThread(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.svc.DeleteThread(r.Context(), threadID); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) deleteForMe(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req unsendRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.DeleteMessageForMe(r.Context(), threadID, req.MessageID); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) blockUser(w http.ResponseWriter, r *http.Request) {
	userID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var req struct {
		Block bool `json:"block"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.SetUserBlockStatus(r.Context(), userID, req.Block); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) setPresence(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Visible bool `json:"visible"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.SetActiveStatus(r.Context(), req.Visible); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "visible": h.svc.ActiveStatusVisible()})
}

func (h *handler) setReadReceipts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	h.svc.SetReadReceipts(req.Enabled)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": h.svc.ReadReceiptsEnabled()})
}

func (h *handler) setNickname(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		ContactID string `json:"contact_id"`
		Nickname  string `json:"nickname"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	cid, err := parseThreadID(strings.TrimSpace(req.ContactID))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid contact_id")
		return
	}
	if err := h.svc.SetNickname(r.Context(), threadID, cid, req.Nickname); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) setQuickEmoji(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		Emoji string `json:"emoji"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.SetQuickEmoji(r.Context(), threadID, req.Emoji); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) setPinnedMessage(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		MessageID string `json:"message_id"`
		Pin       *bool  `json:"pin"`
		Pinned    *bool  `json:"pinned"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	pinned := false
	if req.Pin != nil {
		pinned = *req.Pin
	} else if req.Pinned != nil {
		pinned = *req.Pinned
	}
	if err := h.svc.SetPinnedMessage(r.Context(), threadID, req.MessageID, pinned); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) bumpMessage(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	msgID := strings.TrimSpace(r.PathValue("msgId"))
	if msgID == "" {
		writeErr(w, http.StatusBadRequest, "message_id is required")
		return
	}
	if err := h.svc.BumpMessage(r.Context(), threadID, msgID); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) setDisappearing(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		TtlSeconds int64 `json:"ttl_seconds"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.SetDisappearing(r.Context(), threadID, req.TtlSeconds); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) markUnread(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.svc.MarkUnread(r.Context(), threadID); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) restrictThread(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		Restrict   *bool `json:"restrict"`
		Restricted *bool `json:"restricted"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	restricted := false
	if req.Restrict != nil {
		restricted = *req.Restrict
	} else if req.Restricted != nil {
		restricted = *req.Restricted
	}
	if err := h.svc.RestrictThread(r.Context(), threadID, restricted); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) refreshThreadInfo(w http.ResponseWriter, r *http.Request) {
	threadID, err := parseThreadID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	th, err := h.svc.RefreshThreadInfo(r.Context(), threadID)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, th)
}

func (h *handler) cacheStats(w http.ResponseWriter, _ *http.Request) {
	totalBytes, fileCount := h.svc.CacheStats()
	writeJSON(w, http.StatusOK, map[string]any{
		"total_bytes": totalBytes,
		"file_count":  fileCount,
	})
}

func (h *handler) gifFrames(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.ExtractGifFrames(r.URL.Query().Get("path"))
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *handler) rotateMedia(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	outPath, err := h.svc.RotateImage90(req.Path)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": outPath})
}

func (h *handler) clearCache(w http.ResponseWriter, _ *http.Request) {
	freedBytes, removedFiles, err := h.svc.ClearMediaCache()
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"freed_bytes":   freedBytes,
		"removed_files": removedFiles,
	})
}

func (h *handler) startCall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ThreadID json.RawMessage `json:"thread_id"`
		CallType string          `json:"call_type"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	rawID := strings.Trim(strings.TrimSpace(string(req.ThreadID)), `"`)
	threadID, err := parseThreadID(rawID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	call, err := h.svc.StartCall(r.Context(), threadID, req.CallType)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, call)
}

func (h *handler) acceptCall(w http.ResponseWriter, r *http.Request) {
	call, err := h.svc.AcceptCall(r.Context())
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, call)
}

func (h *handler) hangupCall(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.HangupCall(r.Context()); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) callMedia(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AudioEnabled *bool `json:"audio_enabled"`
		VideoEnabled *bool `json:"video_enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := h.svc.SetCallMediaState(r.Context(), req.AudioEnabled, req.VideoEnabled); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) callAudioRx(w http.ResponseWriter, r *http.Request) {
	var flush func()
	if f, ok := w.(http.Flusher); ok {
		flush = f.Flush
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	if err := h.svc.StreamCallAudioRx(r.Context(), w, flush); err != nil {
		writeServiceErr(w, err)
	}
}

func (h *handler) callVideoRx(w http.ResponseWriter, r *http.Request) {
	var flush func()
	if f, ok := w.(http.Flusher); ok {
		flush = f.Flush
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	if err := h.svc.StreamCallVideoRx(r.Context(), w, flush); err != nil {
		writeServiceErr(w, err)
	}
}

func (h *handler) callAudioTx(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.WriteCallAudioTx(r.Context(), r.Body); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) callVideoTx(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.WriteCallVideoTx(r.Context(), r.Body); err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *handler) checkUpdate(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cur := strings.TrimSpace(q.Get("current"))
	force := q.Get("force") == "1" || q.Get("force") == "true"
	info, err := h.svc.CheckUpdate(r.Context(), cur, force)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (h *handler) downloadUpdate(w http.ResponseWriter, r *http.Request) {
	cur := strings.TrimSpace(r.URL.Query().Get("current"))
	if r.Body != nil {
		var req struct {
			Current string `json:"current"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err == nil && strings.TrimSpace(req.Current) != "" {
			cur = strings.TrimSpace(req.Current)
		}
	}
	info, err := h.svc.DownloadUpdate(r.Context(), cur)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (h *handler) events(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var since uint64
	if raw := q.Get("since"); raw != "" {
		v, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid since parameter")
			return
		}
		since = v
	}
	timeoutSec := 25
	if raw := q.Get("timeout"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid timeout parameter")
			return
		}
		if v < 1 {
			v = 1
		} else if v > 60 {
			v = 60
		}
		timeoutSec = v
	}
	switch q.Get("consumer") {
	case "headless":
		if tracker, ok := h.svc.(interface{ MarkHeadlessConsumer() }); ok {
			tracker.MarkHeadlessConsumer()
		}
	case "":
		if tracker, ok := h.svc.(interface{ TouchUIActivity() }); ok {
			tracker.TouchUIActivity()
		}
	}
	var streamID string
	if source, ok := h.svc.(interface{ EventStreamID() string }); ok {
		streamID = source.EventStreamID()
	}
	previousStream := q.Get("stream")
	reset := streamID != "" && previousStream != "" && previousStream != streamID
	wait := time.Duration(timeoutSec) * time.Second
	if reset {
		since, wait = 0, 0
	}
	seq, evts := h.svc.WaitEvents(r.Context(), since, wait)
	if reset {
		evts = append([]client.Event{{Type: "resync", Seq: seq}}, evts...)
	}
	if evts == nil {
		evts = []client.Event{}
	}
	payload := map[string]any{"seq": seq, "events": evts}
	if streamID != "" {
		payload["stream"] = streamID
	}
	if client.SyncTraceEnabled() {
		payload["sync_trace"] = true
	}
	if source, ok := h.svc.(interface{ MediaDownloads() map[string]map[string]int }); ok {
		if downloads := source.MediaDownloads(); len(downloads) > 0 {
			payload["downloads"] = downloads
		}
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *handler) stories(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1" || strings.EqualFold(r.URL.Query().Get("force"), "true")
	buckets, err := h.svc.Stories(r.Context(), force)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	if buckets == nil {
		buckets = []client.StoryBucket{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"stories": buckets})
}

func (h *handler) storyPreviews(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BucketIDs []string `json:"bucket_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req) != nil {
		writeErr(w, http.StatusBadRequest, "invalid story previews request")
		return
	}
	items, err := h.svc.HydrateStoryPreviews(r.Context(), req.BucketIDs)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	if items == nil {
		items = []client.StoryPreviewInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"previews": items})
}

func (h *handler) storyBucket(w http.ResponseWriter, r *http.Request) {
	bucketID := strings.TrimSpace(r.PathValue("id"))
	if bucketID == "" {
		writeErr(w, http.StatusBadRequest, "missing story bucket id")
		return
	}
	force := r.URL.Query().Get("force") == "1" || strings.EqualFold(r.URL.Query().Get("force"), "true")
	bucket, cards, err := h.svc.StoryBucketCards(r.Context(), bucketID, force)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	if cards == nil {
		cards = []client.StoryCard{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"bucket": bucket, "cards": cards})
}

func (h *handler) storyMedia(w http.ResponseWriter, r *http.Request) {
	bucketID := strings.TrimSpace(r.PathValue("id"))
	var req struct {
		CardID string `json:"card_id"`
	}
	if bucketID == "" || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil || strings.TrimSpace(req.CardID) == "" {
		writeErr(w, http.StatusBadRequest, "invalid story media request")
		return
	}
	card, err := h.svc.DownloadStoryMedia(r.Context(), bucketID, req.CardID)
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"card": card})
}

func (h *handler) claimMessageNotification(w http.ResponseWriter, r *http.Request) {
	seq, err := strconv.ParseUint(r.PathValue("seq"), 10, 64)
	var request struct {
		ThreadID  string `json:"thread_id"`
		MessageID string `json:"message_id"`
	}
	if err != nil || seq == 0 || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request) != nil {
		writeErr(w, http.StatusBadRequest, "invalid notification claim")
		return
	}
	tid, err := parseThreadID(request.ThreadID)
	if err != nil || request.MessageID == "" {
		writeErr(w, http.StatusBadRequest, "invalid notification claim")
		return
	}
	claimer, ok := h.svc.(interface {
		ClaimMessageNotification(uint64, int64, string) bool
	})
	writeJSON(w, http.StatusOK, map[string]bool{"claimed": ok && claimer.ClaimMessageNotification(seq, tid, request.MessageID)})
}

func parseThreadID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid thread id")
	}
	return id, nil
}

func writeServiceErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, client.ErrBadInput):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, client.ErrNotLoggedIn):
		writeErr(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, client.ErrThreadNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, client.ErrNotConnected):
		writeErr(w, http.StatusServiceUnavailable, err.Error())
	default:
		writeErr(w, http.StatusBadGateway, err.Error())
	}
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
