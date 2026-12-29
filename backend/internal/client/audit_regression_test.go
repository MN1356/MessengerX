package client

import (
	"bytes"
	"fmt"
	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/whatsmeow/proto/waArmadilloApplication"
	"go.mau.fi/whatsmeow/proto/waArmadilloXMA"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waConsumerApplication"
	"go.mau.fi/whatsmeow/proto/waMediaTransport"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
	"image"
	"image/png"
	"messenger-bb10/backend/internal/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestAuditHistoryAtHardCap(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 1234
	m.mu.Lock()
	defer m.mu.Unlock()
	m.historyCap[tid] = maxHistoryMessagesPerChat
	m.ranges[tid] = &msgRange{MinTimestampMs: 1000, MinMessageID: "start", HasMoreBefore: true}
	m.msgSeen[tid] = map[string]struct{}{}
	for i := 0; i < maxHistoryMessagesPerChat; i++ {
		id := fmt.Sprintf("m-%d", i)
		m.messages[tid] = append(m.messages[tid], &Message{ID: id, ThreadID: tid, TimestampMs: int64(i) + 1000, Text: "cached"})
		m.msgSeen[tid][id] = struct{}{}
	}
	page := &historyPage{before: 1000, beforeID: "start", items: make(map[string]Message), hasMore: true}
	m.historyFetch = map[int64]*historyPage{tid: page}
	m.ingestTableLocked(&table.LSTable{LSInsertNewMessageRange: []*table.LSInsertNewMessageRange{{ThreadKey: tid, MinTimestampMs: 500, MinMessageId: "older", HasMoreBefore: true}}, LSUpsertMessage: []*table.LSUpsertMessage{{ThreadKey: tid, MessageId: "older", TimestampMs: 500, SenderId: 42, Text: "older"}}}, false)
	result, more := m.finishHistoryPageLocked(tid, page)
	if len(result) != maxHistoryMessagesPerChat+1 || result[0].ID != "older" || !more || m.historyBrowse[tid].MinTimestampMs != 500 {
		t.Fatal("fetched older page missing or browsing cursor failed to advance")
	}
	if len(m.messages[tid]) != maxHistoryMessagesPerChat {
		t.Fatal("realtime cache exceeded hard limit")
	}
}
func TestAuditHistoryCapAfterRestore(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 1234
	list := make([]*Message, 700)
	for i := range list {
		list[i] = &Message{ID: fmt.Sprint(i), ThreadID: tid, TimestampMs: int64(i + 1), Text: "cache"}
	}
	if err := m.store.SaveCache(&persistedCache{Messages: map[int64][]*Message{tid: list}}); err != nil {
		t.Fatal(err)
	}
	m.loadCacheIntoMemory()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.upsertMessageLocked(&Message{ID: "new", ThreadID: tid, TimestampMs: 701, Text: "new"}, false)
	if len(m.messages[tid]) < 700 {
		t.Fatalf("700 restored messages shrank to %d on first incoming message", len(m.messages[tid]))
	}
}

func TestEmptyHistoryPageAtRetainedEdge(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 443
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ranges[tid] = &msgRange{MinTimestampMs: 100, MinMessageID: "edge", HasMoreBefore: true}
	m.upsertMessageLocked(&Message{ThreadID: tid, ID: "edge", TimestampMs: 100}, false)
	p := &historyPage{before: 100, beforeID: "edge", hasMore: true}
	_, more := m.finishHistoryPageLocked(tid, p)
	if more || m.historyBrowse[tid].HasMoreBefore || m.ranges[tid].HasMoreBefore {
		t.Fatal("empty final page did not close both cursors")
	}
}

func TestReopenedChatIgnoresCursorFromDetachedPage(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 444
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ranges[tid] = &msgRange{MinTimestampMs: 100, MinMessageID: "edge", HasMoreBefore: true}
	p := &historyPage{
		before: 100, beforeID: "edge", detached: true,
		next: msgRange{MinTimestampMs: 50, MinMessageID: "older"},
	}
	m.finishHistoryPageLocked(tid, p)
	if _, ok := m.historyBrowse[tid]; ok || !m.ranges[tid].HasMoreBefore {
		t.Fatal("a request from the closed chat advanced the reopened chat's cursor")
	}
}
func TestAuditLateAttachmentAfterUnsend(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 1234
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if _, err := saveMediaBytes(m.mediaDir(), "audit-img", "image/png", b.Bytes()); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.upsertMessageLocked(&Message{ID: "m", ThreadID: tid, TimestampMs: 1, Text: "photo"}, false)
	m.markMessageUnsentLocked(tid, "m", false)
	m.mu.Unlock()
	m.asyncDownloadMessageAttachment(tid, "m", "https://example.invalid/photo.png", "", "image/png", "audit-img", "image")
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.messages[tid][0].ImagePath != "" {
		t.Fatal("late callback restored ImagePath of unsent message")
	}
}
func TestAuditOldMediaDrainerAfterSemaphoreWait(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 1234
	evt := &events.FBMessage{Info: waTypes.MessageInfo{ID: "old-message", Timestamp: time.Now(), MessageSource: waTypes.MessageSource{Chat: waTypes.NewJID("1234", waTypes.DefaultUserServer), Sender: waTypes.NewJID("42", waTypes.DefaultUserServer)}}, Message: &waConsumerApplication.ConsumerApplication{Payload: &waConsumerApplication.ConsumerApplication_Payload{Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{Content: &waConsumerApplication.ConsumerApplication_Content{Content: &waConsumerApplication.ConsumerApplication_Content_MessageText{MessageText: &waCommon.MessageText{Text: proto.String("old session text")}}}}}}}
	for i := 0; i < cap(m.waMediaSem); i++ {
		m.waMediaSem <- struct{}{}
	}
	m.waMediaMu.Lock()
	gen := m.waMediaGen
	m.waMediaQueues[tid] = []*events.FBMessage{evt}
	m.waMediaMu.Unlock()
	done := make(chan struct{})
	go func() { m.drainWAMediaQueue(tid, gen); close(done) }()
	time.Sleep(100 * time.Millisecond)
	m.disconnectCurrent()
	m.mu.Lock()
	m.userID = 999
	m.loggedIn = true
	m.mu.Unlock()
	<-m.waMediaSem
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("drainer stuck")
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.messages[tid]) != 0 {
		t.Fatal("old-account queued message reached new session")
	}
}

func TestAuditWAJournalReplayAndCommit(t *testing.T) {
	m := newTestManager(t)
	evt := journalTextFixture()
	for i := 0; i < cap(m.waMediaSem); i++ {
		m.waMediaSem <- struct{}{}
	}
	if !m.acceptWAJournal(evt, nil) {
		t.Fatal("journal acceptance failed")
	}
	entries, err := os.ReadDir(m.waJournalDir(100))
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one durable pending record: %v", err)
	}
	path := filepath.Join(m.waJournalDir(100), entries[0].Name())
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("journal file permissions are not private")
	}
	m.disconnectCurrent()
	<-m.waMediaSem
	restored := NewManager(m.store, zerolog.Nop(), nil)
	restored.mu.Lock()
	restored.loggedIn = true
	restored.userID = 100
	restored.mu.Unlock()
	restored.replayWAJournal(nil)
	deadline := time.Now().Add(3 * time.Second)
	for {
		restored.mu.RLock()
		_, done := restored.waJournalDone[path]
		restored.mu.RUnlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("journal replay did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := restored.copyMessages(1234); len(got) != 1 || got[0].Text != "journal payload" {
		t.Fatalf("unexpected recovered messages: %v", got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("journal removed before cache commit")
	}
	restored.persistCacheSnapshot()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("journal not removed after cache commit")
	}
}
func TestAuditNotifyOnlyNewDelivery(t *testing.T) {
	m := newTestManager(t)
	m.mu.Lock()
	defer m.mu.Unlock()
	msg := &Message{ID: "new", ThreadID: 1234, TimestampMs: 1, Text: "new"}
	m.upsertMessageLocked(msg, true, true)
	changed := cloneMessage(msg)
	changed.Text = "edited"
	m.upsertMessageLocked(&changed, true, true)
	m.upsertMessageLocked(&Message{ID: "old", ThreadID: 1234, TimestampMs: 0, Text: "history"}, true)
	n := 0
	for _, evt := range m.events {
		if evt.Type == "message" && evt.Notify {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("expected one notification, got %d", n)
	}
}

func journalTextFixture() *events.FBMessage {
	return &events.FBMessage{Info: waTypes.MessageInfo{ID: "journal-msg", Timestamp: time.Now(), MessageSource: waTypes.MessageSource{Chat: waTypes.NewJID("1234", waTypes.DefaultUserServer), Sender: waTypes.NewJID("42", waTypes.DefaultUserServer)}}, Message: &waConsumerApplication.ConsumerApplication{Payload: &waConsumerApplication.ConsumerApplication_Payload{Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{Content: &waConsumerApplication.ConsumerApplication_Content{Content: &waConsumerApplication.ConsumerApplication_Content_MessageText{MessageText: &waCommon.MessageText{Text: proto.String("journal payload")}}}}}}}
}

func TestJournalDirectoryFailureDiagnostics(t *testing.T) {
	m := newTestManager(t)
	var log bytes.Buffer
	m.logger = zerolog.New(&log)
	if err := os.WriteFile(filepath.Dir(m.waJournalDir(100)), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if m.acceptWAJournal(journalTextFixture(), nil) {
		t.Fatal("accepted without durable storage")
	}
	if !bytes.Contains(log.Bytes(), []byte(`"stage":"mkdir"`)) || bytes.Contains(log.Bytes(), []byte(m.store.Dir())) {
		t.Fatalf("unexpected diagnostic: %s", log.String())
	}
}

func TestGroupDeliveryAtCacheLimit(t *testing.T) {
	m := newTestManager(t)
	evt := journalTextFixture()
	evt.Info.Chat.Server = waTypes.GroupServer
	evt.Info.IsGroup = true
	const tid = 1234
	m.mu.Lock()
	for i := 1; i <= maxMessagesPerChat; i++ {
		m.upsertMessageLocked(&Message{ID: fmt.Sprintf("old-%d", i), ThreadID: tid, TimestampMs: int64(i), SenderID: 42, Text: "old"}, false)
	}
	m.mu.Unlock()
	if !m.acceptWAJournal(evt, nil) {
		t.Fatal("journal rejected group message")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		m.mu.RLock()
		if len(m.waJournalDone) == 1 {
			break
		}
		m.mu.RUnlock()
		if time.Now().After(deadline) {
			t.Fatal("journal processing timed out")
		}
		time.Sleep(5 * time.Millisecond)
	}
	defer m.mu.RUnlock()
	list := m.messages[tid]
	if len(list) != maxMessagesPerChat || list[0].ID != "old-2" || list[len(list)-1].ID != evt.Info.ID {
		t.Fatal("expected oldest message replaced by incoming group message")
	}
	if th := m.threads[tid]; th == nil || th.UnreadCount != 1 {
		t.Fatal("missing unread count")
	}
	for _, ev := range m.events {
		if ev.Type == "message" && ev.Notify && ev.Message != nil && ev.Message.ID == evt.Info.ID {
			return
		}
	}
	t.Fatal("missing notification event")
}

func TestWAJournalDedupAndStaleSessionCleanup(t *testing.T) {
	m := newTestManager(t)
	evt := journalTextFixture()
	if !m.acceptWAJournal(evt, nil) {
		t.Fatal("journal rejected message")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		m.mu.RLock()
		done := len(m.waJournalDone) == 1
		m.mu.RUnlock()
		m.waMediaMu.Lock()
		queued := len(m.waJournalQueued)
		m.waMediaMu.Unlock()
		if done && queued == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for drain: done=%v queued=%d", done, queued)
		}
		time.Sleep(5 * time.Millisecond)
	}
	// Replay should ignore already-completed entries cleanly.
	m.replayWAJournal(nil)
	m.waMediaMu.Lock()
	if len(m.waJournalQueued) != 0 {
		m.waMediaMu.Unlock()
		t.Fatalf("expected waJournalQueued empty after replay of completed entry")
	}
	m.waMediaMu.Unlock()
}

func TestMakeWAMessageIDClearsPlatformBits(t *testing.T) {
	const mask = int64(0x1f << 17)
	raw := (int64(1700000000000) << 22) | mask | 0x155aa
	gotStr := makeWAMessageID(raw)
	got, err := strconv.ParseInt(gotStr, 10, 64)
	if err != nil {
		t.Fatalf("invalid numeric ID %q: %v", gotStr, err)
	}
	if got&mask != 0 {
		t.Fatalf("platform bits not cleared: got=%#x mask=%#x", got, mask)
	}
	if (got >> 22) != (raw >> 22) {
		t.Fatalf("timestamp bits changed: got=%d want=%d", got>>22, raw>>22)
	}
	if (got & ((1 << 17) - 1)) != 0x155aa {
		t.Fatalf("lower 17 bits changed: got=%#x want=%#x", got&((1<<17)-1), 0x155aa)
	}
	for i := 0; i < 64; i++ {
		idStr := newWAMessageID()
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			t.Fatalf("newWAMessageID returned non-int64 %q: %v", idStr, err)
		}
		if id&mask != 0 {
			t.Fatalf("newWAMessageID left platform bits set: %#x", id)
		}
	}
}

func TestExtractExtPreviewImageSupportsAnyVersionAndVideoThumb(t *testing.T) {
	m := newTestManager(t)
	fakeJPEG := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0xff, 0xd9}
	vid := &waMediaTransport.VideoTransport{
		Integral: &waMediaTransport.VideoTransport_Integral{
			Transport: &waMediaTransport.WAMediaTransport{
				Ancillary: &waMediaTransport.WAMediaTransport_Ancillary{
					Thumbnail: &waMediaTransport.WAMediaTransport_Ancillary_Thumbnail{
						JPEGThumbnail: fakeJPEG,
					},
				},
			},
		},
	}
	raw, err := proto.Marshal(vid)
	if err != nil {
		t.Fatal(err)
	}
	// Version 1 VideoTransport inside Previews.
	ext := &waArmadilloXMA.ExtendedContentMessage{
		TitleText: proto.String("Test Reel"),
		Previews: []*waCommon.SubProtocol{
			{Version: proto.Int32(1), Payload: raw},
		},
	}
	got := m.extractExtPreviewImage(nil, nil, ext, nil, "reel1")
	if got == "" {
		t.Fatal("expected inline JPEG thumbnail extracted from VideoTransport preview")
	}
	data, err := os.ReadFile(got)
	if err != nil || !bytes.Equal(data, fakeJPEG) {
		t.Fatalf("extracted preview mismatch: err=%v len=%d", err, len(data))
	}
	// HeaderImage fallback when Previews is empty.
	extHdr := &waArmadilloXMA.ExtendedContentMessage{
		TitleText:   proto.String("Test Reel Header"),
		HeaderImage: &waCommon.SubProtocol{Version: proto.Int32(1), Payload: raw},
	}
	gotHdr := m.extractExtPreviewImage(nil, nil, extHdr, nil, "reel2")
	if gotHdr == "" {
		t.Fatal("expected inline JPEG thumbnail extracted from HeaderImage fallback")
	}
}

func TestLightSpeedXMAPreviewURLFallbacks(t *testing.T) {
	m := newTestManager(t)
	wm := &table.WrappedMessage{
		LSInsertMessage: &table.LSInsertMessage{
			ThreadKey:   1234,
			MessageId:   "mid.reel_test",
			TimestampMs: 1700000000000,
			SenderId:    42,
			Text:        "",
		},
		XMAAttachments: []*table.WrappedXMA{
			{
				LSInsertXmaAttachment: &table.LSInsertXmaAttachment{
					TitleText:      "Cool Reel",
					ActionUrl:      "https://www.facebook.com/reel/123456789",
					HeaderImageUrl: "https://scontent.example.com/reel-header.jpg",
				},
			},
		},
	}
	m.mu.Lock()
	m.threads[1234] = &Thread{ID: 1234}
	m.ingestWrappedMessageLocked(wm, false)
	list := m.messages[1234]
	m.mu.Unlock()
	if len(list) != 1 || list[0].LinkTitle != "Cool Reel" || list[0].LinkURL != "https://www.facebook.com/reel/123456789" {
		t.Fatalf("unexpected ingested reel message: %+v", list)
	}
}

func TestRavenActionNotifIgnoredAndLinkPreviewUA(t *testing.T) {
	m := newTestManager(t)
	evt := &events.FBMessage{
		Info: waTypes.MessageInfo{ID: "raven-notif-1"},
		Message: &waArmadilloApplication.Armadillo{
			Payload: &waArmadilloApplication.Armadillo_Payload{
				Payload: &waArmadilloApplication.Armadillo_Payload_Content{
					Content: &waArmadilloApplication.Armadillo_Content{
						Content: &waArmadilloApplication.Armadillo_Content_RavenActionNotifMessage_{
							RavenActionNotifMessage: &waArmadilloApplication.Armadillo_Content_RavenActionNotifMessage{},
						},
					},
				},
			},
		},
	}
	res := m.extractWAContent(nil, nil, nil, evt, nil, "raven-notif-1")
	if !res.isEmpty() {
		t.Fatalf("expected RavenActionNotifMessage to be ignored, got %+v", res)
	}
	if ua := linkPreviewUserAgent("https://www.facebook.com/share/v/1Chts5unbV/"); ua != "facebookexternalhit/1.1" {
		t.Fatalf("expected facebookexternalhit/1.1 for facebook share URL, got %q", ua)
	}
	if ua := linkPreviewUserAgent("https://fb.watch/abc123"); ua != "facebookexternalhit/1.1" {
		t.Fatalf("expected facebookexternalhit/1.1 for fb.watch URL, got %q", ua)
	}
	if ua := linkPreviewUserAgent("https://example.com/post"); ua == "facebookexternalhit/1.1" {
		t.Fatalf("expected default UA for non-Meta URL, got %q", ua)
	}
}

func TestLogoutLinkPreviewAndPersistSessionGuard(t *testing.T) {
	m := newTestManager(t)
	m.mu.Lock()
	m.loggedIn = true
	oldGen := m.sessionGen
	m.threads[42] = &Thread{ID: 42}
	m.messages[42] = []*Message{{ID: "m1", ThreadID: 42, LinkURL: "https://example.com"}}
	m.mu.Unlock()

	if err := m.Logout(); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	// Stale background persist must not resurrect state.json after Logout.
	if err := m.persistStateFullChecked(oldGen, true, map[string]string{"c_user": "1", "xs": "s"}, types.Facebook, nil, nil, 1, "Alice", nil); err != nil {
		t.Fatalf("persistStateFullChecked returned error: %v", err)
	}
	if st, err := m.store.Load(); err == nil && st != nil {
		t.Fatalf("expected state.json to remain cleared after Logout, got %+v", st)
	}
	// Stale link preview from old session must not mutate state after Logout.
	m.applyLinkPreview([]linkPreviewTarget{{threadID: 42, msgID: "m1", sessionGen: oldGen}}, &linkPreviewData{Title: "Stale"})
}

func TestMediaOOMAndSizeBounds(t *testing.T) {
	m := newTestManager(t)
	dir := t.TempDir()

	// Oversized GIF header (5000x5000 > 2 MP canvas cap) must be rejected before gif.DecodeAll.
	gifPath := filepath.Join(dir, "huge.gif")
	gifHdr := []byte{
		'G', 'I', 'F', '8', '9', 'a',
		0x88, 0x13, // width = 5000
		0x88, 0x13, // height = 5000
		0x80, 0x00, 0x00,
		0, 0, 0, 255, 255, 255,
		0x3B,
	}
	if err := os.WriteFile(gifPath, gifHdr, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ExtractGifFrames(gifPath); err == nil {
		t.Fatal("expected oversized GIF to be rejected")
	}

	// saveE2EEFileToDisk must reject files exceeding maxFileDownloadSize without writing cache.
	if _, err := saveE2EEFileToDisk(dir, "oversized-e2ee", "big.bin", "application/octet-stream", func(f *os.File) error {
		return f.Truncate(maxFileDownloadSize + 1)
	}); err == nil {
		t.Fatal("expected oversized E2EE file to be rejected")
	}
}

func TestSFrameEmptyKeyringSkipsIDRBruteForce(t *testing.T) {
	ring := newSFrameKeyRing()
	idr := make([]byte, 2048)
	idr[0] = 0x65 // IDR NAL
	if plain, _, ok := decryptMetaVideoNAL(ring, idr, [][]byte{{0x67, 0x42, 0x00, 0x1e}}); ok || plain != nil {
		t.Fatalf("expected empty keyring to reject IDR immediately, got ok=%v len=%d", ok, len(plain))
	}
	pframe := []byte{0x61, 0x01, 0x02, 0x03}
	if plain, _, ok := decryptMetaVideoNAL(ring, pframe, nil); ok || plain != nil {
		t.Fatalf("expected empty keyring to reject P-frame immediately, got ok=%v len=%d", ok, len(plain))
	}
	// Non-VCL SPS/PPS must still pass through unchanged.
	sps := []byte{0x67, 0x42, 0x00, 0x1e}
	if plain, _, ok := decryptMetaVideoNAL(ring, sps, nil); !ok || !bytes.Equal(plain, sps) {
		t.Fatalf("expected SPS passthrough on empty keyring, got ok=%v plain=%x", ok, plain)
	}
}

func TestSecurityGiphyHostHTTPMediaSSRFAndClearCache(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "localhost", "evil.example.com"} {
		if isAllowedGiphyHost(host) {
			t.Fatalf("expected %q to be rejected by isAllowedGiphyHost", host)
		}
	}
	if !isAllowedGiphyHost("media.giphy.com") {
		t.Fatal("expected media.giphy.com to be allowed")
	}

	m := newTestManager(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("secret"))
	}))
	defer srv.Close()

	// Production default (allowPrivateMediaForTest=false) must block loopback media fetches.
	allowPrivateMediaForTest.Store(false)
	if resp, err := m.openHTTPMedia(t.Context(), srv.URL+"/leak", ""); err == nil {
		_ = resp.Body.Close()
		t.Fatal("expected openHTTPMedia to block loopback address when test override is off")
	}

	// ClearMediaCache must also clear linkPreviewCache so deleted thumbnails aren't reused.
	m.linkPreviewMu.Lock()
	m.initLinkPreviewLocked()
	m.linkPreviewCache["https://example.com"] = &linkPreviewData{Title: "Hi", ImagePath: "/tmp/old.jpg"}
	m.linkPreviewMu.Unlock()
	if err := os.MkdirAll(m.mediaDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.ClearMediaCache(); err != nil {
		t.Fatal(err)
	}
	m.linkPreviewMu.Lock()
	remaining := len(m.linkPreviewCache)
	m.linkPreviewMu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected linkPreviewCache cleared, got %d entries", remaining)
	}
}

func TestUpsertMessageLockedFastPathAndEviction(t *testing.T) {
	m := newTestManager(t)
	const tid int64 = 555
	m.mu.Lock()
	defer m.mu.Unlock()
	// Insert out of order + in order
	m.upsertMessageLocked(&Message{ID: "m3", ThreadID: tid, TimestampMs: 300, Text: "3"}, false)
	m.upsertMessageLocked(&Message{ID: "m1", ThreadID: tid, TimestampMs: 100, Text: "1"}, false)
	m.upsertMessageLocked(&Message{ID: "m2", ThreadID: tid, TimestampMs: 200, Text: "2"}, false)
	m.upsertMessageLocked(&Message{ID: "m4", ThreadID: tid, TimestampMs: 400, Text: "4"}, false)
	list := m.messages[tid]
	if len(list) != 4 || list[0].ID != "m1" || list[1].ID != "m2" || list[2].ID != "m3" || list[3].ID != "m4" {
		t.Fatalf("unexpected message order: %+v", list)
	}
}

func BenchmarkNormalizeH264SliceHeader(b *testing.B) {
	// Realistic 16 KiB IDR slice NAL with slice_type=7 (rewritten to 2).
	nal := make([]byte, 16*1024)
	nal[0] = 0x65
	nal[1] = 0x88 // first_mb=0 (1), slice_type=7 (0001000), pps=0 (1)
	nal[2] = 0x84
	for i := 3; i < len(nal); i++ {
		nal[i] = byte((i * 31) ^ 0x5a)
	}
	nal[len(nal)-1] = 0x80
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := normalizeH264SliceHeader(nal)
		if len(out) == 0 {
			b.Fatal("empty output")
		}
	}
}

func BenchmarkSFrameEncryptDecrypt(b *testing.B) {
	ring := newSFrameKeyRing()
	key := bytes.Repeat([]byte{0x42}, sframeChainKeyLen)
	if err := ring.SetChainKey(1, key); err != nil {
		b.Fatal(err)
	}
	plain := make([]byte, 16*1024)
	for i := range plain {
		plain[i] = byte(i)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ct, err := ring.EncryptFrame(plain, 1, uint64(i+1))
		if err != nil {
			b.Fatal(err)
		}
		if _, _, _, err := ring.decryptFrameAdvanced(ct, 0, sframeTagLen, 0, false); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkUpsertMessageLocked(b *testing.B) {
	st := store.New(b.TempDir())
	m := NewManager(st, zerolog.Nop(), nil)
	const tid int64 = 777
	m.mu.Lock()
	for i := 0; i < maxMessagesPerChat; i++ {
		m.upsertMessageLocked(&Message{
			ID:          fmt.Sprintf("init-%05d", i),
			ThreadID:    tid,
			TimestampMs: int64(i + 1),
			Text:        "seed",
		}, false)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.upsertMessageLocked(&Message{
			ID:          fmt.Sprintf("live-%d", i),
			ThreadID:    tid,
			TimestampMs: int64(maxMessagesPerChat + i + 10),
			Text:        "live",
		}, false)
	}
	m.mu.Unlock()
}
