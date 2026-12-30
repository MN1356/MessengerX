package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"messenger-bb10/backend/internal/client"
	"messenger-bb10/backend/internal/store"
)

type fakeService struct {
	mu              sync.Mutex
	status          client.Status
	threads         []client.Thread
	messages        map[int64][]client.Message
	events          []client.Event
	seq             uint64
	notify          chan struct{}
	presenceVisible bool
	cacheBytes      int64
	cacheFiles      int
	lastPinned      bool
	lastRestricted  bool
}

func newFakeService() *fakeService {
	return &fakeService{
		status:          client.Status{OK: true},
		messages:        make(map[int64][]client.Message),
		notify:          make(chan struct{}),
		presenceVisible: true,
		cacheBytes:      2048,
		cacheFiles:      3,
	}
}

func (f *fakeService) Status() client.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}

func (f *fakeService) Login(_ context.Context, xs, cUser, datr string) (*client.Status, error) {
	if xs == "" || cUser == "" || datr == "" {
		return nil, client.ErrBadInput
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = client.Status{OK: true, LoggedIn: true, Connected: true, E2EEConnected: true, UserID: cUser, Name: "Alice"}
	f.threads = []client.Thread{
		{ID: 42, Name: "Bob", Snippet: "hi", LastActivityMs: 1000},
		{ID: 999, Name: "Secret", Snippet: "e2ee", LastActivityMs: 900, Encrypted: true},
	}
	f.messages[42] = []client.Message{{ID: "m1", ThreadID: 42, SenderID: 99, SenderName: "Bob", Text: "hi", TimestampMs: 1000}}
	f.messages[999] = []client.Message{}
	st := f.status
	return &st, nil
}

func (f *fakeService) LoginRaw(ctx context.Context, raw string) (*client.Status, error) {
	parsed := client.ParseCookieBundle(raw)
	return f.Login(ctx, parsed["xs"], parsed["c_user"], parsed["datr"])
}

func (f *fakeService) StartNativeLogin(_ context.Context, _ string) (*client.NativeLoginStep, error) {
	return &client.NativeLoginStep{
		Type:         "user_input",
		StepID:       "credentials",
		Instructions: "Enter your Facebook credentials",
		Fields: []client.NativeLoginField{
			{ID: "username", Name: "Email or phone", Type: "username"},
			{ID: "password", Name: "Password", Type: "password"},
		},
	}, nil
}

func (f *fakeService) SubmitNativeLogin(_ context.Context, inputs map[string]string, _ string) (*client.NativeLoginStep, error) {
	if inputs["code"] == "123456" {
		f.mu.Lock()
		f.status = client.Status{OK: true, LoggedIn: true, Connected: true, UserID: "1", Name: "Alice"}
		st := f.status
		f.mu.Unlock()
		return &client.NativeLoginStep{Completed: true, Type: "complete", Status: &st}, nil
	}
	return &client.NativeLoginStep{
		Type:         "user_input",
		StepID:       "2fa",
		Instructions: "Enter 2FA code",
		CanCancel:    true,
		Fields: []client.NativeLoginField{
			{ID: "code", Name: "6-digit code", Type: "2fa_code"},
		},
	}, nil
}

func (f *fakeService) CancelNativeLogin(_ context.Context) (*client.NativeLoginStep, error) {
	return &client.NativeLoginStep{Type: "user_input", StepID: "credentials"}, nil
}

func (f *fakeService) Logout() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = client.Status{OK: true}
	f.threads = nil
	f.messages = make(map[int64][]client.Message)
	return nil
}

func (f *fakeService) Threads() ([]client.Thread, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return nil, client.ErrNotLoggedIn
	}
	return f.threads, nil
}

func (f *fakeService) LoadMoreThreads(_ context.Context) ([]client.Thread, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return nil, client.ErrNotLoggedIn
	}
	f.threads = append(f.threads, client.Thread{ID: 43, Name: "Older", LastActivityMs: 500})
	return f.threads, nil
}

func (f *fakeService) Messages(_ context.Context, threadID int64) ([]client.Message, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return nil, false, client.ErrNotLoggedIn
	}
	msgs, ok := f.messages[threadID]
	if !ok {
		return nil, false, client.ErrThreadNotFound
	}
	return msgs, true, nil
}

func (f *fakeService) LoadHistory(_ context.Context, threadID int64) ([]client.Message, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return nil, false, client.ErrNotLoggedIn
	}
	older := client.Message{ID: "m0", ThreadID: threadID, SenderID: 99, SenderName: "Bob", Text: "older", TimestampMs: 500}
	f.messages[threadID] = append([]client.Message{older}, f.messages[threadID]...)
	return f.messages[threadID], false, nil
}

func (f *fakeService) Send(_ context.Context, threadID int64, text, replyToID string) (*client.Message, error) {
	return f.SendWithOptions(context.Background(), threadID, text, replyToID, 0)
}

func (f *fakeService) SendWithOptions(_ context.Context, threadID int64, text, replyToID string, _ int32) (*client.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return nil, client.ErrNotLoggedIn
	}
	if text == "" {
		return nil, client.ErrBadInput
	}
	msg := client.Message{ID: "m2", ThreadID: threadID, SenderID: 1, SenderName: "Alice", Text: text, ReplyToID: replyToID, TimestampMs: 2000, IsSelf: true}
	f.messages[threadID] = append(f.messages[threadID], msg)
	return &msg, nil
}

func (f *fakeService) SendMediaWithOptions(_ context.Context, threadID int64, filePath string, isVoice bool, _ int) (*client.Message, error) {
	return f.SendMediaFull(context.Background(), threadID, filePath, isVoice, 0, false, "")
}

func (f *fakeService) SendMediaCompressed(_ context.Context, threadID int64, filePath string, isVoice bool, _ int, _ bool) (*client.Message, error) {
	return f.SendMediaFull(context.Background(), threadID, filePath, isVoice, 0, false, "")
}

func (f *fakeService) SendMediaFull(_ context.Context, threadID int64, filePath string, isVoice bool, _ int, _ bool, caption string) (*client.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return nil, client.ErrNotLoggedIn
	}
	if filePath == "" {
		return nil, client.ErrBadInput
	}
	msg := client.Message{ID: "m-media", ThreadID: threadID, SenderID: 1, SenderName: "Alice", Text: strings.TrimSpace(caption), TimestampMs: 2500, IsSelf: true}
	if isVoice {
		msg.Kind = "file"
		msg.FileName = "voice_note.ogg"
		msg.FileMime = "audio/ogg"
	} else {
		msg.ImagePath = filePath
	}
	f.messages[threadID] = append(f.messages[threadID], msg)
	return &msg, nil
}

func (f *fakeService) MarkRead(_ context.Context, threadID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return client.ErrNotLoggedIn
	}
	for i := range f.threads {
		if f.threads[i].ID == threadID {
			f.threads[i].UnreadCount = 0
			return nil
		}
	}
	return client.ErrThreadNotFound
}

func (f *fakeService) React(_ context.Context, threadID int64, messageID, emoji string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return client.ErrNotLoggedIn
	}
	if messageID == "" {
		return client.ErrBadInput
	}
	msgs, ok := f.messages[threadID]
	if !ok {
		return client.ErrThreadNotFound
	}
	for i := range msgs {
		if msgs[i].ID == messageID {
			if msgs[i].Reactions == nil {
				msgs[i].Reactions = make(map[string]string)
			}
			if emoji == "" || msgs[i].Reactions["1"] == emoji {
				delete(msgs[i].Reactions, "1")
			} else {
				msgs[i].Reactions["1"] = emoji
			}
			return nil
		}
	}
	return client.ErrBadInput
}

func (f *fakeService) VotePoll(_ context.Context, threadID, pollID int64, _ []int64, _ ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return client.ErrNotLoggedIn
	}
	if pollID <= 0 {
		return client.ErrBadInput
	}
	if _, ok := f.messages[threadID]; !ok {
		return client.ErrThreadNotFound
	}
	return nil
}

func (f *fakeService) CreatePoll(_ context.Context, threadID int64, question string, options []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return client.ErrNotLoggedIn
	}
	if strings.TrimSpace(question) == "" || len(options) < 2 {
		return client.ErrBadInput
	}
	if _, ok := f.messages[threadID]; !ok {
		return client.ErrThreadNotFound
	}
	return nil
}

func (f *fakeService) CreateGroup(_ context.Context, participantIDs []int64, name string) (*client.Thread, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return nil, client.ErrNotLoggedIn
	}
	if len(participantIDs) < 2 {
		return nil, client.ErrBadInput
	}
	if strings.TrimSpace(name) == "" {
		name = "Group"
	}
	return &client.Thread{ID: 777, Name: name}, nil
}

func (f *fakeService) EditMessage(_ context.Context, threadID int64, messageID, newText string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return client.ErrNotLoggedIn
	}
	if messageID == "" || strings.TrimSpace(newText) == "" {
		return client.ErrBadInput
	}
	if _, ok := f.messages[threadID]; !ok {
		return client.ErrThreadNotFound
	}
	return nil
}

func (f *fakeService) ForwardMessage(_ context.Context, fromThreadID int64, messageID string, toThreadID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return client.ErrNotLoggedIn
	}
	if messageID == "" || toThreadID <= 0 {
		return client.ErrBadInput
	}
	if _, ok := f.messages[fromThreadID]; !ok {
		return client.ErrThreadNotFound
	}
	return nil
}

func (f *fakeService) SearchContacts(_ context.Context, query string) ([]client.ContactView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return nil, client.ErrNotLoggedIn
	}
	return []client.ContactView{{ID: 77, Name: "Alice " + strings.TrimSpace(query)}}, nil
}

func (f *fakeService) SearchMessages(query string, limit int) ([]client.MessageSearchResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return nil, client.ErrNotLoggedIn
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return []client.MessageSearchResult{}, nil
	}
	var out []client.MessageSearchResult
	for tid, msgs := range f.messages {
		for _, m := range msgs {
			if strings.Contains(strings.ToLower(m.Text), q) {
				out = append(out, client.MessageSearchResult{
					ThreadID:    tid,
					MessageID:   m.ID,
					SenderName:  m.SenderName,
					Text:        m.Text,
					TimestampMs: m.TimestampMs,
				})
			}
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeService) Unsend(_ context.Context, threadID int64, messageID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return client.ErrNotLoggedIn
	}
	if messageID == "" {
		return client.ErrBadInput
	}
	msgs, ok := f.messages[threadID]
	if !ok {
		return client.ErrThreadNotFound
	}
	for i := range msgs {
		if msgs[i].ID == messageID {
			msgs[i].Text = "Message unsent"
			msgs[i].Kind = "unsent"
			return nil
		}
	}
	return client.ErrBadInput
}

func (f *fakeService) SetTyping(_ context.Context, threadID int64, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return client.ErrNotLoggedIn
	}
	if _, ok := f.messages[threadID]; !ok {
		return client.ErrThreadNotFound
	}
	return nil
}

func (f *fakeService) ReconnectE2EE()     {}
func (f *fakeService) ForceReconnect()    {}
func (f *fakeService) ForceReconnectAll() {}
func (f *fakeService) RestoreHistoryPIN(_ context.Context, pin string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return client.ErrNotLoggedIn
	}
	if len(pin) != 6 {
		return client.ErrBadInput
	}
	f.status.HistoryEnrolled = true
	f.status.HistoryStatus = "enrolled"
	return nil
}
func (f *fakeService) StartCall(_ context.Context, threadID int64, callType string) (*client.CallEvent, error) {
	if callType != "video" {
		callType = "voice"
	}
	return &client.CallEvent{State: "calling", Direction: "outgoing", CallType: callType, CallerID: "42"}, nil
}
func (f *fakeService) AcceptCall(_ context.Context) (*client.CallEvent, error) {
	return &client.CallEvent{State: "connected", CallType: "voice"}, nil
}
func (f *fakeService) HangupCall(_ context.Context) error { return nil }
func (f *fakeService) SetCallMediaState(_ context.Context, _, _ *bool) error {
	return nil
}
func (f *fakeService) StreamCallAudioRx(_ context.Context, _ io.Writer, _ func()) error {
	return nil
}
func (f *fakeService) StreamCallVideoRx(_ context.Context, _ io.Writer, _ func()) error {
	return nil
}
func (f *fakeService) WriteCallAudioTx(_ context.Context, _ io.Reader) error {
	return nil
}
func (f *fakeService) WriteCallVideoTx(_ context.Context, _ io.Reader) error {
	return nil
}
func (f *fakeService) CheckUpdate(_ context.Context, currentVersion string, _ bool) (*client.UpdateInfo, error) {
	return &client.UpdateInfo{CurrentVersion: currentVersion, LatestVersion: "0.1.3", TagName: "v0.1.3", HasUpdate: true}, nil
}
func (f *fakeService) DownloadUpdate(_ context.Context, currentVersion string) (*client.UpdateInfo, error) {
	return &client.UpdateInfo{CurrentVersion: currentVersion, LatestVersion: "0.1.3", TagName: "v0.1.3", HasUpdate: true}, nil
}
func (f *fakeService) Logs() string { return "ok-logs" }

func (f *fakeService) GetThreadParticipants(threadID int64) ([]client.ParticipantView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.status.LoggedIn {
		return nil, client.ErrNotLoggedIn
	}
	if _, ok := f.messages[threadID]; !ok {
		return nil, client.ErrThreadNotFound
	}
	return []client.ParticipantView{{ID: 99, Name: "Bob", IsAdmin: true}, {ID: 1, Name: "Alice"}}, nil
}

func (f *fakeService) RenameThread(_ context.Context, threadID int64, name string) error {
	if strings.TrimSpace(name) == "" {
		return client.ErrBadInput
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.threads {
		if f.threads[i].ID == threadID {
			f.threads[i].Name = name
			return nil
		}
	}
	return client.ErrThreadNotFound
}

func (f *fakeService) SetThreadImage(_ context.Context, _ int64, path string) error {
	if strings.TrimSpace(path) == "" {
		return client.ErrBadInput
	}
	return nil
}

func (f *fakeService) AddParticipants(_ context.Context, _ int64, ids []int64) error {
	if len(ids) == 0 {
		return client.ErrBadInput
	}
	return nil
}

func (f *fakeService) RemoveParticipant(_ context.Context, _ int64, _ int64) error { return nil }
func (f *fakeService) UpdateAdmin(_ context.Context, _ int64, _ int64, _ bool) error {
	return nil
}
func (f *fakeService) MuteThread(_ context.Context, _ int64, _ int64) error  { return nil }
func (f *fakeService) AcceptMessageRequest(_ context.Context, _ int64) error { return nil }
func (f *fakeService) DeleteThread(_ context.Context, threadID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.messages, threadID)
	return nil
}
func (f *fakeService) DeleteMessageForMe(_ context.Context, _ int64, msgID string) error {
	if msgID == "" {
		return client.ErrBadInput
	}
	return nil
}
func (f *fakeService) SetUserBlockStatus(_ context.Context, _ int64, _ bool) error { return nil }
func (f *fakeService) SetActiveStatus(_ context.Context, visible bool) error {
	f.mu.Lock()
	f.presenceVisible = visible
	f.mu.Unlock()
	return nil
}
func (f *fakeService) ActiveStatusVisible() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.presenceVisible
}
func (f *fakeService) CacheStats() (int64, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cacheBytes, f.cacheFiles
}
func (f *fakeService) ClearMediaCache() (int64, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, c := f.cacheBytes, f.cacheFiles
	f.cacheBytes, f.cacheFiles = 0, 0
	return b, c, nil
}
func (f *fakeService) Stories(_ context.Context, _ bool) ([]client.StoryBucket, error) {
	return []client.StoryBucket{}, nil
}
func (f *fakeService) StoryBucketCards(_ context.Context, bucketID string, _ bool) (*client.StoryBucket, []client.StoryCard, error) {
	return &client.StoryBucket{ID: bucketID}, []client.StoryCard{}, nil
}
func (f *fakeService) DownloadStoryMedia(_ context.Context, bucketID, cardID string) (*client.StoryCard, error) {
	return &client.StoryCard{ID: cardID, BucketID: bucketID}, nil
}
func (f *fakeService) HydrateStoryPreviews(_ context.Context, _ []string) ([]client.StoryPreviewInfo, error) {
	return []client.StoryPreviewInfo{}, nil
}
func (f *fakeService) RecentCalls(limit int) []client.CallHistoryEntry {
	return []client.CallHistoryEntry{}
}
func (f *fakeService) SearchGifs(_ context.Context, _, _ string, _ int) ([]client.GifItem, error) {
	return []client.GifItem{}, nil
}
func (f *fakeService) SearchStickers(_ context.Context, _, _ string, _ int) ([]client.GifItem, error) {
	return []client.GifItem{}, nil
}
func (f *fakeService) SendWithMentions(ctx context.Context, threadID int64, text, replyToID string, _ int32, _ []client.MentionInput) (*client.Message, error) {
	return f.Send(ctx, threadID, text, replyToID)
}
func (f *fakeService) SetNickname(_ context.Context, _, _ int64, _ string) error { return nil }
func (f *fakeService) SetQuickEmoji(_ context.Context, _ int64, _ string) error  { return nil }
func (f *fakeService) SetPinnedMessage(_ context.Context, _ int64, _ string, pinned bool) error {
	f.mu.Lock()
	f.lastPinned = pinned
	f.mu.Unlock()
	return nil
}
func (f *fakeService) BumpMessage(_ context.Context, _ int64, _ string) error    { return nil }
func (f *fakeService) SetDisappearing(_ context.Context, _ int64, _ int64) error { return nil }
func (f *fakeService) MarkUnread(_ context.Context, _ int64) error               { return nil }
func (f *fakeService) RestrictThread(_ context.Context, _ int64, restricted bool) error {
	f.mu.Lock()
	f.lastRestricted = restricted
	f.mu.Unlock()
	return nil
}
func (f *fakeService) SetReadReceipts(_ bool)    {}
func (f *fakeService) ReadReceiptsEnabled() bool { return true }
func (f *fakeService) SendGifURL(_ context.Context, threadID int64, gifURL string) (*client.Message, error) {
	return &client.Message{ID: "gif1", ThreadID: threadID, Text: gifURL}, nil
}
func (f *fakeService) ListAccounts() []store.AccountSummary {
	return []store.AccountSummary{}
}
func (f *fakeService) SwitchAccount(_ context.Context, _ int64) (*client.Status, error) {
	st := f.Status()
	return &st, nil
}
func (f *fakeService) DeleteAccount(_ int64) error {
	return nil
}

func (f *fakeService) pushEvent(ev client.Event) {
	f.mu.Lock()
	f.seq++
	ev.Seq = f.seq
	f.events = append(f.events, ev)
	close(f.notify)
	f.notify = make(chan struct{})
	f.mu.Unlock()
}

func (f *fakeService) WaitEvents(ctx context.Context, sinceSeq uint64, timeout time.Duration) (uint64, []client.Event) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		f.mu.Lock()
		cur := f.seq
		if cur > sinceSeq {
			var out []client.Event
			for _, e := range f.events {
				if e.Seq > sinceSeq {
					out = append(out, e)
				}
			}
			f.mu.Unlock()
			return cur, out
		}
		ch := f.notify
		f.mu.Unlock()

		select {
		case <-ch:
		case <-timer.C:
			return cur, []client.Event{}
		case <-ctx.Done():
			return cur, []client.Event{}
		}
	}
}

func TestAPIFlowAndLongPoll(t *testing.T) {
	svc := newFakeService()
	srv := httptest.NewServer(NewHandler(svc))
	defer srv.Close()

	res, err := http.Get(srv.URL + "/threads")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 before login, got %d", res.StatusCode)
	}

	res, err = http.Post(srv.URL+"/login", "application/json", bytes.NewBufferString(`{"xs":"x","c_user":"123","datr":"d"}`))
	if err != nil {
		t.Fatal(err)
	}
	var st client.Status
	_ = json.NewDecoder(res.Body).Decode(&st)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !st.LoggedIn || !st.E2EEConnected {
		t.Fatalf("login failed: code=%d st=%+v", res.StatusCode, st)
	}

	// Raw cookie bundle login also succeeds
	res, err = http.Post(srv.URL+"/login", "application/json", bytes.NewBufferString(`{"raw":"[{"+"\"name\":\"xs\",\"value\":\"x\"},{\"name\":\"c_user\",\"value\":\"123\"},{\"name\":\"datr\",\"value\":\"d\"}]"}`))
	if err == nil {
		res.Body.Close()
	}
	res, err = http.Post(srv.URL+"/login", "application/json", bytes.NewBufferString(`{"raw":"xs=x; c_user=123; datr=d; fr=extra"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("raw login failed: code=%d", res.StatusCode)
	}

	// Messages + history backfill
	res, err = http.Get(srv.URL + "/threads/42/messages")
	if err != nil {
		t.Fatal(err)
	}
	var msgResp struct {
		Messages []client.Message `json:"messages"`
		HasMore  bool             `json:"has_more"`
	}
	_ = json.NewDecoder(res.Body).Decode(&msgResp)
	res.Body.Close()
	if len(msgResp.Messages) != 1 || !msgResp.HasMore {
		t.Fatalf("unexpected messages: %+v", msgResp)
	}

	res, err = http.Post(srv.URL+"/threads/42/history", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = json.NewDecoder(res.Body).Decode(&msgResp)
	res.Body.Close()
	if len(msgResp.Messages) != 2 || msgResp.Messages[0].Text != "older" || msgResp.HasMore {
		t.Fatalf("unexpected history response: %+v", msgResp)
	}

	// Load more threads
	res, err = http.Post(srv.URL+"/threads/more", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var thResp struct {
		Threads []client.Thread `json:"threads"`
	}
	_ = json.NewDecoder(res.Body).Decode(&thResp)
	res.Body.Close()
	if len(thResp.Threads) != 3 {
		t.Fatalf("expected 3 threads after load more, got %d", len(thResp.Threads))
	}

	// Send on standard and E2EE thread
	res, err = http.Post(srv.URL+"/threads/42/send", "application/json", bytes.NewBufferString(`{"text":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on send, got %d", res.StatusCode)
	}

	res, err = http.Post(srv.URL+"/threads/999/send", "application/json", bytes.NewBufferString(`{"text":"secret"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on E2EE send, got %d", res.StatusCode)
	}

	// Mark read & React endpoints
	res, err = http.Post(srv.URL+"/threads/42/read", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on mark read, got %d", res.StatusCode)
	}
	res, err = http.Post(srv.URL+"/threads/42/react", "application/json", bytes.NewBufferString(`{"message_id":"m1","emoji":"❤️"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on react, got %d", res.StatusCode)
	}
	res, err = http.Post(srv.URL+"/threads/42/poll/vote", "application/json", bytes.NewBufferString(`{"poll_id":"778899","selected_options":["101","102"]}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on poll vote, got %d", res.StatusCode)
	}
	res, err = http.Post(srv.URL+"/threads/42/typing", "application/json", bytes.NewBufferString(`{"typing":true}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on typing, got %d", res.StatusCode)
	}
	res, err = http.Post(srv.URL+"/threads/42/unsend", "application/json", bytes.NewBufferString(`{"message_id":"m2"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on unsend, got %d", res.StatusCode)
	}
	res, err = http.Post(srv.URL+"/threads/42/edit", "application/json", bytes.NewBufferString(`{"message_id":"m1","text":"edited"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on edit, got %d", res.StatusCode)
	}
	res, err = http.Post(srv.URL+"/threads/42/forward", "application/json", bytes.NewBufferString(`{"message_id":"m1","target_thread_id":"99"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on forward, got %d", res.StatusCode)
	}
	res, err = http.Get(srv.URL + "/contacts?q=bob")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on contacts, got %d", res.StatusCode)
	}
	res, err = http.Post(srv.URL+"/threads/42/send-media", "application/json", bytes.NewBufferString(`{"path":"/tmp/photo.jpg"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on send-media, got %d", res.StatusCode)
	}

	// E2EE PIN unlock (invalid then valid)
	res, err = http.Post(srv.URL+"/e2ee/pin", "application/json", bytes.NewBufferString(`{"pin":"12"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on short PIN, got %d", res.StatusCode)
	}
	res, err = http.Post(srv.URL+"/e2ee/pin", "application/json", bytes.NewBufferString(`{"pin":"123456"}`))
	if err != nil {
		t.Fatal(err)
	}
	var pinSt client.Status
	_ = json.NewDecoder(res.Body).Decode(&pinSt)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !pinSt.HistoryEnrolled {
		t.Fatalf("PIN unlock failed: code=%d st=%+v", res.StatusCode, pinSt)
	}

	// Outgoing call start
	res, err = http.Post(srv.URL+"/call/start", "application/json", bytes.NewBufferString(`{"thread_id":"42"}`))
	if err != nil {
		t.Fatal(err)
	}
	var callResp client.CallEvent
	_ = json.NewDecoder(res.Body).Decode(&callResp)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || callResp.State != "calling" || callResp.Direction != "outgoing" {
		t.Fatalf("unexpected start call response: code=%d call=%+v", res.StatusCode, callResp)
	}

	// Long-poll wakeup
	go func() {
		time.Sleep(40 * time.Millisecond)
		svc.pushEvent(client.Event{Type: "message", ThreadID: 42, Message: &client.Message{ID: "m3", Text: "live"}})
	}()
	res, err = http.Get(srv.URL + "/events?since=0&timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	var evtResp struct {
		Seq    uint64         `json:"seq"`
		Events []client.Event `json:"events"`
	}
	_ = json.NewDecoder(res.Body).Decode(&evtResp)
	res.Body.Close()
	if evtResp.Seq != 1 || len(evtResp.Events) != 1 || evtResp.Events[0].Message.Text != "live" {
		t.Fatalf("unexpected long-poll response: %+v", evtResp)
	}

	res, err = http.Post(srv.URL+"/logout", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on logout, got %d", res.StatusCode)
	}

	// Native MessengerLite login multi-step flow
	res, err = http.Post(srv.URL+"/login/native/start", "application/json", bytes.NewBufferString(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var startStep client.NativeLoginStep
	_ = json.NewDecoder(res.Body).Decode(&startStep)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || len(startStep.Fields) != 2 {
		t.Fatalf("unexpected native start step: code=%d step=%+v", res.StatusCode, startStep)
	}
	res, err = http.Post(srv.URL+"/login/native/step", "application/json", bytes.NewBufferString(`{"inputs":{"username":"a","password":"b"}}`))
	if err != nil {
		t.Fatal(err)
	}
	var mfaStep client.NativeLoginStep
	_ = json.NewDecoder(res.Body).Decode(&mfaStep)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || mfaStep.StepID != "2fa" || !mfaStep.CanCancel {
		t.Fatalf("unexpected native MFA step: code=%d step=%+v", res.StatusCode, mfaStep)
	}
	res, err = http.Post(srv.URL+"/login/native/step", "application/json", bytes.NewBufferString(`{"inputs":{"code":"123456"}}`))
	if err != nil {
		t.Fatal(err)
	}
	var doneStep client.NativeLoginStep
	_ = json.NewDecoder(res.Body).Decode(&doneStep)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !doneStep.Completed || doneStep.Status == nil || !doneStep.Status.LoggedIn {
		t.Fatalf("unexpected native complete step: code=%d step=%+v", res.StatusCode, doneStep)
	}
}

func TestAPIAuthTokenMiddleware(t *testing.T) {
	svc := newFakeService()
	srv := httptest.NewServer(NewHandlerWithToken(svc, "secret-test-token"))
	defer srv.Close()

	res, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", res.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/threads", nil)
	req.Header.Set("X-MessengerX-Token", "wrong-token")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", res.StatusCode)
	}

	req2, _ := http.NewRequest(http.MethodGet, srv.URL+"/health", nil)
	req2.Header.Set("X-MessengerX-Token", "secret-test-token")
	res, err = http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d", res.StatusCode)
	}
}

func TestReconnectEndpoint(t *testing.T) {
	svc := newFakeService()
	srv := httptest.NewServer(NewHandler(svc))
	defer srv.Close()

	res, err := http.Post(srv.URL+"/reconnect", "application/json", bytes.NewBufferString("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("POST /reconnect status = %d, want 200", res.StatusCode)
	}
}

func TestThreadManagementAndCacheEndpoints(t *testing.T) {
	svc := newFakeService()
	_, _ = svc.Login(context.Background(), "xs", "1", "datr")
	srv := httptest.NewServer(NewHandler(svc))
	defer srv.Close()

	res, err := http.Get(srv.URL + "/threads/42/participants")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /threads/42/participants status = %d, want 200", res.StatusCode)
	}

	res, err = http.Post(srv.URL+"/threads/42/rename", "application/json", bytes.NewBufferString(`{"name":"Team Chat"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("POST /threads/42/rename status = %d, want 200", res.StatusCode)
	}

	res, err = http.Post(srv.URL+"/threads/42/mute", "application/json", bytes.NewBufferString(`{"expire_ms":-1}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("POST /threads/42/mute status = %d, want 200", res.StatusCode)
	}

	res, err = http.Post(srv.URL+"/threads/42/delete-for-me", "application/json", bytes.NewBufferString(`{"message_id":"m1"}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("POST /threads/42/delete-for-me status = %d, want 200", res.StatusCode)
	}

	res, err = http.Post(srv.URL+"/settings/presence", "application/json", bytes.NewBufferString(`{"visible":false}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || svc.ActiveStatusVisible() {
		t.Fatalf("POST /settings/presence failed: code=%d visible=%v", res.StatusCode, svc.ActiveStatusVisible())
	}

	res, err = http.Post(srv.URL+"/cache/clear", "application/json", bytes.NewBufferString(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var cacheRes struct {
		OK           bool  `json:"ok"`
		FreedBytes   int64 `json:"freed_bytes"`
		RemovedFiles int   `json:"removed_files"`
	}
	_ = json.NewDecoder(res.Body).Decode(&cacheRes)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !cacheRes.OK || cacheRes.FreedBytes != 2048 || cacheRes.RemovedFiles != 3 {
		t.Fatalf("POST /cache/clear unexpected response: %+v", cacheRes)
	}
}

func TestSearchMessagesEndpoint(t *testing.T) {
	svc := newFakeService()
	_, _ = svc.Login(context.Background(), "xs", "1", "datr")
	srv := httptest.NewServer(NewHandler(svc))
	defer srv.Close()

	res, err := http.Get(srv.URL + "/search?q=hi")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /search status = %d, want 200", res.StatusCode)
	}
	var payload struct {
		Results []client.MessageSearchResult `json:"results"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Results) != 1 || payload.Results[0].ThreadID != 42 {
		t.Fatalf("unexpected search results: %+v", payload.Results)
	}
}

func TestCreatePollAndCreateGroupEndpoints(t *testing.T) {
	svc := newFakeService()
	_, _ = svc.Login(context.Background(), "xs", "1", "datr")
	srv := httptest.NewServer(NewHandler(svc))
	defer srv.Close()

	res, err := http.Post(srv.URL+"/threads/42/poll", "application/json", bytes.NewBufferString(`{"question":"Lunch?","options":["Pho","Bun"]}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("POST /threads/42/poll status = %d, want 200", res.StatusCode)
	}

	res, err = http.Post(srv.URL+"/groups", "application/json", bytes.NewBufferString(`{"participant_ids":["10","20"],"name":"Team"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("POST /groups status = %d, want 200", res.StatusCode)
	}
	var th client.Thread
	if err := json.NewDecoder(res.Body).Decode(&th); err != nil {
		t.Fatal(err)
	}
	if th.ID != 777 || th.Name != "Team" {
		t.Fatalf("unexpected group thread: %+v", th)
	}
}

func (f *fakeService) ExtractGifFrames(rawPath string) (*client.GifFramesResult, error) {
	if strings.TrimSpace(rawPath) == "" {
		return nil, client.ErrBadInput
	}
	return &client.GifFramesResult{Animated: true, DelayMs: 80, Frames: []string{"/tmp/f00.png", "/tmp/f01.png"}}, nil
}

func (f *fakeService) RotateImage90(rawPath string) (string, error) {
	if strings.TrimSpace(rawPath) == "" {
		return "", client.ErrBadInput
	}
	return rawPath + ".rot.jpg", nil
}

func TestPhase2GifFramesRotateAndMediaCaptionEndpoints(t *testing.T) {
	svc := newFakeService()
	_, _ = svc.Login(context.Background(), "xs", "1", "datr")
	srv := httptest.NewServer(NewHandler(svc))
	defer srv.Close()

	res, err := http.Get(srv.URL + "/gif-frames?path=/tmp/test.gif")
	if err != nil {
		t.Fatal(err)
	}
	var gifRes client.GifFramesResult
	_ = json.NewDecoder(res.Body).Decode(&gifRes)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !gifRes.Animated || len(gifRes.Frames) != 2 {
		t.Fatalf("unexpected gif-frames response: status=%d body=%+v", res.StatusCode, gifRes)
	}

	res, err = http.Post(srv.URL+"/media/rotate", "application/json", bytes.NewBufferString(`{"path":"/tmp/pic.jpg"}`))
	if err != nil {
		t.Fatal(err)
	}
	var rotRes map[string]string
	_ = json.NewDecoder(res.Body).Decode(&rotRes)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || rotRes["path"] != "/tmp/pic.jpg.rot.jpg" {
		t.Fatalf("unexpected rotate response: status=%d body=%v", res.StatusCode, rotRes)
	}

	res, err = http.Post(srv.URL+"/threads/42/send-media", "application/json", bytes.NewBufferString(`{"path":"/tmp/pic.jpg","caption":"hello world"}`))
	if err != nil {
		t.Fatal(err)
	}
	var msgRes client.Message
	_ = json.NewDecoder(res.Body).Decode(&msgRes)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || msgRes.Text != "hello world" {
		t.Fatalf("unexpected send-media caption response: status=%d body=%+v", res.StatusCode, msgRes)
	}
}

func (f *fakeService) RefreshThreadInfo(_ context.Context, threadID int64) (*client.Thread, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.threads {
		if f.threads[i].ID == threadID {
			f.threads[i].Description = "Group rules"
			f.threads[i].InviteLink = "https://m.me/j/refreshed"
			cp := f.threads[i]
			return &cp, nil
		}
	}
	return nil, client.ErrThreadNotFound
}

func TestPhase3RefreshThreadInfoEndpoint(t *testing.T) {
	svc := newFakeService()
	_, _ = svc.Login(context.Background(), "xs", "1", "datr")
	srv := httptest.NewServer(NewHandler(svc))
	defer srv.Close()

	res, err := http.Post(srv.URL+"/threads/42/refresh-info", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var th client.Thread
	_ = json.NewDecoder(res.Body).Decode(&th)
	if res.StatusCode != http.StatusOK || th.Description != "Group rules" || th.InviteLink != "https://m.me/j/refreshed" {
		t.Fatalf("unexpected refresh-info response: status=%d body=%+v", res.StatusCode, th)
	}
}

func TestPinAndRestrictFieldAliases(t *testing.T) {
	svc := newFakeService()
	_, _ = svc.Login(context.Background(), "xs", "1", "datr")
	srv := httptest.NewServer(NewHandler(svc))
	defer srv.Close()

	res, err := http.Post(srv.URL+"/threads/42/pin", "application/json", bytes.NewBufferString(`{"message_id":"m1","pin":true}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !svc.lastPinned {
		t.Fatalf("POST /pin with pin=true failed: code=%d pinned=%v", res.StatusCode, svc.lastPinned)
	}

	res, err = http.Post(srv.URL+"/threads/42/restrict", "application/json", bytes.NewBufferString(`{"restricted":true}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !svc.lastRestricted {
		t.Fatalf("POST /restrict with restricted=true failed: code=%d restricted=%v", res.StatusCode, svc.lastRestricted)
	}
}

func TestRemoveParticipantMalformedJSONReturns400(t *testing.T) {
	svc := newFakeService()
	_, _ = svc.Login(context.Background(), "xs", "1", "datr")
	srv := httptest.NewServer(NewHandler(svc))
	defer srv.Close()

	res, err := http.Post(srv.URL+"/threads/42/participants/remove", "application/json", bytes.NewBufferString(`{bad json`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on malformed JSON, got %d", res.StatusCode)
	}

	// Empty body (io.EOF) remains allowed for leaving a group.
	res, err = http.Post(srv.URL+"/threads/42/participants/remove", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on empty body leave-group, got %d", res.StatusCode)
	}
}

func TestReconnectMalformedJSONReturns400(t *testing.T) {
	svc := newFakeService()
	_, _ = svc.Login(context.Background(), "xs", "1", "datr")
	srv := httptest.NewServer(NewHandler(svc))
	defer srv.Close()

	res, err := http.Post(srv.URL+"/reconnect", "application/json", bytes.NewBufferString(`{"soft":true`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on malformed JSON, got %d", res.StatusCode)
	}

	res, err = http.Post(srv.URL+"/reconnect", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on empty body /reconnect, got %d", res.StatusCode)
	}

	res, err = http.Post(srv.URL+"/reconnect", "application/json", bytes.NewBufferString(`{"soft":true}`))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on valid JSON /reconnect, got %d", res.StatusCode)
	}
}

type downloadService struct{ *fakeService }

func (s downloadService) MediaDownloads() map[string]map[string]int {
	return map[string]map[string]int{"98765432101234567": {"video": 42, "voice": -1}}
}

func TestEventsWithDownloadSnapshot(t *testing.T) {
	svc := downloadService{&fakeService{seq: 1, events: []client.Event{{Seq: 1, Type: "media_progress"}}}}
	w := httptest.NewRecorder()
	NewHandler(svc).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/events?since=0", nil))
	var data struct {
		Seq       uint64
		Events    []client.Event
		Downloads map[string]map[string]int
	}
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	files := data.Downloads["98765432101234567"]
	if w.Code != 200 || data.Seq != 1 || len(data.Events) != 1 || data.Events[0].Notify || files["video"] != 42 || files["voice"] != -1 {
		t.Fatalf("bad snapshot %s", w.Body.String())
	}
}

type restartedEventService struct{ *fakeService }

func (restartedEventService) EventStreamID() string { return "new-daemon" }

func TestEventsReplayNewDaemonWithOverlappingSequence(t *testing.T) {
	svc := restartedEventService{&fakeService{seq: 90, events: []client.Event{
		{Seq: 1, Type: "message", ThreadID: 42},
		{Seq: 90, Type: "thread_update", ThreadID: 42},
	}}}
	req := func(query string) (string, uint64, []client.Event) {
		t.Helper()
		w := httptest.NewRecorder()
		NewHandler(svc).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/events?"+query, nil))
		var reply struct {
			Stream string
			Seq    uint64
			Events []client.Event
		}
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || w.Code != http.StatusOK {
			t.Fatalf("poll failed: HTTP %d, %v", w.Code, err)
		}
		return reply.Stream, reply.Seq, reply.Events
	}
	for _, query := range []string{"since=89&stream=old-daemon", "since=90&stream=old-daemon", "since=100&stream=old-daemon"} {
		stream, seq, events := req(query)
		if stream != "new-daemon" || seq != 90 || len(events) != 3 ||
			events[0].Type != "resync" || events[1].Seq != 1 || events[2].Seq != 90 {
			t.Fatalf("skipped new stream events for %s: stream=%q seq=%d events=%+v", query, stream, seq, events)
		}
	}
	_, _, events := req("since=89&stream=new-daemon")
	if len(events) != 1 || events[0].Seq != 90 {
		t.Fatalf("same daemon must resume at the cursor: %+v", events)
	}
}

func TestRecoverMiddlewareCatchesPanic(t *testing.T) {
	h := recoverMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/panic-test", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d body=%s", w.Code, w.Body.String())
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("internal panic: boom")) {
		t.Fatalf("unexpected panic body: %s", w.Body.String())
	}
}

func TestHealthIncludesCPUSeconds(t *testing.T) {
	svc := newFakeService()
	w := httptest.NewRecorder()
	NewHandler(svc).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	v, ok := payload["cpu_seconds"].(float64)
	if !ok || v < 0 {
		t.Fatalf("expected non-negative cpu_seconds in /health, got %#v", payload["cpu_seconds"])
	}
}

func TestRunSelfTestStepHelper(t *testing.T) {
	okStep := runSelfTestStep("ok", func() (string, error) { return "ready", nil })
	if !okStep.OK || okStep.Detail != "ready" || okStep.Name != "ok" {
		t.Fatalf("unexpected ok step: %+v", okStep)
	}
	errStep := runSelfTestStep("err", func() (string, error) { return "", context.DeadlineExceeded })
	if errStep.OK || errStep.Detail == "" {
		t.Fatalf("unexpected err step: %+v", errStep)
	}
	panicStep := runSelfTestStep("panic", func() (string, error) { panic("step boom") })
	if panicStep.OK || !bytes.Contains([]byte(panicStep.Detail), []byte("panic: step boom")) {
		t.Fatalf("unexpected panic step: %+v", panicStep)
	}
}
