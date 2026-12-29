package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/messagix"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/securehistory"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/util/l10n"
	"go.mau.fi/whatsmeow/proto/waArmadilloApplication"
	"go.mau.fi/whatsmeow/proto/waArmadilloXMA"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waConsumerApplication"
	"go.mau.fi/whatsmeow/proto/waMsgApplication"
	"go.mau.fi/whatsmeow"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
	"maunium.net/go/mautrix/bridgev2"
	"messenger-bb10/backend/internal/store"
)

func TestSaveAndFindCachedMedia(t *testing.T) {
	dir := t.TempDir()

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}

	p1, err := saveMediaBytes(dir, "msg-png-1", "image/png", pngBuf.Bytes())
	if err != nil {
		t.Fatalf("saveMediaBytes png failed: %v", err)
	}
	info, err := os.Stat(p1)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 file, got info=%v err=%v", info, err)
	}
	if got := findCachedMedia(dir, "msg-png-1"); got != p1 {
		t.Fatalf("cache hit mismatch: got %q want %q", got, p1)
	}

	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	p2, err := saveMediaBytes(dir, "msg-jpg-2", "", jpgBuf.Bytes())
	if err != nil {
		t.Fatalf("saveMediaBytes jpg failed: %v", err)
	}
	if got := findCachedMedia(dir, "msg-jpg-2"); got != p2 {
		t.Fatalf("cache hit mismatch: got %q want %q", got, p2)
	}
}

func TestApplyReactionLocked(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.upsertMessageLocked(&Message{
		ID:          "m1",
		ThreadID:    100,
		SenderID:    1,
		Text:        "hello",
		TimestampMs: 1000,
	}, false)

	if !mgr.applyReactionLocked(100, "m1", "u1", "❤️", true) {
		t.Fatal("expected add reaction to report changed")
	}
	if !mgr.applyReactionLocked(100, "m1", "u2", "👍", true) {
		t.Fatal("expected second actor reaction to report changed")
	}
	if mgr.applyReactionLocked(100, "m1", "u2", "👍", true) {
		t.Fatal("expected duplicate same reaction to return false")
	}
	if !mgr.applyReactionLocked(100, "m1", "u1", "😂", true) {
		t.Fatal("expected changing reaction to return true")
	}
	if len(mgr.messages[100][0].Reactions) != 2 || mgr.messages[100][0].Reactions["u1"] != "😂" {
		t.Fatalf("unexpected reactions map: %+v", mgr.messages[100][0].Reactions)
	}
	if !mgr.applyReactionLocked(100, "m1", "u1", "", true) {
		t.Fatal("expected removing reaction to return true")
	}
	if len(mgr.messages[100][0].Reactions) != 1 || mgr.messages[100][0].Reactions["u2"] != "👍" {
		t.Fatalf("unexpected reactions after remove: %+v", mgr.messages[100][0].Reactions)
	}
	evtCount := len(mgr.events)
	mgr.mu.Unlock()
	if evtCount != 4 {
		t.Fatalf("expected 4 published reaction events, got %d", evtCount)
	}
}

func TestIngestThreadAvatars(t *testing.T) {
	prevAllow := allowPrivateMediaForTest.Swap(true)
	t.Cleanup(func() { allowPrivateMediaForTest.Store(prevAllow) })
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 0, G: 128, B: 255, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/expired.png" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBuf.Bytes())
	}))
	defer srv.Close()

	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.ingestTableLocked(&table.LSTable{
		LSDeleteThenInsertContact: []*table.LSDeleteThenInsertContact{
			{Id: 101, Name: "Alice", ProfilePictureUrl: srv.URL + "/expired.png", ProfilePictureFallbackUrl: srv.URL + "/alice.png"},
			{Id: 303, Name: "Bob", ProfilePictureUrl: srv.URL + "/bob.png"},
			{Id: 304, Name: "Carol", ProfilePictureUrl: srv.URL + "/carol.png"},
		},
		LSDeleteThenInsertThread: []*table.LSDeleteThenInsertThread{
			{ThreadKey: 101, ThreadType: table.ONE_TO_ONE, ThreadName: "Alice", LastActivityTimestampMs: 2000},
			{ThreadKey: 202, ThreadType: table.GROUP_THREAD, ThreadName: "Team", ThreadPictureUrl: srv.URL + "/team.png", LastActivityTimestampMs: 1000},
			{ThreadKey: 404, ThreadType: table.GROUP_THREAD, ThreadName: "GroupNoPic", ThreadPictureUrlFallback: "/messaging/lightspeed/media_fallback/?entity_id=404", LastActivityTimestampMs: 500},
			{ThreadKey: 505, ThreadType: table.GROUP_THREAD, ThreadName: "EmptyGroup", LastActivityTimestampMs: 400},
		},
		LSAddParticipantIdToGroupThread: []*table.LSAddParticipantIdToGroupThread{
			{ThreadKey: 404, ContactId: 303},
			{ThreadKey: 404, ContactId: 304},
		},
	}, true)
	mgr.mu.Unlock()

	mgr.refreshGroupCollage(404)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mgr.mu.RLock()
		p1 := mgr.threads[101].AvatarPath
		p2 := mgr.threads[202].AvatarPath
		p3 := mgr.threads[404].AvatarPath
		p4 := mgr.threads[505].AvatarPath
		mgr.mu.RUnlock()
		if p1 != "" && p2 != "" && strings.HasPrefix(filepath.Base(p3), "grp_col_") && strings.HasPrefix(filepath.Base(p4), "grp_mock_") {
			for _, p := range []string{p1, p2, p3, p4} {
				if _, err := os.Stat(p); err != nil {
					t.Fatalf("stat %s: %v", p, err)
				}
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for thread avatars to download")
}

func TestDownloadHTTPImageRelativeFallback(t *testing.T) {
	prevAllow := allowPrivateMediaForTest.Swap(true)
	t.Cleanup(func() { allowPrivateMediaForTest.Store(prevAllow) })
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 12, G: 200, B: 34, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/messaging/lightspeed/media_fallback/" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBuf.Bytes())
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	saved := mgr.downloadHTTPImage(t.Context(), u.String()+"/messaging/lightspeed/media_fallback/?entity_id=1", "", "rel-test")
	if saved == "" {
		t.Fatalf("expected saved path for media_fallback URL")
	}
	if _, err := os.Stat(saved); err != nil {
		t.Fatalf("stat saved: %v", err)
	}
}

func TestParseCookieBundleAndSyncRotation(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "cookie-editor-json",
			raw:  `[{"name":"xs","value":"xsVal"},{"name":"c_user","value":"12345"},{"name":"datr","value":"datrVal"},{"name":"fr","value":"frVal"}]`,
			want: "frVal",
		},
		{
			name: "header-string",
			raw:  "Cookie: datr=datrVal; c_user=12345; xs=xsVal; fr=frVal",
			want: "frVal",
		},
		{
			name: "netscape-txt",
			raw:  "# comment\n.facebook.com\tTRUE\t/\tTRUE\t1900000000\txs\txsVal\n.facebook.com\tTRUE\t/\tTRUE\t1900000000\tc_user\t12345\n.facebook.com\tTRUE\t/\tTRUE\t1900000000\tdatr\tdatrVal\n.facebook.com\tTRUE\t/\tTRUE\t1900000000\tfr\tfrVal\n",
			want: "frVal",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseCookieBundle(tc.raw)
			if got["xs"] != "xsVal" || got["c_user"] != "12345" || got["datr"] != "datrVal" || got["fr"] != tc.want {
				t.Fatalf("unexpected parsed cookies: %+v", got)
			}
		})
	}

	st := store.New(t.TempDir())
	mgr := NewManager(st, zerolog.Nop(), nil)
	if err := mgr.persistState(map[string]string{"xs": "old", "c_user": "1", "datr": "d"}, 1, "U", nil); err != nil {
		t.Fatal(err)
	}
	loaded, err := mgr.LoadSavedSync()
	if err != nil || loaded == nil || mgr.lastSavedCookies["xs"] != "old" {
		t.Fatalf("LoadSavedSync mismatch: err=%v loaded=%+v saved=%+v", err, loaded, mgr.lastSavedCookies)
	}
	if !mgr.NeedsSavedConnect() {
		t.Fatalf("expected NeedsSavedConnect=true after LoadSavedSync")
	}
	if err := mgr.persistState(map[string]string{"xs": "rotated", "c_user": "1", "datr": "d", "fr": "newfr"}, 1, "U", nil); err != nil {
		t.Fatal(err)
	}
	reloaded, err := st.Load()
	if err != nil || reloaded.Cookies["xs"] != "rotated" || reloaded.Cookies["fr"] != "newfr" {
		t.Fatalf("rotated cookies not persisted: %+v err=%v", reloaded, err)
	}
	if err := mgr.Logout(); err != nil {
		t.Fatal(err)
	}
	if mgr.NeedsSavedConnect() {
		t.Fatalf("expected NeedsSavedConnect=false after Logout")
	}
}

func TestSaveAndFindCachedFile(t *testing.T) {
	dir := t.TempDir()
	pdfData := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n")
	p, err := saveFileBytes(dir, "doc-1", "../report.pdf", "application/pdf", pdfData)
	if err != nil {
		t.Fatalf("saveFileBytes failed: %v", err)
	}
	if filepath.Ext(p) != ".pdf" {
		t.Fatalf("expected .pdf extension, got %q", p)
	}
	if got := findCachedFile(dir, "doc-1"); got != p {
		t.Fatalf("findCachedFile mismatch: got %q want %q", got, p)
	}
	if s := sanitizeFileName(`..\..\secret.txt`); s != "secret.txt" {
		t.Fatalf("sanitizeFileName traversal: got %q", s)
	}
	if !isMetaCookieHost("web.facebook.com") || !isMetaCookieHost("facebook.com") || !isMetaCookieHost("www.messenger.com") {
		t.Fatal("expected meta hosts to match")
	}
	if isMetaCookieHost("evilfacebook.com") || isMetaCookieHost("fbcdn.net") {
		t.Fatal("unexpected non-meta host match")
	}
}

func TestExtractWAContentCallsLinksAndEvents(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)

	// 1. Armadillo missed audio call via TargetType
	missedCallEvt := &events.FBMessage{
		Message: &waArmadilloApplication.Armadillo{
			Payload: &waArmadilloApplication.Armadillo_Payload{
				Payload: &waArmadilloApplication.Armadillo_Payload_Content{
					Content: &waArmadilloApplication.Armadillo_Content{
						Content: &waArmadilloApplication.Armadillo_Content_ExtendedContentMessage{
							ExtendedContentMessage: &waArmadilloXMA.ExtendedContentMessage{
								TargetType: waArmadilloXMA.ExtendedContentMessage_RTC_MISSED_AUDIO_CALL.Enum(),
							},
						},
					},
				},
			},
		},
	}
	res := mgr.extractWAContent(t.Context(), nil, nil, missedCallEvt, nil, "m-call-1")
	if res.kind != "call" || res.callType != "audio" || !res.callMissed || res.text != "Missed voice call" {
		t.Fatalf("unexpected Armadillo missed call result: %+v", res)
	}

	// 2. ExtendedTextMessage link unwrapping l.php redirect
	linkEvt := &events.FBMessage{
		Message: &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content{
						Content: &waConsumerApplication.ConsumerApplication_Content_ExtendedTextMessage{
							ExtendedTextMessage: &waConsumerApplication.ConsumerApplication_ExtendedTextMessage{
								Text:         &waCommon.MessageText{Text: proto.String("Check this out")},
								CanonicalURL: proto.String("https://l.facebook.com/l.php?u=https%3A%2F%2Fexample.com%2Farticle&h=abc"),
								Title:        proto.String("Example Article"),
								Description:  proto.String("Summary text"),
							},
						},
					},
				},
			},
		},
	}
	linkRes := mgr.extractWAContent(t.Context(), nil, nil, linkEvt, nil, "m-link-1")
	if linkRes.linkURL != "https://example.com/article" || linkRes.linkTitle != "Example Article" || linkRes.linkDesc != "Summary text" {
		t.Fatalf("unexpected ExtendedTextMessage result: %+v", linkRes)
	}

	// 3. Bare URL in plain MessageText
	bareEvt := &events.FBMessage{
		Message: &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content{
						Content: &waConsumerApplication.ConsumerApplication_Content_MessageText{
							MessageText: &waCommon.MessageText{Text: proto.String("See (https://openai.com/docs).")},
						},
					},
				},
			},
		},
	}
	bareRes := mgr.extractWAContent(t.Context(), nil, nil, bareEvt, nil, "m-bare-1")
	if bareRes.linkURL != "https://openai.com/docs" {
		t.Fatalf("expected extracted bare URL, got %q", bareRes.linkURL)
	}

	// 4. Live events.FBCallEvent ended call
	mgr.ingestWACallEvent(&events.FBCallEvent{
		ID:        "evt-1",
		ParentID:  "call-999",
		Chat:      waTypes.JID{User: "123456", Server: waTypes.MessengerServer},
		Actor:     waTypes.JID{User: "123456", Server: waTypes.MessengerServer},
		CallType:  "audio",
		EventType: "ended",
		Duration:  55 * time.Second,
		Timestamp: time.Unix(1700000000, 0),
	})
	mgr.mu.RLock()
	msgs := mgr.messages[123456]
	mgr.mu.RUnlock()
	if len(msgs) != 1 || msgs[0].Kind != "call" || msgs[0].Text != "Voice call (0:55)" || msgs[0].CallMissed {
		t.Fatalf("unexpected ingested FBCallEvent message: %+v", msgs)
	}
}

func TestIngestWrappedMessageFilesStickersAndCalls(t *testing.T) {
	prevAllow := allowPrivateMediaForTest.Swap(true)
	t.Cleanup(func() { allowPrivateMediaForTest.Store(prevAllow) })
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	pdfBytes := []byte("%PDF-1.4\nhello")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sticker.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBuf.Bytes())
		case "/spec.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write(pdfBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.upsertThreadLocked(777, "Bob", "", 100, 0, false, table.ONE_TO_ONE, nil, true)

	// XMA call log
	mgr.ingestWrappedMessageLocked(&table.WrappedMessage{
		LSInsertMessage: &table.LSInsertMessage{
			ThreadKey:   777,
			MessageId:   "m-xma-call",
			SenderId:    777,
			TimestampMs: 1000,
		},
		XMAAttachments: []*table.WrappedXMA{{
			LSInsertXmaAttachment: &table.LSInsertXmaAttachment{
				TitleText: "Missed voice call",
			},
			CTA: &table.LSInsertAttachmentCta{Type_: "xma_rtc_missed_audio"},
		}},
	}, true)

	// Sticker message
	mgr.ingestWrappedMessageLocked(&table.WrappedMessage{
		LSInsertMessage: &table.LSInsertMessage{
			ThreadKey:   777,
			MessageId:   "m-sticker",
			SenderId:    777,
			TimestampMs: 2000,
		},
		Stickers: []*table.LSInsertStickerAttachment{{
			PlayableUrl:         srv.URL + "/sticker.png",
			PlayableUrlMimeType: "image/png",
		}},
	}, true)

	// PDF blob attachment
	mgr.ingestWrappedMessageLocked(&table.WrappedMessage{
		LSInsertMessage: &table.LSInsertMessage{
			ThreadKey:   777,
			MessageId:   "m-file",
			SenderId:    777,
			TimestampMs: 3000,
		},
		BlobAttachments: []*table.LSInsertBlobAttachment{{
			Filename:            "spec.pdf",
			Filesize:            int64(len(pdfBytes)),
			PlayableUrl:         srv.URL + "/spec.pdf",
			PlayableUrlMimeType: "application/pdf",
			AttachmentType:      table.AttachmentTypeFile,
		}},
	}, true)
	mgr.mu.Unlock()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mgr.mu.RLock()
		var gotCall, gotSticker, gotFile *Message
		for _, m := range mgr.messages[777] {
			switch m.ID {
			case "m-xma-call":
				gotCall = m
			case "m-sticker":
				gotSticker = m
			case "m-file":
				gotFile = m
			}
		}
		ready := gotCall != nil && gotSticker != nil && gotSticker.ImagePath != "" && gotFile != nil && gotFile.FilePath != ""
		mgr.mu.RUnlock()
		if ready {
			if gotCall.Kind != "call" || !gotCall.CallMissed || gotCall.LinkURL != "" {
				t.Fatalf("unexpected wrapped call message: %+v", gotCall)
			}
			if gotFile.Kind != "file" || gotFile.FileName != "spec.pdf" || gotFile.FileSize != int64(len(pdfBytes)) {
				t.Fatalf("unexpected wrapped file message: %+v", gotFile)
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for wrapped sticker and file downloads")
}

func TestNativeLoginStepConversionAndDevicePersistence(t *testing.T) {
	st := store.New(t.TempDir())
	mgr := NewManager(st, zerolog.Nop(), nil)

	devID := uuid.New()
	famID := uuid.New()
	ns := &types.NativeSession{
		AccessToken:    "tok-123",
		AppID:          "256002347743983",
		DeviceID:       devID,
		FamilyDeviceID: famID,
	}
	ld := &types.MessengerLoginDevice{
		DeviceID:       devID,
		FamilyDeviceID: famID,
		MachineID:      "mach-1",
	}
	if err := mgr.persistStateFull(map[string]string{"xs": "x", "c_user": "1", "datr": "d"}, types.MessengerLiteAndroid, ns, ld, 1, "Alice", nil); err != nil {
		t.Fatal(err)
	}

	mgr2 := NewManager(st, zerolog.Nop(), nil)
	loaded, err := mgr2.LoadSavedSync()
	if err != nil || loaded == nil {
		t.Fatalf("LoadSavedSync failed: err=%v loaded=%+v", err, loaded)
	}
	if mgr2.platform != types.MessengerLiteAndroid || mgr2.nativeSession == nil || mgr2.nativeSession.AccessToken != "tok-123" || mgr2.loginDevice == nil || mgr2.loginDevice.MachineID != "mach-1" {
		t.Fatalf("native session/device not restored: plat=%v ns=%+v ld=%+v", mgr2.platform, mgr2.nativeSession, mgr2.loginDevice)
	}

	converted := mgr2.convertBridgeLoginStep(&bridgev2.LoginStep{
		Type:         bridgev2.LoginStepTypeUserInput,
		StepID:       "2fa",
		Instructions: l10n.Unlocalized("Enter code"),
		UserInputParams: &bridgev2.LoginUserInputParams{
			CanCancel: true,
			Fields: []bridgev2.LoginInputDataField{{
				ID:   "code",
				Name: l10n.Unlocalized("Code"),
				Type: bridgev2.LoginInputFieldType2FACode,
			}},
		},
	})
	if converted.Type != "user_input" || !converted.CanCancel || len(converted.Fields) != 1 || converted.Fields[0].ID != "code" {
		t.Fatalf("unexpected converted LoginStep: %+v", converted)
	}

	recaptchaStep := mgr2.convertBridgeLoginStep(&bridgev2.LoginStep{
		Type:         bridgev2.LoginStepTypeCookies,
		StepID:       "com.beeper.meta.login.recaptcha",
		Instructions: l10n.Unlocalized("Solve reCAPTCHA"),
		CookiesParams: &bridgev2.LoginCookiesParams{
			URL: "https://m.facebook.com/recaptcha/challenge",
		},
	})
	if recaptchaStep.Type != "recaptcha" || recaptchaStep.WebviewURL != "https://m.facebook.com/recaptcha/challenge" {
		t.Fatalf("expected recaptcha step conversion, got: %+v", recaptchaStep)
	}

	cookieStep := mgr2.convertBridgeLoginStep(&bridgev2.LoginStep{
		Type:   bridgev2.LoginStepTypeCookies,
		StepID: "com.beeper.meta.login.cookies",
		CookiesParams: &bridgev2.LoginCookiesParams{
			URL: "https://m.facebook.com/login/",
		},
	})
	if cookieStep.Type != "cookies" || cookieStep.WebviewURL != "https://m.facebook.com/login/" {
		t.Fatalf("expected non-recaptcha cookies step to stay cookies, got: %+v", cookieStep)
	}

	var captchaPNG bytes.Buffer
	captchaImg := image.NewRGBA(image.Rect(0, 0, 8, 8))
	captchaImg.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	_ = png.Encode(&captchaPNG, captchaImg)
	captchaStep := mgr2.convertBridgeLoginStep(&bridgev2.LoginStep{
		Type:         bridgev2.LoginStepTypeUserInput,
		StepID:       "com.beeper.meta.login.captcha",
		Instructions: l10n.Unlocalized("Facebook requires solving a captcha"),
		UserInputParams: &bridgev2.LoginUserInputParams{
			Attachments: []*bridgev2.LoginUserInputAttachment{
				{
					Type:    "m.image",
					Content: captchaPNG.Bytes(),
				},
			},
			Fields: []bridgev2.LoginInputDataField{
				{ID: "captcha_code", Name: l10n.Unlocalized("Captcha code"), Type: bridgev2.LoginInputFieldTypeCaptchaCode},
			},
		},
	})
	if captchaStep.ImagePath == "" {
		t.Fatal("expected captcha ImagePath to be saved even when attachment MimeType is empty")
	}
	if _, statErr := os.Stat(captchaStep.ImagePath); statErr != nil {
		t.Fatalf("expected saved captcha image on disk: %v", statErr)
	}
}

func TestBuildCircleAvatarPNG(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			src.Set(x, y, color.RGBA{R: 12, G: 132, B: 255, A: 255})
		}
	}
	var inBuf bytes.Buffer
	if err := png.Encode(&inBuf, src); err != nil {
		t.Fatal(err)
	}
	outBytes, err := buildCircleAvatarPNG(inBuf.Bytes())
	if err != nil {
		t.Fatalf("buildCircleAvatarPNG failed: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(outBytes))
	if err != nil {
		t.Fatalf("png decode failed: %v", err)
	}
	if decoded.Bounds().Dx() != 96 || decoded.Bounds().Dy() != 96 {
		t.Fatalf("expected 96x96 bounds, got %v", decoded.Bounds())
	}
	_, _, _, cornerA := decoded.At(0, 0).RGBA()
	_, _, _, centerA := decoded.At(48, 48).RGBA()
	if cornerA != 0 {
		t.Fatalf("expected transparent corner, got alpha=%d", cornerA)
	}
	if centerA != 0xffff {
		t.Fatalf("expected opaque center, got alpha=%d", centerA)
	}
}

func TestMarkReadAndReactLocalToggle(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 77
	mgr.threads[42] = &Thread{
		ID:             42,
		Name:           "Bob",
		UnreadCount:    5,
		LastActivityMs: 12345,
	}
	mgr.upsertMessageLocked(&Message{
		ID:          "m1",
		ThreadID:    42,
		SenderID:    99,
		Text:        "hello",
		TimestampMs: 12345,
	}, false)
	mgr.mu.Unlock()

	if err := mgr.MarkRead(t.Context(), 42); err != nil {
		t.Fatalf("MarkRead failed: %v", err)
	}
	mgr.mu.RLock()
	unread := mgr.threads[42].UnreadCount
	mgr.mu.RUnlock()
	if unread != 0 {
		t.Fatalf("expected unread=0 after MarkRead, got %d", unread)
	}

	if err := mgr.React(t.Context(), 42, "m1", "❤️"); err != nil {
		t.Fatalf("React add failed: %v", err)
	}
	mgr.mu.RLock()
	gotEmoji := mgr.messages[42][0].Reactions["77"]
	mgr.mu.RUnlock()
	if gotEmoji != "❤️" {
		t.Fatalf("expected ❤️ reaction, got %q", gotEmoji)
	}

	// Repeating the same emoji toggles it off
	if err := mgr.React(t.Context(), 42, "m1", "❤️"); err != nil {
		t.Fatalf("React toggle off failed: %v", err)
	}
	mgr.mu.RLock()
	_, stillPresent := mgr.messages[42][0].Reactions["77"]
	mgr.mu.RUnlock()
	if stillPresent {
		t.Fatalf("expected repeated emoji to toggle reaction off")
	}
}

func TestReplyUnsendAndTypingLocal(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 77
	mgr.threads[42] = &Thread{ID: 42, Name: "Bob", ThreadType: int64(table.ONE_TO_ONE)}
	mgr.upsertMessageLocked(&Message{
		ID:          "m1",
		ThreadID:    42,
		SenderID:    99,
		SenderName:  "Bob",
		Text:        "hello",
		ImagePath:   "/tmp/img.png",
		TimestampMs: 12345,
	}, false)
	mgr.mu.Unlock()

	if err := mgr.SetTyping(t.Context(), 42, true); err != nil {
		t.Fatalf("SetTyping offline failed: %v", err)
	}
	if err := mgr.Unsend(t.Context(), 42, "m1"); err != nil {
		t.Fatalf("Unsend failed: %v", err)
	}
	mgr.mu.RLock()
	unsent := mgr.messages[42][0]
	mgr.mu.RUnlock()
	if unsent.Kind != "unsent" || unsent.Text != "Message unsent" || unsent.ImagePath != "" {
		t.Fatalf("expected unsent cleared message, got %+v", unsent)
	}
}

func TestReadOutgoingMediaValidation(t *testing.T) {
	if _, err := readOutgoingMedia(""); err == nil {
		t.Fatal("expected error for empty path")
	}
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	src := image.NewRGBA(image.Rect(0, 0, 12, 8))
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := readOutgoingMedia("file://" + imgPath)
	if err != nil {
		t.Fatalf("readOutgoingMedia failed: %v", err)
	}
	if !out.isImage || out.mimeType != "image/png" || out.width != 12 || out.height != 8 {
		t.Fatalf("unexpected outgoing media metadata: %+v", out)
	}

	wrapped, err := wrapOutgoingE2EEMedia(out, whatsmeow.UploadResponse{
		ObjectID:      "obj-123",
		DirectPath:    "/v/t62.7118-24/abc",
		FileSHA256:    []byte{1, 2, 3},
		FileEncSHA256: []byte{4, 5, 6},
		MediaKey:      []byte{7, 8, 9},
	})
	if err != nil {
		t.Fatalf("wrapOutgoingE2EEMedia failed: %v", err)
	}
	imgContent, ok := wrapped.(*waConsumerApplication.ConsumerApplication_Content_ImageMessage)
	if !ok || imgContent.ImageMessage == nil {
		t.Fatalf("expected ImageMessage content, got %T", wrapped)
	}
	decoded, err := imgContent.ImageMessage.Decode()
	if err != nil {
		t.Fatalf("ImageMessage.Decode failed: %v", err)
	}
	anc := decoded.GetIntegral().GetTransport().GetAncillary()
	if anc.GetObjectID() != "obj-123" || anc.GetThumbnail().GetThumbnailWidth() != 12 || anc.GetThumbnail().GetThumbnailHeight() != 8 {
		t.Fatalf("missing E2EE ancillary objectID/thumbnail: %+v", anc)
	}
	if decoded.GetAncillary().GetWidth() != 12 || decoded.GetAncillary().GetHeight() != 8 {
		t.Fatalf("unexpected image ancillary dimensions: %+v", decoded.GetAncillary())
	}

	oggPath := filepath.Join(dir, "voice_note.ogg")
	if err := os.WriteFile(oggPath, []byte("OggS\x00\x02dummy"), 0o600); err != nil {
		t.Fatal(err)
	}
	voiceOut, err := readOutgoingMedia(oggPath)
	if err != nil {
		t.Fatalf("readOutgoingMedia ogg failed: %v", err)
	}
	voiceOut.isVoice = true
	voiceOut.durationMS = 3400
	wrappedVoice, err := wrapOutgoingE2EEMedia(voiceOut, whatsmeow.UploadResponse{
		ObjectID:      "aud-789",
		DirectPath:    "/v/t62.7117-24/voice",
		FileSHA256:    []byte{1, 2, 3},
		FileEncSHA256: []byte{4, 5, 6},
		MediaKey:      []byte{7, 8, 9},
	})
	if err != nil {
		t.Fatalf("wrapOutgoingE2EEMedia voice failed: %v", err)
	}
	audContent, ok := wrappedVoice.(*waConsumerApplication.ConsumerApplication_Content_AudioMessage)
	if !ok || audContent.AudioMessage == nil {
		t.Fatalf("expected AudioMessage content, got %T", wrappedVoice)
	}
	if !audContent.AudioMessage.GetPTT() {
		t.Fatal("expected PTT=true on voice note AudioMessage")
	}
	decodedAud, err := audContent.AudioMessage.Decode()
	if err != nil {
		t.Fatalf("AudioMessage.Decode failed: %v", err)
	}
	if decodedAud.GetAncillary().GetSeconds() != 3 || decodedAud.GetIntegral().GetTransport().GetAncillary().GetObjectID() != "aud-789" {
		t.Fatalf("unexpected voice ancillary: %+v / %+v", decodedAud.GetAncillary(), decodedAud.GetIntegral().GetTransport().GetAncillary())
	}

	mp4Path := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(mp4Path, []byte("ftypisom"), 0o600); err != nil {
		t.Fatal(err)
	}
	vidOut, err := readOutgoingMedia(mp4Path)
	if err != nil || !vidOut.isVideo || vidOut.mimeType != "video/mp4" {
		t.Fatalf("unexpected mp4 media: %+v err=%v", vidOut, err)
	}
	wrappedVid, err := wrapOutgoingE2EEMedia(vidOut, whatsmeow.UploadResponse{
		ObjectID:      "vid-456",
		DirectPath:    "/v/t62.7161-24/vid",
		FileSHA256:    []byte{1, 2, 3},
		FileEncSHA256: []byte{4, 5, 6},
		MediaKey:      []byte{7, 8, 9},
	})
	if err != nil {
		t.Fatalf("wrapOutgoingE2EEMedia video failed: %v", err)
	}
	if _, ok := wrappedVid.(*waConsumerApplication.ConsumerApplication_Content_VideoMessage); !ok {
		t.Fatalf("expected VideoMessage content, got %T", wrappedVid)
	}

	// Outgoing E2EE GIFs must wrap in VideoMessage with GifPlayback=true (Meta E2EE spec).
	gifPath := filepath.Join(dir, "anim.gif")
	if err := os.WriteFile(gifPath, []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), 0o600); err != nil {
		t.Fatal(err)
	}
	gifOut, err := readOutgoingMedia(gifPath)
	if err != nil || gifOut.mimeType != "image/gif" {
		t.Fatalf("unexpected gif media: %+v err=%v", gifOut, err)
	}
	wrappedGif, err := wrapOutgoingE2EEMedia(gifOut, whatsmeow.UploadResponse{
		ObjectID:      "gif-123",
		DirectPath:    "/v/t62.7161-24/gif",
		FileSHA256:    []byte{1, 2, 3},
		FileEncSHA256: []byte{4, 5, 6},
		MediaKey:      []byte{7, 8, 9},
	})
	if err != nil {
		t.Fatalf("wrapOutgoingE2EEMedia gif failed: %v", err)
	}
	gifVid, ok := wrappedGif.(*waConsumerApplication.ConsumerApplication_Content_VideoMessage)
	if !ok || gifVid.VideoMessage == nil {
		t.Fatalf("expected GIF to wrap as VideoMessage, got %T", wrappedGif)
	}
	decodedGif, err := gifVid.VideoMessage.Decode()
	if err != nil || decodedGif == nil || !decodedGif.GetAncillary().GetGifPlayback() {
		t.Fatalf("expected decoded GIF VideoTransport with GifPlayback=true, got err=%v anc=%+v", err, decodedGif.GetAncillary())
	}

	for name, wantMime := range map[string]string{
		"report.docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"archive.zip": "application/zip",
		"track.mp3":   "audio/mpeg",
	} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("sample"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := readOutgoingMedia(p)
		if err != nil || got.mimeType != wantMime {
			t.Fatalf("readOutgoingMedia(%s) = %+v err=%v, want mime %s", name, got, err, wantMime)
		}
	}

	exePath := filepath.Join(dir, "installer.exe")
	if err := os.WriteFile(exePath, []byte("MZ"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readOutgoingMedia(exePath); err == nil {
		t.Fatal("expected blocked executable extension error for .exe")
	}

	blockedData := filepath.Join(t.TempDir(), "messenger-data")
	if err := os.MkdirAll(blockedData, 0o700); err != nil {
		t.Fatal(err)
	}
	secretFile := filepath.Join(blockedData, "state.json")
	if err := os.WriteFile(secretFile, []byte(`{"xs":"secret"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !isBlockedOutgoingPath(secretFile, blockedData) {
		t.Fatal("expected direct path inside data dir to be blocked")
	}
	linkPath := filepath.Join(dir, "leak.txt")
	if err := os.Symlink(secretFile, linkPath); err == nil {
		if !isBlockedOutgoingPath(linkPath, blockedData) {
			t.Fatal("expected symlink pointing into data dir to be blocked")
		}
	}
	if !isBlockedOutgoingPath("/etc/passwd", blockedData) {
		t.Fatal("expected /etc/passwd to be blocked")
	}
	if isBlockedOutgoingPath(imgPath, blockedData) {
		t.Fatal("expected regular media outside data dir to be allowed")
	}
}

func TestIncomingTypingAndPresence(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 100
	mgr.contacts[42] = "Bob"
	mgr.threads[42] = &Thread{ID: 42, Name: "Bob", ThreadType: int64(table.ONE_TO_ONE)}

	mgr.ingestTableLocked(&table.LSTable{
		LSDeleteThenInsertContactPresence: []*table.LSDeleteThenInsertContactPresence{{
			ContactId:             42,
			Status:                2,
			LastActiveTimestampMs: 1700000000000,
			ExpirationTimestampMs: time.Now().Unix() + 300,
		}},
		LSUpdateTypingIndicator: []*table.LSUpdateTypingIndicator{{
			ThreadKey: 42,
			SenderId:  42,
			IsTyping:  true,
		}},
	}, false)

	online := mgr.threads[42].Online
	lastActive := mgr.threads[42].LastActiveMs
	evts := append([]Event(nil), mgr.events...)
	mgr.mu.Unlock()

	if !online || lastActive != 1700000000000 {
		t.Fatalf("expected thread 42 online with lastActive=1700000000000, got online=%v lastActive=%d", online, lastActive)
	}
	var gotThreadUpdate, gotTyping bool
	for _, ev := range evts {
		if ev.Type == "thread_update" && ev.ThreadID == 42 && ev.Thread != nil && ev.Thread.Online {
			gotThreadUpdate = true
		}
		if ev.Type == "typing" && ev.ThreadID == 42 && ev.Typing != nil && ev.Typing.IsTyping && ev.Typing.SenderName == "Bob" {
			gotTyping = true
		}
	}
	if !gotThreadUpdate || !gotTyping {
		t.Fatalf("expected thread_update and typing events, got %+v", evts)
	}

	mgr.mu.Lock()
	mgr.ingestTableLocked(&table.LSTable{
		LSDeleteThenInsertContactPresence: []*table.LSDeleteThenInsertContactPresence{{
			ContactId:             42,
			Status:                0,
			LastActiveTimestampMs: 1700000060000,
		}},
	}, false)
	onlineAfter := mgr.threads[42].Online
	lastActiveAfter := mgr.threads[42].LastActiveMs
	mgr.mu.Unlock()
	if onlineAfter || lastActiveAfter != 1700000060000 {
		t.Fatalf("expected thread 42 offline with updated lastActive=1700000060000, got online=%v lastActive=%d", onlineAfter, lastActiveAfter)
	}
}

func TestCommunityMemberNameBackfill(t *testing.T) {
	st := store.New(t.TempDir())
	mgr := NewManager(st, zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.threads[9001] = &Thread{ID: 9001, Name: "BB10 Community", ThreadType: int64(table.COMMUNITY_GROUP)}
	mgr.messages[9001] = []*Message{
		{ID: "m1", ThreadID: 9001, SenderID: 1000123456, SenderName: "1000123456", Text: "hello"},
	}
	mgr.ingestTableLocked(&table.LSTable{
		LSInsertCommunityMember: []*table.LSInsertCommunityMember{{
			CommunityID: 9001,
			ContactID:   1000123456,
			Name:        "Nguyen Van A",
		}},
	}, false)
	gotName := mgr.messages[9001][0].SenderName
	mgr.mu.Unlock()
	if gotName != "Nguyen Van A" {
		t.Fatalf("expected backfilled community sender name, got %q", gotName)
	}
}

func TestIngestCommunityFolderAndSubThreads(t *testing.T) {
	st := store.New(t.TempDir())
	mgr := NewManager(st, zerolog.Nop(), nil)
	mgr.mu.Lock()
	defer mgr.mu.Unlock()
	mgr.loggedIn = true
	mgr.ingestTableLocked(&table.LSTable{
		LSUpsertFolder: []*table.LSUpsertFolder{{
			ThreadKey:               8800,
			ThreadName:              "TE Esports",
			LastActivityTimestampMS: 1700000100000,
		}},
		LSDeleteThenInsertThread: []*table.LSDeleteThenInsertThread{
			{
				ThreadKey:               8801,
				ThreadName:              "hang Ho Lao",
				ThreadType:              table.COMMUNITY_GROUP,
				ParentThreadKey:         8800,
				LastActivityTimestampMs: 1700000200000,
			},
			{
				ThreadKey:               8802,
				ThreadName:              "chui-nhau",
				ThreadType:              table.COMMUNITY_GROUP,
				ParentThreadKey:         8800,
				LastActivityTimestampMs: 1700000300000,
			},
		},
	}, false)
	parent := mgr.threads[8800]
	if parent == nil || parent.Name != "TE Esports" || parent.ThreadType != int64(table.COMMUNITY_FOLDER) {
		t.Fatalf("expected COMMUNITY_FOLDER thread TE Esports, got %+v", parent)
	}
	for _, id := range []int64{8801, 8802} {
		sub := mgr.threads[id]
		if sub == nil || sub.ParentThreadKey != 8800 {
			t.Fatalf("expected sub-thread %d ParentThreadKey=8800, got %+v", id, sub)
		}
	}

	mgr.ingestTableLocked(&table.LSTable{
		LSDeleteThenInsertThread: []*table.LSDeleteThenInsertThread{{
			ThreadKey:               8900,
			ThreadName:              "Folder Community",
			ThreadType:              table.FOLDER,
			LastActivityTimestampMs: 1700000400000,
		}},
	}, false)
	folderThread := mgr.threads[8900]
	if folderThread == nil || folderThread.Name != "Folder Community" || folderThread.ThreadType != int64(table.FOLDER) {
		t.Fatalf("expected table.FOLDER thread to be preserved, got %+v", folderThread)
	}

	mgr.ingestTableLocked(&table.LSTable{
		LSUpdateThreadNullState: []*table.LSUpdateThreadNullState{{
			ThreadKey:                1270509408171622,
			ThreadPictureUrl:         "https://scontent.example.com/v/t1.30497-1/community-avatar.jpg",
			ThreadPictureUrlFallback: "/messaging/lightspeed/media_fallback/?entity_id=1270509408171622",
		}},
	}, false)
	nsThread := mgr.threads[1270509408171622]
	if nsThread == nil || nsThread.ThreadType != int64(table.COMMUNITY_FOLDER) {
		t.Fatalf("expected COMMUNITY_FOLDER thread from LSUpdateThreadNullState, got %+v", nsThread)
	}
	if got := mgr.threadAvatarURL[1270509408171622]; got != "https://scontent.example.com/v/t1.30497-1/community-avatar.jpg" {
		t.Fatalf("expected threadAvatarURL recorded, got %q", got)
	}

	mgr.ingestTableLocked(&table.LSTable{
		LSUpsertFolder: []*table.LSUpsertFolder{{
			ThreadKey:               -2019546202122951,
			ThreadName:              "TE Esports",
			ThreadPictureURL:        "https://example.com/te-esports.jpg",
			LastActivityTimestampMS: 1700000500000,
		}},
		LSDeleteThenInsertThread: []*table.LSDeleteThenInsertThread{{
			ThreadKey:               -1270509408171622,
			ThreadName:              "Negative Folder Thread",
			ThreadType:              table.COMMUNITY_FOLDER,
			LastActivityTimestampMs: 1700000600000,
		}},
	}, false)
	negFolder := mgr.threads[2019546202122951]
	if negFolder == nil || negFolder.Name != "TE Esports" || negFolder.ThreadType != int64(table.COMMUNITY_FOLDER) {
		t.Fatalf("expected negative LSUpsertFolder to normalize to 2019546202122951, got %+v", negFolder)
	}
	negThread := mgr.threads[1270509408171622]
	if negThread == nil || negThread.Name != "Negative Folder Thread" || negThread.ThreadType != int64(table.COMMUNITY_FOLDER) {
		t.Fatalf("expected negative COMMUNITY_FOLDER thread to normalize to 1270509408171622, got %+v", negThread)
	}

	mgr.ingestTableLocked(&table.LSTable{
		LSPopulateCommunityFolderData: []*table.LSPopulateCommunityFolderData{{
			CommunityID:             2019546202122951,
			FolderThreadKey:         -2019546202122951,
			Name:                    "TE Esports Populated",
			Description:             "Community desc",
			MemberCount:             174,
			PictureURL:              "https://example.com/te-real.jpg",
			LastActivityTimestampMs: 1700000700000,
		}},
	}, false)
	pop := mgr.threads[2019546202122951]
	if pop == nil || pop.Name != "TE Esports Populated" || pop.Description != "Community desc" || pop.MemberCount != 174 || pop.ThreadType != int64(table.COMMUNITY_FOLDER) {
		t.Fatalf("expected LSPopulateCommunityFolderData fields applied, got %+v", pop)
	}
	if got := mgr.threadAvatarURL[2019546202122951]; got != "https://example.com/te-real.jpg" {
		t.Fatalf("expected threadAvatarURL updated from LSPopulateCommunityFolderData, got %q", got)
	}

	// Ensure a broadcast channel (type 152) with an existing real avatar is NOT clobbered by grp_mock on empty ThreadPictureUrl update.
	mgr.threads[9146291798827537] = &Thread{
		ID:         9146291798827537,
		Name:       "Broadcast Channel",
		ThreadType: 152,
		AvatarPath: "/tmp/real_channel_avatar.png",
	}
	mgr.threadCustomPic[9146291798827537] = true
	mgr.ingestTableLocked(&table.LSTable{
		LSUpdateOrInsertThread: []*table.LSUpdateOrInsertThread{{
			ThreadKey:  9146291798827537,
			ThreadName: "Broadcast Channel",
			ThreadType: table.ThreadType(152),
		}},
	}, false)
	if !mgr.threadCustomPic[9146291798827537] || mgr.threads[9146291798827537].AvatarPath != "/tmp/real_channel_avatar.png" {
		t.Fatalf("expected broadcast channel real avatar preserved, got custom=%v avatar=%q", mgr.threadCustomPic[9146291798827537], mgr.threads[9146291798827537].AvatarPath)
	}
}

func TestResolveCallerNameAcrossWAThreadMap(t *testing.T) {
	st := store.New(t.TempDir())
	mgr := NewManager(st, zerolog.Nop(), nil)
	mgr.mu.Lock()
	defer mgr.mu.Unlock()

	mgr.waThreadMap[1001] = 2001
	mgr.threads[2001] = &Thread{ID: 2001, Name: "Alice E2EE"}
	if got := mgr.resolveCallerNameLocked(1001); got != "Alice E2EE" {
		t.Fatalf("expected forward mapped thread name %q, got %q", "Alice E2EE", got)
	}

	mgr.waThreadMap[1002] = 2002
	mgr.contacts[1002] = "Bob FB"
	if got := mgr.resolveCallerNameLocked(2002); got != "Bob FB" {
		t.Fatalf("expected reverse mapped contact name %q, got %q", "Bob FB", got)
	}

	mgr.threads[1002] = &Thread{
		ID:           1002,
		Name:         "Bob FB",
		PeerNickname: "Bobby",
		AvatarPath:   "/tmp/bob.png",
	}
	nick, av := mgr.resolveCallerMetaLocked(2002)
	if nick != "Bobby" || av != "/tmp/bob.png" {
		t.Fatalf("expected meta (Bobby, /tmp/bob.png), got (%q, %q)", nick, av)
	}
}

func TestLoginDevicePersistsAcrossLogoutAndSessionCtxStaysAlive(t *testing.T) {
	dir := t.TempDir()
	st := store.New(dir)
	mgr := NewManager(st, zerolog.Nop(), nil)

	devID := uuid.New()
	famID := uuid.New()
	dev := &types.MessengerLoginDevice{
		DeviceID:       devID,
		FamilyDeviceID: famID,
		MachineID:      "mach-stable",
	}
	mgr.saveKnownLoginDevice(dev)
	mgr.mu.Lock()
	mgr.loginDevice = cloneLoginDevice(dev)
	mgr.mu.Unlock()

	if err := mgr.Logout(); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}

	mgr2 := NewManager(store.New(dir), zerolog.Nop(), nil)
	restored := mgr2.loadKnownLoginDevice()
	if restored == nil || restored.DeviceID != devID || restored.MachineID != "mach-stable" {
		t.Fatalf("expected login device to persist across logout, got %+v", restored)
	}

	mgr2.nativeLoginMu.Lock()
	ctx1 := mgr2.ensureNativeLoginCtxLocked()
	ctx2 := mgr2.ensureNativeLoginCtxLocked()
	if ctx1 != ctx2 || ctx1.Err() != nil {
		mgr2.nativeLoginMu.Unlock()
		t.Fatalf("expected reused live session context across calls")
	}
	mgr2.resetNativeLoginLocked()
	mgr2.nativeLoginMu.Unlock()
	if ctx1.Err() == nil {
		t.Fatalf("expected session context to be canceled after resetNativeLoginLocked")
	}
}

func TestCancelNativeLoginKeepsSessionOnStepCancelError(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	cli := messagix.NewClient(
		&cookies.Cookies{Platform: types.MessengerLiteAndroid},
		zerolog.Nop(),
		&messagix.Config{},
	)
	if cli == nil || cli.MessengerLite == nil {
		t.Fatalf("expected MessengerLite client to be initialized")
	}

	mgr.nativeLoginMu.Lock()
	mgr.nativeLoginCli = cli
	mgr.nativeLoginPlat = types.MessengerLiteAndroid
	mgr.nativeLoginMu.Unlock()

	if _, err := mgr.CancelNativeLogin(context.Background()); err == nil {
		t.Fatalf("expected CancelNativeLogin to return error when browser is not initialized")
	}

	mgr.nativeLoginMu.Lock()
	defer mgr.nativeLoginMu.Unlock()
	if mgr.nativeLoginCli != cli {
		t.Fatalf("expected nativeLoginCli to remain active after CancelLoginStep error")
	}
}

func TestCallThreadSnippetPreview(t *testing.T) {
	if got := messageSnippet(&Message{Kind: "call", CallType: "video", CallMissed: true}); got == "" {
		t.Fatalf("expected non-empty snippet for missed video call without Text")
	}

	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.threads[777] = &Thread{
		ID:             777,
		Name:           "Alice",
		Snippet:        "",
		LastActivityMs: 2000,
	}
	mgr.upsertMessageLocked(&Message{
		ID:          "call-1",
		ThreadID:    777,
		Kind:        "call",
		CallType:    "audio",
		CallMissed:  true,
		TimestampMs: 1995,
	}, true)
	var sawThreadUpdate bool
	for _, ev := range mgr.events {
		if ev.Type == "thread_update" && ev.ThreadID == 777 && ev.Thread != nil && ev.Thread.Snippet != "" {
			sawThreadUpdate = true
		}
	}
	mgr.ingestTableLocked(&table.LSTable{
		LSUpdateThreadSnippet: []*table.LSUpdateThreadSnippet{
			{ThreadKey: 777, Snippet: ""},
		},
	}, false)
	threads := mgr.sortedThreadsLocked()
	mgr.mu.Unlock()

	if !sawThreadUpdate {
		t.Fatalf("expected thread_update event when call message populates empty thread snippet")
	}
	if len(threads) != 1 || threads[0].Snippet == "" {
		t.Fatalf("expected non-empty call snippet in Threads(), got %+v", threads)
	}
}

func TestSnippetBackfillEligibility(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.threads[1] = &Thread{ID: 1, Name: "HasSnippet", Snippet: "hello", LastActivityMs: 300}
	mgr.threads[2] = &Thread{ID: 2, Name: "EmptyPlain", Snippet: "", LastActivityMs: 200}
	mgr.threads[3] = &Thread{ID: 3, Name: "EmptyEnc", Snippet: "", Encrypted: true, LastActivityMs: 100}

	first := mgr.collectSnippetBackfillTargetsLocked(20)
	if len(first) != 1 || first[0].ID != 2 {
		mgr.mu.Unlock()
		t.Fatalf("expected only plain empty thread 2 while historyDevice is nil, got %+v", first)
	}
	if mgr.snippetBackfillTried[3] {
		mgr.mu.Unlock()
		t.Fatalf("expected encrypted thread 3 not to be marked tried before historyDevice is enrolled")
	}

	// Once historyDevice is enrolled, encrypted thread 3 becomes eligible while 1 and 2 are skipped.
	mgr.historyDevice = &securehistory.Device{ID: "hist-dev-1"}
	second := mgr.collectSnippetBackfillTargetsLocked(20)
	mgr.mu.Unlock()
	if len(second) != 1 || second[0].ID != 3 {
		t.Fatalf("expected only encrypted thread 3 after historyDevice enrollment, got %+v", second)
	}
}

func TestIsRetryableE2EESendErr(t *testing.T) {
	liveCtx := context.Background()
	if !isRetryableE2EESendErr(liveCtx, whatsmeow.ErrMessageTimedOut) {
		t.Fatal("expected ErrMessageTimedOut to be retryable")
	}
	if !isRetryableE2EESendErr(liveCtx, whatsmeow.ErrNotConnected) {
		t.Fatal("expected ErrNotConnected to be retryable")
	}
	if !isRetryableE2EESendErr(liveCtx, whatsmeow.ErrIQTimedOut) {
		t.Fatal("expected ErrIQTimedOut to be retryable")
	}
	if !isRetryableE2EESendErr(liveCtx, context.DeadlineExceeded) {
		t.Fatal("expected attempt DeadlineExceeded with live parent ctx to be retryable")
	}
	if !isRetryableE2EESendErr(liveCtx, errors.New("failed to send message node: websocket not connected")) {
		t.Fatal("expected websocket not connected error to be retryable")
	}
	if !isRetryableE2EESendErr(liveCtx, errors.New("write tcp: broken pipe")) {
		t.Fatal("expected broken pipe error to be retryable")
	}

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if isRetryableE2EESendErr(canceledCtx, context.DeadlineExceeded) {
		t.Fatal("expected DeadlineExceeded with canceled parent ctx NOT to be retryable")
	}
	if isRetryableE2EESendErr(liveCtx, whatsmeow.ErrNotLoggedIn) {
		t.Fatal("expected ErrNotLoggedIn NOT to be retryable")
	}
	if isRetryableE2EESendErr(liveCtx, errors.New("other error")) {
		t.Fatal("expected generic error NOT to be retryable")
	}
}

func TestFBCallEventUpgradesActiveCallToVideo(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.activeCall = &activeCallState{
		info: CallEvent{
			State:          "ringing",
			Direction:      "incoming",
			CallType:       "voice",
			CallerID:       "61597081772970",
			ConferenceName: "ROOM:123",
			ServerInfoData: "SRV-INFO-1",
		},
	}
	mgr.mu.Unlock()

	mgr.handleWAEvent(&events.FBCallEvent{
		EventType:      "started",
		CallType:       "video",
		ServerInfoData: "SRV-INFO-1",
	})

	mgr.mu.RLock()
	gotType := mgr.activeCall.info.CallType
	var evts []Event
	for _, e := range mgr.events {
		if e.Type == "call" && e.Call != nil {
			evts = append(evts, e)
		}
	}
	mgr.mu.RUnlock()

	if gotType != "video" {
		t.Fatalf("expected activeCall CallType to upgrade to video, got %q", gotType)
	}
	if len(evts) != 1 || evts[0].Call.CallType != "video" || evts[0].Call.ConferenceName != "ROOM:123" {
		t.Fatalf("expected single video call event, got %+v", evts)
	}
}

func TestFormatPINRestoreError(t *testing.T) {
	if err := formatPINRestoreError("verify PIN", httpclient.ErrCheckpointRequired); err == nil || !strings.Contains(err.Error(), "security check") {
		t.Fatalf("expected security check message for ErrCheckpointRequired, got %v", err)
	}
	if err := formatPINRestoreError("fetch backup info", httpclient.ErrRateLimited); err == nil || !strings.Contains(err.Error(), "Too many requests") {
		t.Fatalf("expected rate limit message for ErrRateLimited, got %v", err)
	}

	three := 3
	if err := formatPINRestoreError("verify PIN", &securehistory.RecoveryError{Code: "WRONG_PIN", AttemptsRemaining: &three}); err == nil || !strings.Contains(err.Error(), "3 attempts remaining") {
		t.Fatalf("expected attempts remaining message, got %v", err)
	}

	zero := 0
	if err := formatPINRestoreError("verify PIN", &securehistory.RecoveryError{Code: "LOCKED", AttemptsRemaining: &zero}); err == nil || !strings.Contains(err.Error(), "0 attempts remaining") {
		t.Fatalf("expected locked PIN message, got %v", err)
	}

	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.pinRestoreMu.Lock()
	mgr.pinRestoreInFlight = true
	mgr.pinRestoreMu.Unlock()
	err := mgr.RestoreHistoryPIN(context.Background(), "123456")
	if !errors.Is(err, ErrBadInput) || !strings.Contains(err.Error(), "already in progress") {
		t.Fatalf("expected already in progress ErrBadInput, got %v", err)
	}
}

func TestStatusIncludesEmailAndAvatarPath(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 424242
	mgr.userName = "Test User"
	mgr.userEmail = "tester@example.com"
	mgr.userAvatarPath = "/tmp/self_avatar.png"
	mgr.mu.Unlock()

	st := mgr.Status()
	if st.UserID != "424242" || st.Name != "Test User" || st.Email != "tester@example.com" || st.AvatarPath != "/tmp/self_avatar.png" {
		t.Fatalf("unexpected Status fields: %+v", st)
	}

	if err := mgr.persistStateFull(map[string]string{"c_user": "424242"}, types.Facebook, nil, nil, 424242, "Test User", nil); err != nil {
		t.Fatalf("persistStateFull failed: %v", err)
	}
	loaded, err := mgr.store.Load()
	if err != nil || loaded == nil || loaded.UserEmail != "tester@example.com" {
		t.Fatalf("expected persisted UserEmail tester@example.com, got %+v err=%v", loaded, err)
	}
}

func TestCompletedCallEnrichesCallMessageDuration(t *testing.T) {
	now := time.Now()

	// Case 1: call ends first, then call log message arrives without duration.
	mgr1 := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr1.mu.Lock()
	mgr1.recordCompletedCallLocked(&activeCallState{
		threadID:    555,
		connectedAt: now.Add(-65 * time.Second),
		info:        CallEvent{CallType: "video", CallerID: "555"},
	})
	mgr1.mu.Unlock()

	mgr1.ingestWACallEvent(&events.FBCallEvent{
		ID:        "evt-dur-1",
		Chat:      waTypes.JID{User: "555", Server: waTypes.MessengerServer},
		Actor:     waTypes.JID{User: "555", Server: waTypes.MessengerServer},
		CallType:  "video",
		EventType: "ended",
		Duration:  0,
		Timestamp: now,
	})
	mgr1.mu.RLock()
	msgs1 := mgr1.messages[555]
	th1 := mgr1.threads[555]
	mgr1.mu.RUnlock()
	if len(msgs1) != 1 || !hasCallDuration(msgs1[0].Text) || !strings.HasPrefix(msgs1[0].Text, "Video call (1:0") {
		t.Fatalf("expected enriched video call duration, got msgs=%+v", msgs1)
	}
	if th1 == nil || th1.Snippet != msgs1[0].Text {
		t.Fatalf("expected thread snippet %q to match message text, got %+v", msgs1[0].Text, th1)
	}

	// Case 2: call log message without duration arrives first, then Hangup/Dismiss records call duration.
	mgr2 := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr2.ingestWACallEvent(&events.FBCallEvent{
		ID:        "evt-dur-2",
		Chat:      waTypes.JID{User: "777", Server: waTypes.MessengerServer},
		Actor:     waTypes.JID{User: "777", Server: waTypes.MessengerServer},
		CallType:  "audio",
		EventType: "ended",
		Duration:  0,
		Timestamp: now,
	})
	mgr2.mu.Lock()
	mgr2.recordCompletedCallLocked(&activeCallState{
		threadID:    777,
		connectedAt: now.Add(-12 * time.Second),
		info:        CallEvent{CallType: "voice", CallerID: "777"},
	})
	msgs2 := mgr2.messages[777]
	th2 := mgr2.threads[777]
	var emitted []*Message
	for _, ev := range mgr2.events {
		if ev.Type == "message" && ev.Message != nil {
			emitted = append(emitted, ev.Message)
		}
	}
	mgr2.mu.Unlock()
	if len(msgs2) != 1 || !strings.HasPrefix(msgs2[0].Text, "Voice call (0:1") {
		t.Fatalf("expected retroactively enriched voice call duration, got %+v", msgs2)
	}
	if th2 == nil || th2.Snippet != msgs2[0].Text {
		t.Fatalf("expected thread snippet %q, got %+v", msgs2[0].Text, th2)
	}
	if len(emitted) < 2 || emitted[len(emitted)-1].Text != msgs2[0].Text {
		t.Fatalf("expected updated message event with duration, got %+v", emitted)
	}
}

func TestMissedCallWithDurationStaysMissedAndLocalDurationWins(t *testing.T) {
	now := time.Now()

	// 1. Missed video call with ringing duration must stay missed without seconds.
	mgrMissed := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgrMissed.ingestWACallEvent(&events.FBCallEvent{
		ID:        "evt-miss-vid",
		Chat:      waTypes.JID{User: "888", Server: waTypes.MessengerServer},
		Actor:     waTypes.JID{User: "888", Server: waTypes.MessengerServer},
		CallType:  "video",
		EventType: "missed",
		Duration:  14 * time.Second,
		Timestamp: now,
	})
	mgrMissed.ingestWACallEvent(&events.FBCallEvent{
		ID:        "evt-cancel-aud",
		Chat:      waTypes.JID{User: "889", Server: waTypes.MessengerServer},
		Actor:     waTypes.JID{User: "889", Server: waTypes.MessengerServer},
		CallType:  "audio",
		EventType: "canceled",
		Duration:  9 * time.Second,
		Timestamp: now,
	})
	mgrMissed.mu.RLock()
	mv := mgrMissed.messages[888]
	mc := mgrMissed.messages[889]
	mgrMissed.mu.RUnlock()
	if len(mv) != 1 || !mv[0].CallMissed || mv[0].Text != "Missed video call" {
		t.Fatalf("expected Missed video call without duration, got %+v", mv)
	}
	if len(mc) != 1 || !mc[0].CallMissed || mc[0].Text != "Missed voice call" {
		t.Fatalf("expected Missed voice call without duration, got %+v", mc)
	}

	// 2a. Local duration recorded first overrides inflated server duration (37s -> ~22s).
	mgr1 := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr1.mu.Lock()
	mgr1.recordCompletedCallLocked(&activeCallState{
		threadID:    901,
		connectedAt: now.Add(-22 * time.Second),
		info:        CallEvent{CallType: "video", CallerID: "901"},
	})
	mgr1.mu.Unlock()
	mgr1.ingestWACallEvent(&events.FBCallEvent{
		ID:        "evt-vid-override-1",
		Chat:      waTypes.JID{User: "901", Server: waTypes.MessengerServer},
		Actor:     waTypes.JID{User: "901", Server: waTypes.MessengerServer},
		CallType:  "video",
		EventType: "ended",
		Duration:  37 * time.Second,
		Timestamp: now,
	})
	mgr1.mu.RLock()
	m1 := mgr1.messages[901]
	th1 := mgr1.threads[901]
	mgr1.mu.RUnlock()
	if len(m1) != 1 || !strings.HasPrefix(m1[0].Text, "Video call (0:2") {
		t.Fatalf("expected local video call duration (~0:22) to override 0:37, got %+v", m1)
	}
	if th1 == nil || th1.Snippet != m1[0].Text {
		t.Fatalf("expected thread snippet %q to match message text, got %+v", m1[0].Text, th1)
	}

	// 2b. Inflated server duration arrives first, local end retroactively overrides it.
	mgr2 := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr2.ingestWACallEvent(&events.FBCallEvent{
		ID:        "evt-vid-override-2",
		Chat:      waTypes.JID{User: "902", Server: waTypes.MessengerServer},
		Actor:     waTypes.JID{User: "902", Server: waTypes.MessengerServer},
		CallType:  "video",
		EventType: "ended",
		Duration:  37 * time.Second,
		Timestamp: now,
	})
	mgr2.mu.Lock()
	mgr2.recordCompletedCallLocked(&activeCallState{
		threadID:    902,
		connectedAt: now.Add(-22 * time.Second),
		info:        CallEvent{CallType: "video", CallerID: "902"},
	})
	m2 := mgr2.messages[902]
	th2 := mgr2.threads[902]
	mgr2.mu.Unlock()
	if len(m2) != 1 || !strings.HasPrefix(m2[0].Text, "Video call (0:2") {
		t.Fatalf("expected retroactive local duration (~0:22) to override 0:37, got %+v", m2)
	}
	if th2 == nil || th2.Snippet != m2[0].Text {
		t.Fatalf("expected thread snippet %q to match message text, got %+v", m2[0].Text, th2)
	}
}

func TestLightspeedPollCreateAndSnapshotUpdate(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	const threadID int64 = 9001
	const pollID int64 = 778899

	createTbl := &table.LSTable{
		LSInsertMessage: []*table.LSInsertMessage{
			{
				ThreadKey:   threadID,
				TimestampMs: 1700000001000,
				MessageId:   "mid.$poll-create-1",
				SenderId:    42,
				Text:        "",
			},
		},
		LSAddPollForThread: []*table.LSAddPollForThread{
			{
				PollID:                       pollID,
				ThreadKey:                    threadID,
				LastUpdateMessageID:          "mid.$poll-create-1",
				LastUpdateMessageTimestampMS: 1700000001000,
				LastUpdateMessageEventType:   table.PollEventCreate,
			},
		},
		LSInsertAttachmentCta: []*table.LSInsertAttachmentCta{
			{
				CtaId:          1,
				AttachmentFbid: "778899",
				ThreadKey:      threadID,
				MessageId:      "mid.$poll-create-1",
				Type_:          "xma_poll_details",
			},
		},
		LSInsertXmaAttachment: []*table.LSInsertXmaAttachment{
			{
				ThreadKey:                threadID,
				MessageId:                "mid.$poll-create-1",
				AttachmentFbid:           "778899",
				ListItemsDescriptionText: "Review session time?",
				ListItemId1:              101,
				ListItemTitleText1:       "1:30 PM",
				ListItemId2:              102,
				ListItemTitleText2:       "3:00 PM",
			},
		},
	}

	mgr.mu.Lock()
	mgr.ingestTableLocked(createTbl, false)
	msgs := mgr.messages[threadID]
	var createdText, linkTitle string
	if len(msgs) == 1 {
		createdText = msgs[0].Text
		linkTitle = msgs[0].LinkTitle
	}
	mgr.mu.Unlock()

	wantCreated := "[Poll] Review session time?\n• 1:30 PM\n• 3:00 PM"
	if createdText != wantCreated || linkTitle != "" {
		t.Fatalf("unexpected initial poll message: text=%q want=%q linkTitle=%q", createdText, wantCreated, linkTitle)
	}

	snapTbl := &table.LSTable{
		LSHandlePlaceholderPollData: []*table.LSHandlePlaceholderPollData{
			{PollID: pollID},
		},
		LSAddPollOption: []*table.LSAddPollOption{
			{OptionID: 101, PollID: pollID, OptionText: "1:30 PM", SortKeyCreationTimestamp: 1},
			{OptionID: 102, PollID: pollID, OptionText: "3:00 PM", SortKeyCreationTimestamp: 2},
		},
		LSAddPollVote: []*table.LSAddPollVote{
			{OptionID: 101, PollID: pollID, ContactID: 11, TimestampMS: 1700000002000},
			{OptionID: 101, PollID: pollID, ContactID: 12, TimestampMS: 1700000003000},
		},
	}

	mgr.mu.Lock()
	mgr.ingestTableLocked(snapTbl, false)
	updatedMsgs := mgr.messages[threadID]
	var updatedText string
	var updatedKind string
	var updatedPollID int64
	var updatedOptCount int
	var updatedVotes0 int
	if len(updatedMsgs) == 1 {
		updatedText = updatedMsgs[0].Text
		updatedKind = updatedMsgs[0].Kind
		updatedPollID = updatedMsgs[0].PollID
		updatedOptCount = len(updatedMsgs[0].PollOptions)
		if updatedOptCount > 0 {
			updatedVotes0 = updatedMsgs[0].PollOptions[0].Votes
		}
	}
	mgr.mu.Unlock()

	wantUpdated := "[Poll] Review session time?\n• 1:30 PM (2)\n• 3:00 PM"
	if updatedText != wantUpdated || updatedKind != "poll" || updatedPollID != pollID || updatedOptCount != 2 || updatedVotes0 != 2 {
		t.Fatalf("unexpected poll snapshot message: text=%q want=%q kind=%q pollID=%d opts=%d votes0=%d", updatedText, wantUpdated, updatedKind, updatedPollID, updatedOptCount, updatedVotes0)
	}
}

func TestLightspeedPollApplyAdminMessageCTAV2(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	const threadID int64 = 8228379180616699

	// Case 1: paired with LSInsertMessage (like live log when View poll CTA arrives together).
	pairedTbl := &table.LSTable{
		LSInsertMessage: []*table.LSInsertMessage{
			{
				ThreadKey:   threadID,
				TimestampMs: 1796711283556,
				MessageId:   "mid.$poll-paired",
				SenderId:    55,
				Text:        "",
			},
		},
		LSApplyAdminMessageCTAV2: []*table.LSApplyAdminMessageCTAV2{
			{
				ThreadKey:   threadID,
				TimestampMS: 1796711283556,
				MessageID:   "mid.$poll-paired",
				Title:       "View poll",
				Type:        "admin_msg_poll_details",
				PollID:      1681318373692305,
				Question:    "Ôn thi BCHD ngày 9/12",
			},
		},
	}

	mgr.mu.Lock()
	mgr.ingestTableLocked(pairedTbl, false)
	// Case 2: standalone CTA without LSInsertMessage.
	standaloneTbl := &table.LSTable{
		LSApplyAdminMessageCTAV2: []*table.LSApplyAdminMessageCTAV2{
			{
				ThreadKey:   threadID,
				TimestampMS: 1796711290000,
				MessageID:   "mid.$poll-standalone",
				Title:       "View poll",
				Type:        "admin_msg_poll_details",
				PollID:      1681318373699999,
				Question:    "Chọn lịch học bù",
			},
		},
	}
	mgr.ingestTableLocked(standaloneTbl, false)
	msgs := mgr.messages[threadID]
	mgr.mu.Unlock()

	if len(msgs) != 2 {
		t.Fatalf("expected 2 poll messages from admin CTAs, got %d (%+v)", len(msgs), msgs)
	}
	if msgs[0].Text != "[Poll] Ôn thi BCHD ngày 9/12" {
		t.Fatalf("unexpected paired admin poll text: %q", msgs[0].Text)
	}
	if msgs[1].Text != "[Poll] Chọn lịch học bù" {
		t.Fatalf("unexpected standalone admin poll text: %q", msgs[1].Text)
	}
}

func TestE2EEPollCreationMessageIncludesOptions(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	pollEvt := &events.FBMessage{
		Message: &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content{
						Content: &waConsumerApplication.ConsumerApplication_Content_PollCreationMessage{
							PollCreationMessage: &waConsumerApplication.ConsumerApplication_PollCreationMessage{
								Name: proto.String("Lunch spot?"),
								Options: []*waConsumerApplication.ConsumerApplication_Option{
									{OptionName: proto.String("Pho")},
									{OptionName: proto.String("Bun cha")},
								},
							},
						},
					},
				},
			},
		},
	}

	res := mgr.extractWAContent(t.Context(), nil, nil, pollEvt, nil, "m-e2ee-poll-1")
	want := "[Poll] Lunch spot?\n• Pho\n• Bun cha"
	if res.text != want {
		t.Fatalf("expected E2EE poll text %q, got %q", want, res.text)
	}
}

func TestPollFetchDeferredUntilConnected(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	const threadID int64 = 8228379180616699
	const pollID int64 = 1681318373692305

	tbl := &table.LSTable{
		LSApplyAdminMessageCTAV2: []*table.LSApplyAdminMessageCTAV2{
			{
				ThreadKey:   threadID,
				TimestampMS: 1796711283556,
				MessageID:   "mid.$poll-deferred",
				Title:       "View poll",
				Type:        "admin_msg_poll_details",
				PollID:      pollID,
				Question:    "Ôn thi BCHD",
			},
		},
	}

	mgr.mu.Lock()
	mgr.ingestTableLocked(tbl, true)
	triedWhileDisconnected := mgr.pollFetchTried[pollID]
	ps := mgr.polls[pollID]
	mgr.mu.Unlock()

	if triedWhileDisconnected {
		t.Fatalf("expected pollFetchTried[%d] to remain false while disconnected", pollID)
	}
	if ps == nil || ps.Complete {
		t.Fatalf("expected incomplete pollState tracked for retry, got %+v", ps)
	}
}

func TestPollAdminUpdateMarkedSystem(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	const threadID int64 = 8228379180616699

	tbl := &table.LSTable{
		LSInsertMessage: []*table.LSInsertMessage{
			{
				ThreadKey:   threadID,
				TimestampMs: 1796711283556,
				MessageId:   "mid.$poll-vote-admin",
				SenderId:    55,
				Text:        `Chi voted for "15h-16r" in the poll.`,
			},
		},
	}

	mgr.mu.Lock()
	mgr.ingestTableLocked(tbl, false)
	msgs := mgr.messages[threadID]
	mgr.mu.Unlock()

	if len(msgs) != 1 || msgs[0].Kind != "system" {
		t.Fatalf("expected poll vote admin message to have kind=\"system\", got %+v", msgs)
	}
}

func TestLSEditMessageAndSearchContacts(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 1
	mgr.contacts[100] = "Nguyen Minh"
	mgr.contacts[200] = "Tran Anh"
	mgr.threads[100] = &Thread{ID: 100, Name: "Nguyen Minh", ThreadType: int64(table.ONE_TO_ONE)}
	mgr.upsertMessageLocked(&Message{
		ID:          "mid.$edit-1",
		ThreadID:    100,
		SenderID:    1,
		Text:        "original text",
		TimestampMs: 1700000000000,
		IsSelf:      true,
	}, false)
	mgr.ingestTableLocked(&table.LSTable{
		LSEditMessage: []*table.LSEditMessage{
			{MessageID: "mid.$edit-1", Text: "updated text", EditCount: 1},
		},
	}, false)
	gotText := mgr.messages[100][0].Text
	mgr.mu.Unlock()

	if gotText != "updated text" {
		t.Fatalf("expected LSEditMessage to update text to %q, got %q", "updated text", gotText)
	}
	res, err := mgr.SearchContacts(t.Context(), "minh")
	if err != nil {
		t.Fatalf("SearchContacts failed: %v", err)
	}
	if len(res) != 1 || res[0].ID != 100 || res[0].Name != "Nguyen Minh" {
		t.Fatalf("unexpected SearchContacts result: %+v", res)
	}
}

func TestSearchContactsDiacriticsAndNo60Cutoff(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 1
	mgr.contacts[101] = "Nguyễn Minh Tuấn"
	mgr.contacts[102] = "Đỗ Lan"
	for i := 0; i < 80; i++ {
		id := int64(1000 + i)
		mgr.contacts[id] = fmt.Sprintf("User %03d", i)
	}
	mgr.threads[102] = &Thread{ID: 102, Name: "Đỗ Lan", ThreadType: int64(table.ONE_TO_ONE), LastActivityMs: 1700000001000, Online: true}
	mgr.mu.Unlock()

	res, err := mgr.SearchContacts(t.Context(), "nguyen tuan")
	if err != nil {
		t.Fatalf("SearchContacts(nguyen tuan) failed: %v", err)
	}
	if len(res) != 1 || res[0].ID != 101 {
		t.Fatalf("expected Nguyễn Minh Tuấn (101), got %+v", res)
	}

	res2, err := mgr.SearchContacts(t.Context(), "do")
	if err != nil {
		t.Fatalf("SearchContacts(do) failed: %v", err)
	}
	if len(res2) != 1 || res2[0].ID != 102 || !res2[0].Online || res2[0].Section != "suggested" {
		t.Fatalf("expected Đỗ Lan (102) online suggested, got %+v", res2)
	}

	allRes, err := mgr.SearchContacts(t.Context(), "")
	if err != nil {
		t.Fatalf("SearchContacts('') failed: %v", err)
	}
	if len(allRes) <= 60 {
		t.Fatalf("expected >60 contacts without old cutoff, got %d", len(allRes))
	}
	if allRes[0].ID != 102 || allRes[0].Section != "suggested" {
		t.Fatalf("expected online thread 102 first in suggested, got %+v", allRes[0])
	}
}

func TestMetaAIThreadAndMarkdownClean(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.mu.Unlock()

	msgs, _, err := mgr.Messages(t.Context(), MetaAIMessengerID)
	if err != nil {
		t.Fatalf("expected Meta AI thread to open cleanly, got err=%v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("expected 0 initial messages, got %d", len(msgs))
	}

	rawMD := "### Summary\n**Key point**\n- First item\n* Second item"
	wantClean := "Summary\nKey point\n• First item\n• Second item"
	mgr.mu.Lock()
	mgr.ingestTableLocked(&table.LSTable{
		LSInsertMessage: []*table.LSInsertMessage{
			{
				ThreadKey:   MetaAIMessengerID,
				TimestampMs: 1700000005000,
				MessageId:   "mid.$ai-1",
				SenderId:    MetaAIMessengerID,
				Text:        rawMD,
			},
			{
				ThreadKey:   MetaAIMessengerID,
				TimestampMs: 1700000006000,
				MessageId:   "mid.$ai-2",
				SenderId:    MetaAIMessengerID,
				Text:        "",
			},
			{
				ThreadKey:   MetaAIMessengerID,
				TimestampMs: 1700000007000,
				MessageId:   "mid.$ai-3",
				SenderId:    MetaAIMessengerID,
				Text:        "",
			},
			{
				ThreadKey:   MetaAIMessengerID,
				TimestampMs: 1700000008000,
				MessageId:   "mid.$ai-4",
				SenderId:    MetaAIMessengerID,
				Text:        "",
			},
			{
				ThreadKey:   MetaAIMessengerID,
				TimestampMs: 1700000009000,
				MessageId:   "mid.$ai-5",
				SenderId:    MetaAIMessengerID,
				Text:        "",
			},
		},
		LSInsertXmaAttachment: []*table.LSInsertXmaAttachment{
			{
				ThreadKey:          MetaAIMessengerID,
				MessageId:          "mid.$ai-2",
				PreviewUrlLarge:    "https://example.com/generated.jpg",
				PreviewUrlMimeType: "image/jpeg",
				BodyText:           "**Generated cat**",
				Cta1Title:          "Make it watercolor",
				Cta2Title:          "Add sunglasses",
			},
			{
				ThreadKey:    MetaAIMessengerID,
				MessageId:    "mid.$ai-3",
				TitleText:    "Hello! Fresh start.",
				XmaDataclass: `{"layout_type":"SINGLE","content_type":3040,"content":{"custom_template_data":{"unified_response":{"sections":[{"view_model":{"primitive":{"title":"Thinking","is_in_progress":true,"__typename":"GenAIBotProgressStatusPrimitive"}}},{"view_model":{"primitive":{"text":"**Hello!** Fresh start.","__typename":"GenAIMarkdownTextUXPrimitive"}}}]}}}}`,
			},
			{
				ThreadKey:    MetaAIMessengerID,
				MessageId:    "mid.$ai-4",
				XmaDataclass: `{"content":{"custom_template_data":{"unified_response":{"sections":[{"view_model":{"primitive":{"title":"Thinking","__typename":"GenAIBotProgressStatusPrimitive"}}}]}}}}`,
			},
			{
				ThreadKey: MetaAIMessengerID,
				MessageId: "mid.$ai-5",
				TitleText: "Fallback **TitleText** reply",
			},
		},
	}, false)
	got := mgr.messages[MetaAIMessengerID][0].Text
	gotImgMsg := mgr.messages[MetaAIMessengerID][1]
	gotRichMsg := mgr.messages[MetaAIMessengerID][2]
	gotThinkingMsg := mgr.messages[MetaAIMessengerID][3]
	gotTitleMsg := mgr.messages[MetaAIMessengerID][4]
	mgr.mu.Unlock()
	if got != wantClean {
		t.Fatalf("expected cleaned Meta AI markdown %q, got %q", wantClean, got)
	}
	if gotImgMsg.Text != "Generated cat" || len(gotImgMsg.Suggestions) != 2 || gotImgMsg.Suggestions[0] != "Make it watercolor" {
		t.Fatalf("expected Meta AI XMA body + suggestions, got %+v", gotImgMsg)
	}
	if gotRichMsg.Text != "Hello! Fresh start." || gotRichMsg.LinkTitle != "" {
		t.Fatalf("expected Meta AI XmaDataclass rich text without link_title duplication, got %+v", gotRichMsg)
	}
	if gotThinkingMsg.Text != "[attachment]" {
		t.Fatalf("expected Thinking-only XmaDataclass not to leak into Text, got %+v", gotThinkingMsg)
	}
	if gotTitleMsg.Text != "Fallback TitleText reply" || gotTitleMsg.LinkTitle != "" {
		t.Fatalf("expected Meta AI XMA TitleText without ActionUrl to become Text, got %+v", gotTitleMsg)
	}

	// Verify loadCacheIntoMemory repairs legacy cached Meta AI replies stored in LinkTitle.
	stCache := store.New(t.TempDir())
	if err := stCache.SaveCache(&persistedCache{
		Messages: map[int64][]*Message{
			MetaAIMessengerID: {
				{
					ID:        "mid.$ai-legacy",
					ThreadID:  MetaAIMessengerID,
					SenderID:  MetaAIMessengerID,
					Text:      "",
					LinkTitle: "**Legacy** AI reply",
				},
			},
		},
	}); err != nil {
		t.Fatalf("SaveCache failed: %v", err)
	}
	mgr2 := NewManager(stCache, zerolog.Nop(), nil)
	mgr2.loadCacheIntoMemory()
	mgr2.mu.RLock()
	repaired := mgr2.messages[MetaAIMessengerID]
	mgr2.mu.RUnlock()
	if len(repaired) != 1 || repaired[0].Text != "Legacy AI reply" || repaired[0].LinkTitle != "" {
		t.Fatalf("expected repaired cached Meta AI message, got %+v", repaired)
	}

	contacts, err := mgr.SearchContacts(t.Context(), "meta")
	if err != nil {
		t.Fatalf("SearchContacts(meta) failed: %v", err)
	}
	if len(contacts) == 0 || contacts[0].ID != MetaAIMessengerID {
		t.Fatalf("expected Meta AI in search contacts, got %+v", contacts)
	}
}

func TestE2EEEditMessageAndCachedUpdate(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	t.Cleanup(func() {
		time.Sleep(15 * time.Millisecond)
		mgr.persistMu.Lock()
		mgr.persistMu.Unlock()
	})
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 1
	mgr.threads[200] = &Thread{ID: 200, Name: "E2EE Chat", ThreadType: int64(table.ENCRYPTED_OVER_WA_ONE_TO_ONE)}
	mgr.upsertMessageLocked(&Message{
		ID:          "wa-msg-1",
		ThreadID:    200,
		SenderID:    1,
		Text:        "draft before edit",
		TimestampMs: 1700000010000,
		IsSelf:      true,
	}, false)
	mgr.mu.Unlock()

	mgr.ingestWAMessage(&events.FBMessage{
		Info: waTypes.MessageInfo{
			MessageSource: waTypes.MessageSource{
				Chat:     waTypes.JID{User: "200", Server: waTypes.MessengerServer},
				Sender:   waTypes.JID{User: "1", Server: waTypes.MessengerServer},
				IsFromMe: true,
			},
			ID:        "edit-evt-1",
			Timestamp: time.UnixMilli(1700000015000),
		},
		Message: &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content{
						Content: &waConsumerApplication.ConsumerApplication_Content_EditMessage{
							EditMessage: &waConsumerApplication.ConsumerApplication_EditMessage{
								Key: &waCommon.MessageKey{
									ID: proto.String("wa-msg-1"),
								},
								Message: &waCommon.MessageText{
									Text: proto.String("edited on laptop"),
								},
							},
						},
					},
				},
			},
		},
	})

	mgr.mu.Lock()
	gotLive := mgr.messages[200][0].Text
	gotSnippet := mgr.threads[200].Snippet
	// A newer archive edit carries the timestamp of its edit record.
	mgr.upsertMessageLocked(&Message{
		ID:          "wa-msg-1",
		ThreadID:    200,
		SenderID:    1,
		Text:        "edited on laptop v2",
		EditedAtMs:  1700000016000,
		TimestampMs: 1700000010000,
		IsSelf:      true,
	}, false)
	gotResync := mgr.messages[200][0].Text
	mgr.upsertMessageLocked(&Message{
		ID:          "wa-msg-1",
		ThreadID:    200,
		SenderID:    1,
		Text:        "[E2EE image]",
		TimestampMs: 1700000010000,
		IsSelf:      true,
	}, false)
	gotPlaceholderGuard := mgr.messages[200][0].Text
	mgr.mu.Unlock()

	if gotLive != "edited on laptop" {
		t.Fatalf("expected live E2EE edit to update text to %q, got %q", "edited on laptop", gotLive)
	}
	if gotSnippet != "edited on laptop" {
		t.Fatalf("expected thread snippet updated to %q, got %q", "edited on laptop", gotSnippet)
	}
	if gotResync != "edited on laptop v2" {
		t.Fatalf("expected cached re-sync to update text to %q, got %q", "edited on laptop v2", gotResync)
	}
	if gotPlaceholderGuard != "edited on laptop v2" {
		t.Fatalf("expected placeholder not to overwrite edited text, got %q", gotPlaceholderGuard)
	}
}

func TestReadOutgoingMediaEncodedLocalURI(t *testing.T) {
	name := filepath.Join(t.TempDir(), "Tệp 50% báo cáo.txt")
	if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: name}).String()
	if _, err := readOutgoingMedia(uri); err != nil {
		t.Fatal(err)
	}
}

func TestMarkReadSkipsEmptyPlaceholderThread(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.mu.Unlock()

	if _, _, err := mgr.Messages(t.Context(), MetaAIMessengerID); err != nil {
		t.Fatalf("expected Meta AI placeholder thread to open cleanly, got err=%v", err)
	}
	mgr.mu.Lock()
	mgr.connected = true
	mgr.mu.Unlock()
	if err := mgr.MarkRead(t.Context(), MetaAIMessengerID); err != nil {
		t.Fatalf("expected MarkRead on empty placeholder thread to succeed without cli, got err=%v", err)
	}
}

func TestMarkReadEncryptedThreadClearsUnreadWithoutLightspeed(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	t.Cleanup(func() {
		time.Sleep(15 * time.Millisecond)
		mgr.persistMu.Lock()
		mgr.persistMu.Unlock()
	})
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.connected = true
	mgr.userID = 1
	mgr.threads[300] = &Thread{
		ID:             300,
		Name:           "E2EE Peer",
		ThreadType:     int64(table.ENCRYPTED_OVER_WA_ONE_TO_ONE),
		Encrypted:      true,
		UnreadCount:    3,
		LastActivityMs: 1700000020000,
	}
	mgr.upsertMessageLocked(&Message{
		ID:          "wa-peer-1",
		ThreadID:    300,
		SenderID:    300,
		Text:        "hello",
		TimestampMs: 1700000020000,
		IsSelf:      false,
	}, false)
	mgr.mu.Unlock()

	if err := mgr.MarkRead(t.Context(), 300); err != nil {
		t.Fatalf("expected MarkRead on encrypted thread to succeed without Lightspeed task, got err=%v", err)
	}
	mgr.mu.RLock()
	unread := mgr.threads[300].UnreadCount
	mgr.mu.RUnlock()
	if unread != 0 {
		t.Fatalf("expected unread count to be cleared to 0, got %d", unread)
	}
}

func TestHybridReadReceiptHelpersAndWAThreadMapCache(t *testing.T) {
	if got := lsReadWatermarkMs(1700000020000); got != 1700000020999 {
		t.Fatalf("expected rounded watermark +999ms, got %d", got)
	}
	if got := lsReadWatermarkMs(1700000020456); got != 1700000020456 {
		t.Fatalf("expected ms watermark unchanged, got %d", got)
	}

	dir := t.TempDir()
	mgr := NewManager(store.New(dir), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.waThreadMap[1001] = 2001
	mgr.waThreadMap[1002] = 2001
	mgr.waThreadMap[3003] = 4004
	if got := mgr.resolveHybridFBThreadKeyLocked(2001); got != 1001 {
		mgr.mu.Unlock()
		t.Fatalf("expected smallest fbKey 1001 for waKey 2001, got %d", got)
	}
	if got := mgr.resolveHybridFBThreadKeyLocked(9999); got != 0 {
		mgr.mu.Unlock()
		t.Fatalf("expected 0 for unmapped waKey, got %d", got)
	}
	mgr.mu.Unlock()

	mgr.persistCacheSnapshot()

	reloaded := NewManager(store.New(dir), zerolog.Nop(), nil)
	reloaded.loadCacheIntoMemory()
	reloaded.mu.RLock()
	got1 := reloaded.waThreadMap[1001]
	got2 := reloaded.waThreadMap[3003]
	reloaded.mu.RUnlock()
	if got1 != 2001 || got2 != 4004 {
		t.Fatalf("expected waThreadMap restored from cache, got 1001->%d 3003->%d", got1, got2)
	}

	resp := &table.LSTable{
		LSIssueNewTask: []*table.LSIssueNewTask{{
			Context:   209,
			TaskValue: `{"thread_fbid":777888}`,
		}},
	}
	if fbKey, tasks := extractHybridFBThreadKeyFromTable(resp, 2001); fbKey != 777888 || len(tasks) != 1 {
		t.Fatalf("expected fbKey=777888 and 1 subtask from LSIssueNewTask, got fbKey=%d tasks=%d", fbKey, len(tasks))
	}

	respFallback := &table.LSTable{
		LSUpdateThreadAuthorityAndMappingWithOTIDFromJID: []*table.LSUpdateThreadAuthorityAndMappingWithOTIDFromJID{{
			ThreadKey: 555666,
			ThreadJID: 2001,
		}},
	}
	if fbKey, _ := extractHybridFBThreadKeyFromTable(respFallback, 2001); fbKey != 555666 {
		t.Fatalf("expected fallback fbKey=555666 from authority mapping, got %d", fbKey)
	}
}

func TestWAEventMayDownloadMedia(t *testing.T) {
	if waEventMayDownloadMedia(nil) {
		t.Fatal("expected nil event to return false")
	}
	textEvt := &events.FBMessage{
		Message: &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content{
						Content: &waConsumerApplication.ConsumerApplication_Content_MessageText{
							MessageText: &waCommon.MessageText{Text: proto.String("hi")},
						},
					},
				},
			},
		},
	}
	if waEventMayDownloadMedia(textEvt) {
		t.Fatal("expected plain text E2EE message to stay inline")
	}
	revokeEvt := &events.FBMessage{
		Message: &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_ApplicationData{
					ApplicationData: &waConsumerApplication.ConsumerApplication_ApplicationData{
						ApplicationContent: &waConsumerApplication.ConsumerApplication_ApplicationData_Revoke{
							Revoke: &waConsumerApplication.ConsumerApplication_RevokeMessage{},
						},
					},
				},
			},
		},
	}
	if waEventMayDownloadMedia(revokeEvt) {
		t.Fatal("expected revoke E2EE message to stay inline")
	}
	imgEvt := &events.FBMessage{
		Message: &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content{
						Content: &waConsumerApplication.ConsumerApplication_Content_ImageMessage{},
					},
				},
			},
		},
	}
	if !waEventMayDownloadMedia(imgEvt) {
		t.Fatal("expected image E2EE message to download asynchronously")
	}
}

func TestWAMediaQueueStrictFIFO(t *testing.T) {
	mgr := newTestManager(t)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 1
	mgr.mu.Unlock()

	base := time.Unix(1700000100, 0)
	mk := func(id, txt string) *events.FBMessage {
		return &events.FBMessage{
			Info: waTypes.MessageInfo{
				MessageSource: waTypes.MessageSource{
					Chat:   waTypes.JID{User: "9001", Server: waTypes.MessengerServer},
					Sender: waTypes.JID{User: "9001", Server: waTypes.MessengerServer},
				},
				ID:        id,
				Timestamp: base,
			},
			Message: &waConsumerApplication.ConsumerApplication{
				Payload: &waConsumerApplication.ConsumerApplication_Payload{
					Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
						Content: &waConsumerApplication.ConsumerApplication_Content{
							Content: &waConsumerApplication.ConsumerApplication_Content_MessageText{
								MessageText: &waCommon.MessageText{Text: proto.String(txt)},
							},
						},
					},
				},
			},
		}
	}

	mgr.enqueueWAMediaMessage(mk("fifo-1", "one"))
	mgr.enqueueWAMediaMessage(mk("fifo-2", "two"))
	mgr.enqueueWAMediaMessage(mk("fifo-3", "three"))

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mgr.mu.RLock()
		n := len(mgr.messages[9001])
		mgr.mu.RUnlock()
		if n == 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mgr.mu.RLock()
	defer mgr.mu.RUnlock()
	if len(mgr.messages[9001]) != 3 {
		t.Fatalf("expected 3 messages ingested via FIFO queue, got %d", len(mgr.messages[9001]))
	}
	for i, want := range []string{"fifo-1", "fifo-2", "fifo-3"} {
		if got := mgr.messages[9001][i].ID; got != want {
			t.Fatalf("message[%d] = %q, want %q", i, got, want)
		}
	}
}

func TestPollAdminCTADoesNotDuplicatePollCards(t *testing.T) {
	mgr := newTestManager(t)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 1
	mgr.applyAdminPollCTALocked(&table.LSApplyAdminMessageCTAV2{
		ThreadKey:   5001,
		MessageID:   "mid.poll.1",
		PollID:      999001,
		Question:    "Lunch?",
		TimestampMS: 1700000001000,
	}, false)
	mgr.applyAdminPollCTALocked(&table.LSApplyAdminMessageCTAV2{
		ThreadKey:   5001,
		MessageID:   "mid.poll.2",
		PollID:      999001,
		Question:    "Lunch?",
		TimestampMS: 1700000002000,
	}, false)
	pollCards := 0
	for _, msg := range mgr.messages[5001] {
		if msg != nil && msg.Kind == "poll" && msg.PollID == 999001 {
			pollCards++
		}
	}
	mgr.mu.Unlock()
	if pollCards != 1 {
		t.Fatalf("expected exactly 1 poll card for poll_id=999001, got %d", pollCards)
	}
}

func TestGifDetectionAndSniffing(t *testing.T) {
	dir := t.TempDir()
	gifBytes := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
	saved, err := saveMediaBytes(dir, "wrong-mime-gif", "image/jpeg", gifBytes)
	if err != nil {
		t.Fatalf("saveMediaBytes failed: %v", err)
	}
	if !strings.HasSuffix(saved, ".gif") {
		t.Fatalf("expected GIF89a payload with image/jpeg mime to save as .gif, got %s", saved)
	}

	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 1
	mgr.threads[100] = &Thread{ID: 100, Name: "Peer", ThreadType: int64(table.ONE_TO_ONE)}
	mgr.ingestWrappedMessageLocked(&table.WrappedMessage{
		LSInsertMessage: &table.LSInsertMessage{
			MessageId:   "mid.$gif-1",
			ThreadKey:   100,
			SenderId:    2,
			TimestampMs: 1700000030000,
		},
		Attachments: []*table.LSInsertAttachment{{
			AttachmentType:      table.AttachmentTypeAnimatedImage,
			ImageUrl:            "https://example.com/static.jpg",
			ImageUrlMimeType:    "image/jpeg",
			PlayableUrl:         "https://example.com/anim.mp4",
			PlayableUrlMimeType: "video/mp4",
			PreviewUrl:          "https://example.com/preview.jpg",
			PreviewUrlMimeType:  "image/jpeg",
		}},
	}, true)
	msgs := mgr.messages[100]
	mgr.mu.Unlock()

	if len(msgs) != 1 || msgs[0].Kind != "gif" {
		t.Fatalf("expected Kind=gif, got %+v", msgs)
	}
	if msgs[0].FileMime != "video/mp4" || !strings.HasPrefix(msgs[0].FileName, "gif") {
		t.Fatalf("expected animated PlayableUrl video/mp4 preferred over static ImageUrl, got %+v", msgs[0])
	}
}

func TestQueueThreadAvatarInstantDiskCacheHit(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	urlStr := "https://scontent.xx.fbcdn.net/v/cached-avatar.jpg"
	cachedPath, err := writeMediaAtomic(mgr.mediaDir(), mediaFileBase("avatar-circ-"+urlStr)+".png", []byte("fake-png"))
	if err != nil {
		t.Fatalf("writeMediaAtomic failed: %v", err)
	}

	mgr.mu.Lock()
	mgr.loggedIn = true
	th := &Thread{ID: 777, Name: "Cached Peer", ThreadType: int64(table.ONE_TO_ONE)}
	mgr.threads[777] = th
	mgr.queueThreadAvatarLocked(th, []string{urlStr})
	gotPath := th.AvatarPath
	inFlight := len(mgr.avatarInFlight)
	mgr.mu.Unlock()

	if gotPath != cachedPath {
		t.Fatalf("expected synchronous cached avatar path %q, got %q", cachedPath, gotPath)
	}
	if inFlight != 0 {
		t.Fatalf("expected 0 in-flight downloads for disk cache hit, got %d", inFlight)
	}
}

func TestExtractGifFramesAndRotateImage90(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	tmp := t.TempDir()

	// Build a 2-frame animated GIF on disk.
	pal := color.Palette{color.Black, color.White}
	f0 := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
	f1 := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
	f1.SetColorIndex(1, 1, 1)
	gifPath := filepath.Join(tmp, "anim.gif")
	gf, err := os.Create(gifPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := gif.EncodeAll(gf, &gif.GIF{
		Image:    []*image.Paletted{f0, f1},
		Delay:    []int{8, 8},
		Disposal: []byte{gif.DisposalNone, gif.DisposalBackground},
		Config:   image.Config{Width: 4, Height: 4, ColorModel: pal},
	}); err != nil {
		gf.Close()
		t.Fatal(err)
	}
	gf.Close()

	res, err := mgr.ExtractGifFrames(gifPath)
	if err != nil {
		t.Fatalf("ExtractGifFrames failed: %v", err)
	}
	if !res.Animated || len(res.Frames) != 2 || res.DelayMs != 80 {
		t.Fatalf("unexpected gif frames result: %+v", res)
	}
	for _, fp := range res.Frames {
		if _, stErr := os.Stat(fp); stErr != nil {
			t.Fatalf("missing extracted frame %s: %v", fp, stErr)
		}
	}

	// Verify 2nd call hits disk manifest cache cleanly.
	cached, err := mgr.ExtractGifFrames("file://" + gifPath)
	if err != nil || !cached.Animated || len(cached.Frames) != 2 {
		t.Fatalf("expected cache hit on ExtractGifFrames, got %+v err=%v", cached, err)
	}

	// Build a 2x3 PNG and rotate 90 degrees clockwise -> 3x2.
	img := image.NewRGBA(image.Rect(0, 0, 2, 3))
	pngPath := filepath.Join(tmp, "rect.png")
	pf, err := os.Create(pngPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(pf, img); err != nil {
		pf.Close()
		t.Fatal(err)
	}
	pf.Close()

	rotPath, err := mgr.RotateImage90(pngPath)
	if err != nil {
		t.Fatalf("RotateImage90 failed: %v", err)
	}
	rf, err := os.Open(rotPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rf.Close()
	cfg, _, err := image.DecodeConfig(rf)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != 3 || cfg.Height != 2 {
		t.Fatalf("expected rotated dimensions 3x2, got %dx%d", cfg.Width, cfg.Height)
	}
	if ext := extForFile("", "", []byte("OggS\x00\x02")); ext != ".ogg" {
		t.Fatalf("expected OggS magic sniff .ogg, got %q", ext)
	}
	if ext := extForFile("", "", []byte("RIFF\x00\x00\x00\x00WAVEfmt ")); ext != ".wav" {
		t.Fatalf("expected RIFF WAVE magic sniff .wav, got %q", ext)
	}
	if ext := extForFile("", "", []byte("\x00\x00\x00\x18ftypM4A ")); ext != ".m4a" {
		t.Fatalf("expected ftyp magic sniff .m4a, got %q", ext)
	}
	if ext := extForFile("", "", []byte("ID3\x03\x00")); ext != ".mp3" {
		t.Fatalf("expected ID3 magic sniff .mp3, got %q", ext)
	}

	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)
	rawPNG := pngBuf.Bytes()
	dirtyPNG := append(append([]byte{}, rawPNG...), []byte("TRAILING_JUNK")...)
	if cleaned := trimPNGTrailing(dirtyPNG); string(cleaned) != string(rawPNG) {
		t.Fatalf("trimPNGTrailing failed: got %d bytes, want %d", len(cleaned), len(rawPNG))
	}
}

func TestSaveMediaBytesWebPAlphaAndMediaAllowlist(t *testing.T) {
	dir := t.TempDir()

	alphaWebP := []byte("RIFF\x1a\x00\x00\x00WEBPVP8L\r\x00\x00\x00/\x01@\x00\x10\x07\x10\x11\x11\x88\x88\xfe\x07\x00")
	opaqueWebP := []byte("RIFF\x1c\x00\x00\x00WEBPVP8L\x10\x00\x00\x00/\x01@\x00\x00\x07P\xc2\xe8\x7f\xff\x03\x11\xd1\xff\x00")

	pAlpha, err := saveMediaBytes(dir, "stk-alpha", "image/webp", alphaWebP)
	if err != nil {
		t.Fatalf("saveMediaBytes alpha webp failed: %v", err)
	}
	if !strings.HasSuffix(pAlpha, ".png") {
		t.Fatalf("expected alpha webp to save as .png, got %s", pAlpha)
	}
	f, err := os.Open(pAlpha)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatalf("decode saved alpha png failed: %v", err)
	}
	if _, _, _, a := decoded.At(0, 0).RGBA(); a != 0 {
		t.Fatalf("expected alpha=0 preserved, got %d", a)
	}

	pAlphaGifHint, err := saveMediaBytes(dir, "stk-alpha-gifhint", "image/gif", alphaWebP)
	if err != nil {
		t.Fatalf("saveMediaBytes alpha webp with image/gif hint failed: %v", err)
	}
	if !strings.HasSuffix(pAlphaGifHint, ".png") {
		t.Fatalf("expected sniffed webp with image/gif hint to save as .png, got %s", pAlphaGifHint)
	}

	pOpaque, err := saveMediaBytes(dir, "photo-opaque", "image/webp", opaqueWebP)
	if err != nil {
		t.Fatalf("saveMediaBytes opaque webp failed: %v", err)
	}
	if !strings.HasSuffix(pOpaque, ".jpg") {
		t.Fatalf("expected opaque webp to save as .jpg, got %s", pOpaque)
	}

	storeDir := t.TempDir()
	mediaFile := filepath.Join(storeDir, "media", "foo.gif")
	secretFile := filepath.Join(storeDir, "accounts.json")
	if isBlockedOutgoingPath(mediaFile, storeDir) {
		t.Fatalf("expected %s to be allowed", mediaFile)
	}
	if !isBlockedOutgoingPath(secretFile, storeDir) {
		t.Fatalf("expected %s to be blocked", secretFile)
	}
}

func TestIncomingReplyLightspeedAndE2EE(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 1
	mgr.contacts[2] = "Alice"
	mgr.threads[100] = &Thread{ID: 100, Name: "Alice", ThreadType: int64(table.ONE_TO_ONE)}

	// 1. Lightspeed text reply
	mgr.ingestWrappedMessageLocked(&table.WrappedMessage{
		LSInsertMessage: &table.LSInsertMessage{
			MessageId:        "mid.rep1",
			ThreadKey:        100,
			SenderId:         2,
			Text:             "Sounds good!",
			ReplySourceId:    "mid.orig1",
			ReplyMessageText: "Meet at 5?",
			ReplyToUserId:    1,
			TimestampMs:      1700000100000,
		},
	}, true)
	// 2. Lightspeed media-only reply fallback
	mgr.ingestWrappedMessageLocked(&table.WrappedMessage{
		LSInsertMessage: &table.LSInsertMessage{
			MessageId:           "mid.rep2",
			ThreadKey:           100,
			SenderId:            2,
			Text:                "Nice shot",
			ReplySourceId:       "mid.img1",
			ReplyToUserId:       1,
			ReplyAttachmentType: table.AttachmentTypeImage,
			TimestampMs:         1700000101000,
		},
	}, true)

	// Seed original E2EE message and test incoming quoted reply resolution.
	mgr.threads[200] = &Thread{ID: 200, Name: "Alice", ThreadType: int64(table.ENCRYPTED_OVER_WA_ONE_TO_ONE), Encrypted: true}
	mgr.upsertMessageLocked(&Message{
		ID:          "wa.orig1",
		ThreadID:    200,
		SenderID:    2,
		SenderName:  "Alice",
		Text:        "Secret question",
		TimestampMs: 1700000102000,
	}, false)
	evt := &events.FBMessage{
		Info: waTypes.MessageInfo{
			ID: "wa.rep1",
			MessageSource: waTypes.MessageSource{
				Chat:   waTypes.JID{User: "200", Server: waTypes.MessengerServer},
				Sender: waTypes.JID{User: "2", Server: waTypes.MessengerServer},
			},
			Timestamp: time.UnixMilli(1700000103000),
		},
		FBApplication: &waMsgApplication.MessageApplication{
			Metadata: &waMsgApplication.MessageApplication_Metadata{
				QuotedMessage: &waMsgApplication.MessageApplication_Metadata_QuotedMessage{
					StanzaID:    proto.String("wa.orig1"),
					Participant: proto.String("2@msgr"),
				},
			},
		},
		Message: &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content{
						Content: &waConsumerApplication.ConsumerApplication_Content_MessageText{
							MessageText: &waCommon.MessageText{Text: proto.String("Yes!")},
						},
					},
				},
			},
		},
	}
	wa := mgr.extractWAContent(t.Context(), nil, nil, evt, nil, "wa.rep1")
	repID, repSender, repText := mgr.resolveReplyFieldsLocked(200, wa.replyToID, wa.replyToSenderID, "", 0, "")
	lsMsgs := mgr.messages[100]
	mgr.mu.Unlock()

	if len(lsMsgs) != 2 {
		t.Fatalf("expected 2 lightspeed messages, got %d", len(lsMsgs))
	}
	if lsMsgs[0].ReplyToID != "mid.orig1" || lsMsgs[0].ReplyToText != "Meet at 5?" {
		t.Fatalf("unexpected lightspeed text reply: %+v", lsMsgs[0])
	}
	if lsMsgs[1].ReplyToID != "mid.img1" || lsMsgs[1].ReplyToText != "[Photo]" {
		t.Fatalf("unexpected lightspeed photo reply fallback: %+v", lsMsgs[1])
	}
	if repID != "wa.orig1" || repSender != "Alice" || repText != "Secret question" {
		t.Fatalf("unexpected e2ee reply resolution: id=%q sender=%q text=%q", repID, repSender, repText)
	}

	// 3. Duplicate upsert upgrades an existing cached message with reply metadata.
	mgr.mu.Lock()
	mgr.upsertMessageLocked(&Message{
		ID:          "mid.upgrade",
		ThreadID:    100,
		SenderID:    2,
		SenderName:  "Alice",
		Text:        "Yes!",
		TimestampMs: 1700000105000,
	}, false)
	mgr.ingestWrappedMessageLocked(&table.WrappedMessage{
		LSInsertMessage: &table.LSInsertMessage{
			MessageId:        "mid.upgrade",
			ThreadKey:        100,
			SenderId:         2,
			Text:             "Yes!",
			ReplySourceId:    "mid.orig2",
			ReplyMessageText: "Are you coming?",
			ReplyToUserId:    1,
			TimestampMs:      1700000105000,
		},
	}, false)
	var upgraded *Message
	for _, m := range mgr.messages[100] {
		if m.ID == "mid.upgrade" {
			upgraded = m
			break
		}
	}
	// 4. Backfilling an older original message resolves a prior "[Message]" reply.
	mgr.upsertMessageLocked(&Message{
		ID:          "mid.late_reply",
		ThreadID:    100,
		SenderID:    2,
		SenderName:  "Alice",
		Text:        "Totally!",
		ReplyToID:   "mid.late_orig",
		ReplyToText: "[Message]",
		TimestampMs: 1700000110000,
	}, false)
	mgr.upsertMessageLocked(&Message{
		ID:          "mid.late_orig",
		ThreadID:    100,
		SenderID:    1,
		SenderName:  "Bob",
		Text:        "Best dinner ever",
		TimestampMs: 1700000109000,
	}, false)
	var lateReply *Message
	for _, m := range mgr.messages[100] {
		if m.ID == "mid.late_reply" {
			lateReply = m
			break
		}
	}
	mgr.mu.Unlock()

	if upgraded == nil || upgraded.ReplyToID != "mid.orig2" || upgraded.ReplyToText != "Are you coming?" {
		t.Fatalf("expected cached message upgraded with reply fields, got %+v", upgraded)
	}
	if lateReply == nil || lateReply.ReplyToSender != "Bob" || lateReply.ReplyToText != "Best dinner ever" {
		t.Fatalf("expected backfilled original message to resolve reply, got %+v", lateReply)
	}
}

func TestCompressOutgoingImagePreservesAlpha(t *testing.T) {
	// 1. Transparent PNG must stay image/png with alpha preserved (not flattened to JPEG).
	alphaImg := image.NewNRGBA(image.Rect(0, 0, 2000, 1000))
	alphaImg.SetNRGBA(0, 0, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
	alphaImg.SetNRGBA(1000, 500, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	var alphaBuf bytes.Buffer
	if err := png.Encode(&alphaBuf, alphaImg); err != nil {
		t.Fatal(err)
	}
	alphaMedia := &outgoingMediaData{
		fileName: "sticker.png",
		mimeType: "image/png",
		data:     alphaBuf.Bytes(),
		isImage:  true,
		width:    2000,
		height:   1000,
	}
	compressOutgoingImage(alphaMedia)
	if alphaMedia.mimeType != "image/png" || !strings.HasSuffix(alphaMedia.fileName, ".png") {
		t.Fatalf("expected transparent image to stay PNG, got mime=%s file=%s", alphaMedia.mimeType, alphaMedia.fileName)
	}
	if alphaMedia.width != 1600 || alphaMedia.height != 800 {
		t.Fatalf("expected resized 1600x800, got %dx%d", alphaMedia.width, alphaMedia.height)
	}
	decoded, err := png.Decode(bytes.NewReader(alphaMedia.data))
	if err != nil {
		t.Fatalf("failed to decode compressed PNG: %v", err)
	}
	_, _, _, a := decoded.At(0, 0).RGBA()
	if a != 0 {
		t.Fatalf("expected transparent pixel alpha=0, got %d", a)
	}

	// 2. Opaque PNG should still compress to JPEG.
	opaqueImg := image.NewRGBA(image.Rect(0, 0, 2000, 1000))
	for y := 0; y < 1000; y++ {
		for x := 0; x < 2000; x++ {
			opaqueImg.SetRGBA(x, y, color.RGBA{R: 120, G: 180, B: 220, A: 255})
		}
	}
	var opaqueBuf bytes.Buffer
	if err := png.Encode(&opaqueBuf, opaqueImg); err != nil {
		t.Fatal(err)
	}
	opaqueMedia := &outgoingMediaData{
		fileName: "photo.png",
		mimeType: "image/png",
		data:     opaqueBuf.Bytes(),
		isImage:  true,
		width:    2000,
		height:   1000,
	}
	compressOutgoingImage(opaqueMedia)
	if opaqueMedia.mimeType != "image/jpeg" || !strings.HasSuffix(opaqueMedia.fileName, ".jpg") {
		t.Fatalf("expected opaque image to compress to JPEG, got mime=%s file=%s", opaqueMedia.mimeType, opaqueMedia.fileName)
	}
}

func TestUnsendLinkClearsPreviewAndBlocksLateSync(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.loggedIn = true
	mgr.userID = 1001
	mgr.threads[200] = &Thread{ID: 200, Name: "Peer", Encrypted: true}
	mgr.upsertMessageLocked(&Message{
		ID:            "mid.link1",
		ThreadID:      200,
		SenderID:      1001,
		IsSelf:        true,
		Text:          "https://example.com/article",
		LinkURL:       "https://example.com/article",
		LinkTitle:     "Example Article",
		LinkDesc:      "Article summary",
		LinkImagePath: "/tmp/thumb.jpg",
		TimestampMs:   1700000200000,
	}, false)
	mgr.mu.Unlock()

	// Remote/self E2EE revoke should mark the target message unsent and wipe all link fields.
	mgr.ingestWAMessage(&events.FBMessage{
		Info: waTypes.MessageInfo{
			MessageSource: waTypes.MessageSource{
				Chat:   waTypes.JID{User: "200", Server: waTypes.MessengerServer},
				Sender: waTypes.JID{User: "1001", Server: waTypes.MessengerServer},
			},
			ID:        "mid.revoke1",
			Timestamp: time.UnixMilli(1700000205000),
		},
		Message: &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_ApplicationData{
					ApplicationData: &waConsumerApplication.ConsumerApplication_ApplicationData{
						ApplicationContent: &waConsumerApplication.ConsumerApplication_ApplicationData_Revoke{
							Revoke: &waConsumerApplication.ConsumerApplication_RevokeMessage{
								Key: &waCommon.MessageKey{
									ID: proto.String("mid.link1"),
								},
							},
						},
					},
				},
			},
		},
	})

	// Late link preview fetch & duplicate upsert must NOT restore link fields on an unsent message.
	mgr.applyLinkPreview([]linkPreviewTarget{{threadID: 200, msgID: "mid.link1", rawURL: "https://example.com/article"}}, &linkPreviewData{
		Title:     "Late Title",
		Desc:      "Late Desc",
		ImagePath: "/tmp/late.jpg",
	})
	mgr.mu.Lock()
	mgr.upsertMessageLocked(&Message{
		ID:        "mid.link1",
		ThreadID:  200,
		Text:      "https://example.com/article",
		LinkURL:   "https://example.com/article",
		LinkTitle: "Late Sync Title",
	}, false)
	got := mgr.messages[200][0]
	mgr.mu.Unlock()

	if got.Kind != "unsent" || got.Text != "Message unsent" {
		t.Fatalf("expected unsent message, got kind=%q text=%q", got.Kind, got.Text)
	}
	if got.LinkURL != "" || got.LinkTitle != "" || got.LinkDesc != "" || got.LinkImagePath != "" {
		t.Fatalf("expected all link preview fields cleared, got url=%q title=%q desc=%q img=%q", got.LinkURL, got.LinkTitle, got.LinkDesc, got.LinkImagePath)
	}
}

func TestOrphanLSUpsertMessageWithoutRangeIsIngested(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	const tid int64 = 100000919120189
	const msgID = "mid.orphan.1"
	nowMs := time.Now().UnixMilli()

	mgr.mu.Lock()
	mgr.ingestTableLocked(&table.LSTable{
		LSUpsertMessage: []*table.LSUpsertMessage{
			{
				ThreadKey:   tid,
				MessageId:   msgID,
				SenderId:    tid,
				Text:        "hello without range",
				TimestampMs: nowMs,
			},
		},
	}, false)
	msgs := mgr.messages[tid]
	var msgEvents int
	for _, ev := range mgr.events {
		if ev.Type == "message" && ev.ThreadID == tid && ev.Message != nil && ev.Message.ID == msgID {
			msgEvents++
		}
	}
	mgr.mu.Unlock()

	if len(msgs) != 1 || msgs[0].ID != msgID || msgs[0].Text != "hello without range" {
		t.Fatalf("expected orphan LSUpsertMessage ingested, got %+v", msgs)
	}
	if msgEvents != 1 {
		t.Fatalf("expected 1 message event for orphan upsert, got %d", msgEvents)
	}
}

func TestMigrateThreadKeyEmitsThreadMigratedEvent(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	const fbKey int64 = 123456
	const waKey int64 = 987654321

	mgr.mu.Lock()
	mgr.threads[fbKey] = &Thread{ID: fbKey, Name: "Test User"}
	mgr.messages[fbKey] = []*Message{{ID: "m1", ThreadID: fbKey, Text: "hi"}}
	mgr.migrateThreadKeyLocked(fbKey, waKey)
	var found bool
	for _, ev := range mgr.events {
		if ev.Type == "thread_migrated" && ev.FromThreadID == fbKey && ev.ThreadID == waKey {
			found = true
		}
	}
	mgr.mu.Unlock()

	if !found {
		t.Fatalf("expected thread_migrated event from %d to %d", fbKey, waKey)
	}
}

func TestIncomingE2EEIncrementsUnreadCount(t *testing.T) {
	mgr := NewManager(store.New(t.TempDir()), zerolog.Nop(), nil)
	mgr.mu.Lock()
	mgr.userID = 1001
	mgr.loggedIn = true
	mgr.mu.Unlock()

	makeEvt := func(id string, fromMe bool, text string, ts time.Time) *events.FBMessage {
		sender := "2002"
		if fromMe {
			sender = "1001"
		}
		return &events.FBMessage{
			Info: waTypes.MessageInfo{
				MessageSource: waTypes.MessageSource{
					Chat:     waTypes.JID{User: "2002", Server: waTypes.MessengerServer},
					Sender:   waTypes.JID{User: sender, Server: waTypes.MessengerServer},
					IsFromMe: fromMe,
				},
				ID:        id,
				Timestamp: ts,
			},
			Message: &waConsumerApplication.ConsumerApplication{
				Payload: &waConsumerApplication.ConsumerApplication_Payload{
					Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
						Content: &waConsumerApplication.ConsumerApplication_Content{
							Content: &waConsumerApplication.ConsumerApplication_Content_MessageText{
								MessageText: &waCommon.MessageText{Text: proto.String(text)},
							},
						},
					},
				},
			},
		}
	}

	now := time.Now()
	mgr.ingestWAMessage(makeEvt("e2ee.1", false, "hello", now))
	mgr.mu.RLock()
	got1 := mgr.threads[2002].UnreadCount
	mgr.mu.RUnlock()
	if got1 != 1 {
		t.Fatalf("expected unread=1 after first incoming E2EE msg, got %d", got1)
	}

	mgr.ingestWAMessage(makeEvt("e2ee.2", false, "world", now.Add(time.Second)))
	mgr.mu.RLock()
	got2 := mgr.threads[2002].UnreadCount
	mgr.mu.RUnlock()
	if got2 != 2 {
		t.Fatalf("expected unread=2 after second incoming E2EE msg, got %d", got2)
	}

	// Duplicate ID must not inflate unread count.
	mgr.ingestWAMessage(makeEvt("e2ee.2", false, "world", now.Add(time.Second)))
	mgr.mu.RLock()
	gotDup := mgr.threads[2002].UnreadCount
	mgr.mu.RUnlock()
	if gotDup != 2 {
		t.Fatalf("expected unread=2 after duplicate E2EE msg, got %d", gotDup)
	}

	// Self-sent message from another device resets unread count.
	mgr.ingestWAMessage(makeEvt("e2ee.3", true, "reply", now.Add(2*time.Second)))
	mgr.mu.RLock()
	gotSelf := mgr.threads[2002].UnreadCount
	mgr.mu.RUnlock()
	if gotSelf != 0 {
		t.Fatalf("expected unread=0 after self-sent E2EE msg, got %d", gotSelf)
	}
}

func TestApplyContactPresenceSecondsToMs(t *testing.T) {
	mgr := newTestManager(t)
	mgr.userID = 100
	mgr.threads[3003] = &Thread{
		ID:         3003,
		Name:       "Alice",
		ThreadType: int64(table.ONE_TO_ONE),
	}
	mgr.mu.Lock()
	mgr.applyContactPresenceLocked(3003, true, 1735100000, true)
	mgr.mu.Unlock()

	mgr.mu.RLock()
	th := mgr.threads[3003]
	online := th.Online
	lastMs := th.LastActiveMs
	evCount := len(mgr.events)
	mgr.mu.RUnlock()

	if !online {
		t.Fatal("expected thread 3003 to be marked online")
	}
	if lastMs != 1735100000*1000 {
		t.Fatalf("expected LastActiveMs=%d, got %d", int64(1735100000)*1000, lastMs)
	}
	if evCount == 0 {
		t.Fatal("expected thread_update event to be published")
	}
}

func TestPresenceStreamFrameParsingAndEncoding(t *testing.T) {
	body := []byte(`{"appFamily":1}`)
	initFrame := encodeXRSInit(body)
	if len(initFrame) != 2+1+len(body)+2 || initFrame[0] != 0x2c || initFrame[1] != 0x18 || initFrame[len(initFrame)-1] != 0x00 {
		t.Fatalf("unexpected XRS init frame: %x", initFrame)
	}
	amendFrame := encodeXRSAmendment(1, body)
	if amendFrame[0] != 0x3c || amendFrame[1] != 0x16 || amendFrame[2] != 0x02 {
		t.Fatalf("unexpected XRS amendment frame header: %x", amendFrame[:6])
	}

	mgr := newTestManager(t)
	mgr.userID = 100
	mgr.threads[4001] = &Thread{ID: 4001, Name: "Bob", ThreadType: int64(table.ONE_TO_ONE)}
	mgr.threads[4002] = &Thread{ID: 4002, Name: "Carol", ThreadType: int64(table.ONE_TO_ONE)}

	harPayload := append([]byte{0x80, 0x29, 0x1c, 0x4c, 0x18, 0x10},
		[]byte(`{"publishType":2,"presenceUpdates":[{"userId":"4001","presenceStatus":2,"lastActiveTimeSeconds":1798189781},{"userId":"4002","presenceStatus":0,"lastActiveTimeSeconds":1798189434}]}`)...)
	harPayload = append(harPayload, 0x00, 0x00)

	if err := mgr.handlePresenceStreamFrame(context.Background(), harPayload); err != nil {
		t.Fatalf("handlePresenceStreamFrame error: %v", err)
	}

	mgr.mu.RLock()
	bob := mgr.threads[4001]
	carol := mgr.threads[4002]
	bobOn, bobMs := bob.Online, bob.LastActiveMs
	carolOn, carolMs := carol.Online, carol.LastActiveMs
	mgr.mu.RUnlock()

	if !bobOn || bobMs != 1798189781000 {
		t.Fatalf("Bob mismatch: online=%v lastMs=%d", bobOn, bobMs)
	}
	if carolOn || carolMs != 1798189434000 {
		t.Fatalf("Carol mismatch: online=%v lastMs=%d", carolOn, carolMs)
	}
}

func TestGroupOnlinePresenceExcludesSelf(t *testing.T) {
	mgr := newTestManager(t)
	mgr.userID = 100
	mgr.threads[9001] = &Thread{
		ID:           9001,
		Name:         "Team Chat",
		ThreadType:   int64(table.GROUP_THREAD),
		LastActiveMs: 123456,
	}
	mgr.mu.Lock()
	mgr.threadParticipants[9001] = []int64{100, 201, 202}
	mgr.applyContactPresenceLocked(100, true, 1735100000, true)
	mgr.mu.Unlock()

	mgr.mu.RLock()
	if mgr.threads[9001].Online {
		t.Fatal("self online must not mark group online")
	}
	if mgr.threads[9001].LastActiveMs != 123456 {
		t.Fatalf("group LastActiveMs should stay unchanged, got %d", mgr.threads[9001].LastActiveMs)
	}
	mgr.mu.RUnlock()

	mgr.mu.Lock()
	mgr.applyContactPresenceLocked(201, true, 1735100001, true)
	mgr.mu.Unlock()
	mgr.mu.RLock()
	if !mgr.threads[9001].Online {
		t.Fatal("group should be online when participant 201 is online")
	}
	if mgr.threads[9001].LastActiveMs != 123456 {
		t.Fatalf("group LastActiveMs must not change on participant presence, got %d", mgr.threads[9001].LastActiveMs)
	}
	mgr.mu.RUnlock()

	mgr.mu.Lock()
	mgr.applyContactPresenceLocked(202, true, 1735100002, true)
	mgr.applyContactPresenceLocked(201, false, 1735100003, true)
	mgr.mu.Unlock()
	mgr.mu.RLock()
	if !mgr.threads[9001].Online {
		t.Fatal("group should remain online while participant 202 is online")
	}
	mgr.mu.RUnlock()

	mgr.mu.Lock()
	mgr.applyContactPresenceLocked(202, false, 1735100004, true)
	mgr.mu.Unlock()
	mgr.mu.RLock()
	if mgr.threads[9001].Online {
		t.Fatal("group should go offline when all other participants are offline")
	}
	mgr.mu.RUnlock()

	contacts := mgr.collectPresenceContacts()
	has201, has202, hasSelf := false, false, false
	for _, id := range contacts {
		switch id {
		case "201":
			has201 = true
		case "202":
			has202 = true
		case "100":
			hasSelf = true
		}
	}
	if !has201 || !has202 || hasSelf {
		t.Fatalf("unexpected collectPresenceContacts result: %v", contacts)
	}
}

func TestReactionToSelfMessageUpdatesThreadSnippet(t *testing.T) {
	mgr := newTestManager(t)
	mgr.userID = 100
	mgr.contacts[201] = "Alice"
	mgr.threads[5001] = &Thread{
		ID:         5001,
		Name:       "Alice",
		ThreadType: int64(table.ONE_TO_ONE),
		Snippet:    "Hello",
	}
	mgr.messages[5001] = []*Message{
		{ID: "m_self", ThreadID: 5001, SenderID: 100, IsSelf: true, Text: "Hello"},
		{ID: "m_other", ThreadID: 5001, SenderID: 201, IsSelf: false, Text: "Hi"},
	}

	mgr.mu.Lock()
	mgr.applyReactionLocked(5001, "m_other", "201", "👍", true)
	mgr.mu.Unlock()
	mgr.mu.RLock()
	if mgr.threads[5001].Snippet != "Hello" {
		t.Fatalf("reaction to non-self msg should not update snippet, got %q", mgr.threads[5001].Snippet)
	}
	mgr.mu.RUnlock()

	mgr.mu.Lock()
	mgr.applyReactionLocked(5001, "m_self", "100", "🔥", true)
	mgr.mu.Unlock()
	mgr.mu.RLock()
	if mgr.threads[5001].Snippet != "Hello" {
		t.Fatalf("self reaction should not update snippet, got %q", mgr.threads[5001].Snippet)
	}
	mgr.mu.RUnlock()

	mgr.mu.Lock()
	beforeEv := len(mgr.events)
	mgr.applyReactionLocked(5001, "m_self", "201", "❤️", true)
	mgr.mu.Unlock()

	mgr.mu.RLock()
	snip := mgr.threads[5001].Snippet
	sawThreadUpdate := false
	for _, ev := range mgr.events[beforeEv:] {
		if ev.Type == "thread_update" && ev.ThreadID == 5001 && ev.Thread != nil && ev.Thread.Snippet == snip {
			sawThreadUpdate = true
		}
	}
	mgr.mu.RUnlock()

	want := "Alice reacted ❤️ to your message"
	if snip != want {
		t.Fatalf("expected snippet %q, got %q", want, snip)
	}
	if !sawThreadUpdate {
		t.Fatal("expected thread_update event for reaction snippet")
	}
}

func TestBuildSquareAvatarPNG(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 40, G: 120, B: 220, A: 255})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatalf("encode src: %v", err)
	}
	outBytes, err := buildSquareAvatarPNG(raw.Bytes())
	if err != nil {
		t.Fatalf("buildSquareAvatarPNG: %v", err)
	}
	out, err := png.Decode(bytes.NewReader(outBytes))
	if err != nil {
		t.Fatalf("decode out: %v", err)
	}
	if out.Bounds().Dx() != 96 || out.Bounds().Dy() != 96 {
		t.Fatalf("expected 96x96, got %dx%d", out.Bounds().Dx(), out.Bounds().Dy())
	}
	_, _, _, a0 := out.At(0, 0).RGBA()
	_, _, _, a1 := out.At(95, 95).RGBA()
	if a0 != 0xffff || a1 != 0xffff {
		t.Fatalf("expected opaque corners, got a0=%d a1=%d", a0, a1)
	}
}

func TestDownloadCircleAvatarAndCacheStats(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 10, G: 180, B: 90, A: 255})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatalf("encode src: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(raw.Bytes())
	}))
	defer srv.Close()

	mgr := newTestManager(t)
	circlePath := mgr.downloadCircleAvatar(context.Background(), srv.URL+"/avatar.png", "avatar-circ-test")
	if circlePath == "" {
		t.Fatal("expected circle avatar path")
	}
	stem := strings.TrimSuffix(circlePath, filepath.Ext(circlePath))
	sqPath := stem + "_sq.png"
	if _, err := os.Stat(sqPath); err != nil {
		t.Fatalf("expected matching square avatar %q: %v", sqPath, err)
	}
	totalBytes, fileCount := mgr.CacheStats()
	if fileCount < 2 || totalBytes <= 0 {
		t.Fatalf("expected >=2 files and >0 bytes in CacheStats, got count=%d bytes=%d", fileCount, totalBytes)
	}
}

func TestLSDeleteThenInsertMessageWithPhotoIsIngested(t *testing.T) {
	mgr := newTestManager(t)
	tbl := &table.LSTable{
		LSDeleteThenInsertMessage: []*table.LSDeleteThenInsertMessage{{
			ThreadKey:   1977661248979519,
			MessageId:   "mid.del_ins_photo_1",
			SenderId:    201,
			TimestampMs: 1798220000000,
			Text:        "",
		}},
		LSInsertBlobAttachment: []*table.LSInsertBlobAttachment{{
			ThreadKey:              1977661248979519,
			MessageId:              "mid.del_ins_photo_1",
			AttachmentMimeType:     "image/jpeg",
			PlayableUrl:            "",
			PreviewUrl:             "https://example.invalid/photo.jpg",
			Filename:               "photo.jpg",
			OriginalFileHash:       "abc",
			PreviewWidth:           640,
			PreviewHeight:          480,
		}},
	}
	mgr.mu.Lock()
	mgr.ingestTableLocked(tbl, false)
	msgs := mgr.messages[1977661248979519]
	mgr.mu.Unlock()
	if len(msgs) != 1 {
		t.Fatalf("expected 1 message from LSDeleteThenInsertMessage, got %d", len(msgs))
	}
	if msgs[0].ID != "mid.del_ins_photo_1" {
		t.Fatalf("unexpected msg id %q", msgs[0].ID)
	}
	if msgs[0].Text != "[image]" && msgs[0].Kind != "image" {
		t.Fatalf("expected photo placeholder or kind on ingested message, got %+v", msgs[0])
	}
}

func TestE2EEMediaQueueOrderingAndDisconnectGuard(t *testing.T) {
	mgr := newTestManager(t)
	tid := int64(1977661248979599)
	mk := func(id string) *events.FBMessage {
		return &events.FBMessage{
			Info: waTypes.MessageInfo{
				ID: id,
				MessageSource: waTypes.MessageSource{
					Chat: waTypes.NewJID("1977661248979599", waTypes.DefaultUserServer),
				},
			},
		}
	}

	if queued := mgr.enqueueWAEvent(mk("txt-direct"), false); queued {
		t.Fatal("expected non-media event not to queue when queue is empty")
	}

	// Pre-populate an in-flight item to test FIFO queueing without spawning drain.
	mgr.waMediaMu.Lock()
	mgr.waMediaQueues[tid] = []*events.FBMessage{mk("media-1")}
	mgr.waMediaMu.Unlock()

	if queued := mgr.enqueueWAEvent(mk("react-after-media"), false); !queued {
		t.Fatal("expected non-media event to queue behind in-flight media")
	}
	mgr.waMediaMu.Lock()
	q := mgr.waMediaQueues[tid]
	mgr.waMediaMu.Unlock()
	if len(q) != 2 || q[0].Info.ID != "media-1" || q[1].Info.ID != "react-after-media" {
		t.Fatalf("unexpected FIFO queue: %+v", q)
	}

	mgr.mu.RLock()
	genBefore := mgr.sessionGen
	mgr.mu.RUnlock()
	mgr.disconnectCurrent()
	mgr.mu.RLock()
	genAfter := mgr.sessionGen
	mgr.mu.RUnlock()
	if genAfter != genBefore+1 {
		t.Fatalf("expected sessionGen to increment on disconnect (%d -> %d)", genBefore, genAfter)
	}
	mgr.waMediaMu.Lock()
	qLen := len(mgr.waMediaQueues)
	mgr.waMediaMu.Unlock()
	if qLen != 0 {
		t.Fatalf("expected waMediaQueues to be cleared on disconnect, got %d entries", qLen)
	}
}

func TestWAMediaDrainerOldGenDoesNotClobberNewSessionQueue(t *testing.T) {
	mgr := newTestManager(t)
	tid := int64(1977661248979599)
	mk := func(id string) *events.FBMessage {
		return &events.FBMessage{
			Info: waTypes.MessageInfo{
				ID: id,
				MessageSource: waTypes.MessageSource{
					Chat: waTypes.NewJID("1977661248979599", waTypes.DefaultUserServer),
				},
			},
		}
	}

	mgr.waMediaMu.Lock()
	oldGen := mgr.waMediaGen
	mgr.waMediaMu.Unlock()

	mgr.disconnectCurrent()

	mgr.waMediaMu.Lock()
	mgr.waMediaQueues[tid] = []*events.FBMessage{mk("new-session-msg")}
	newGen := mgr.waMediaGen
	mgr.waMediaMu.Unlock()
	if newGen != oldGen+1 {
		t.Fatalf("expected waMediaGen to increment (%d -> %d)", oldGen, newGen)
	}

	// Old-generation drainer must exit without touching the new session's queue.
	mgr.drainWAMediaQueue(tid, oldGen)

	mgr.waMediaMu.Lock()
	q := mgr.waMediaQueues[tid]
	mgr.waMediaMu.Unlock()
	if len(q) != 1 || q[0].Info.ID != "new-session-msg" {
		t.Fatalf("old drainer clobbered new session queue: %+v", q)
	}
}

func TestSortedThreadsUsesLatestMessageForLastIsSelf(t *testing.T) {
	mgr := newTestManager(t)
	tid := int64(777001)
	mgr.mu.Lock()
	mgr.threads[tid] = &Thread{ID: tid, ThreadType: 1, Name: "Peer", LastActivityMs: 2000, LastMessageIsSelf: false}
	mgr.messages[tid] = []*Message{
		{ID: "m1", ThreadID: tid, TimestampMs: 1000, IsSelf: false, Text: "old from peer"},
		{ID: "m2", ThreadID: tid, TimestampMs: 2000, IsSelf: true, Text: "latest from me"},
	}
	sorted := mgr.sortedThreadsLocked()
	if len(sorted) != 1 || !sorted[0].LastMessageIsSelf {
		mgr.mu.Unlock()
		t.Fatalf("expected sortedThreadsLocked to use latest message IsSelf=true, got %+v", sorted)
	}

	// Updating snippet from a new peer message should also flip LastMessageIsSelf.
	peerMsg := &Message{ID: "m3", ThreadID: tid, TimestampMs: 3000, IsSelf: false, Kind: "text", Text: "new from peer"}
	mgr.messages[tid] = append(mgr.messages[tid], peerMsg)
	mgr.refreshThreadSnippetFromMsgLocked(peerMsg, true)
	isSelf := mgr.threads[tid].LastMessageIsSelf
	mgr.mu.Unlock()
	if isSelf {
		t.Fatal("expected refreshThreadSnippetFromMsgLocked to update LastMessageIsSelf to false")
	}
}

func TestAddThreadParticipantEmitsOnlineUpdate(t *testing.T) {
	mgr := newTestManager(t)
	tid := int64(555001)
	pid := int64(9001)
	mgr.mu.Lock()
	mgr.threads[tid] = &Thread{ID: tid, ThreadType: 2, Name: "Group"}
	mgr.contactOnline[pid] = true
	mgr.addThreadParticipantLocked(tid, pid)
	online := mgr.threads[tid].Online
	var emitted *Thread
	for _, ev := range mgr.events {
		if ev.Type == "thread_update" && ev.Thread != nil && ev.Thread.ID == tid {
			emitted = ev.Thread
		}
	}
	mgr.mu.Unlock()
	if !online {
		t.Fatal("expected thread Online to become true")
	}
	if emitted == nil || !emitted.Online {
		t.Fatalf("expected thread_update event with Online=true, got %+v", emitted)
	}
}

func TestMediaMagicByteGuards(t *testing.T) {
	if !looksLikeImageBytes([]byte{0xFF, 0xD8, 0xFF, 0xE0}) {
		t.Fatal("expected JPEG to pass")
	}
	if !looksLikeImageBytes([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A}) {
		t.Fatal("expected PNG to pass")
	}
	if looksLikeImageBytes([]byte("<!DOCTYPE html><html>error</html>")) {
		t.Fatal("expected HTML to be rejected as image")
	}
	if !isValidDownloadedDocument("report.pdf", "application/pdf", []byte("%PDF-1.7 body")) {
		t.Fatal("expected valid PDF to pass")
	}
	if isValidDownloadedDocument("report.pdf", "application/pdf", []byte("<html>403 Forbidden</html>")) {
		t.Fatal("expected HTML masquerading as PDF to fail")
	}
	if !isValidDownloadedDocument("doc.docx", "", []byte{'P', 'K', 0x03, 0x04, 0x00}) {
		t.Fatal("expected valid DOCX zip header to pass")
	}
	if isValidDownloadedDocument("doc.docx", "", []byte(`{"error":"expired"}`)) {
		t.Fatal("expected JSON error masquerading as DOCX to fail")
	}
}

func TestBuildGroupSquareAvatars(t *testing.T) {
	phBytes, err := buildGroupPlaceholderSquarePNG()
	if err != nil {
		t.Fatalf("buildGroupPlaceholderSquarePNG: %v", err)
	}
	phImg, _, err := image.Decode(bytes.NewReader(phBytes))
	if err != nil {
		t.Fatalf("decode placeholder square: %v", err)
	}
	if phImg.Bounds().Dx() != 96 || phImg.Bounds().Dy() != 96 {
		t.Fatalf("expected 96x96 placeholder, got %v", phImg.Bounds())
	}
	_, _, _, a := phImg.At(0, 0).RGBA()
	if a != 0xffff {
		t.Fatalf("expected opaque corner pixel on square group placeholder, got alpha=%d", a)
	}

	tmpDir := t.TempDir()
	colors := []color.NRGBA{
		{R: 255, G: 0, B: 0, A: 255},
		{R: 0, G: 255, B: 0, A: 255},
		{R: 0, G: 0, B: 255, A: 255},
		{R: 255, G: 255, B: 0, A: 255},
	}
	var paths []string
	for i, c := range colors {
		im := image.NewNRGBA(image.Rect(0, 0, 20, 20))
		for y := 0; y < 20; y++ {
			for x := 0; x < 20; x++ {
				im.SetNRGBA(x, y, c)
			}
		}
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			t.Fatalf("encode tile %d: %v", i, err)
		}
		fp := filepath.Join(tmpDir, fmt.Sprintf("t%d.png", i))
		if err := os.WriteFile(fp, b.Bytes(), 0644); err != nil {
			t.Fatalf("write tile %d: %v", i, err)
		}
		paths = append(paths, fp)
	}
	cases := []struct {
		photos  int
		members int
	}{
		{2, 2},
		{3, 3},
		{3, 4},
		{3, 12},
		{3, 120},
	}
	for _, tc := range cases {
		out, err := buildGroupCollageSquarePNG(paths[:tc.photos], tc.members)
		if err != nil {
			t.Fatalf("buildGroupCollageSquarePNG(%d, %d): %v", tc.photos, tc.members, err)
		}
		im, _, err := image.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("decode collage(%d, %d): %v", tc.photos, tc.members, err)
		}
		if im.Bounds().Dx() != 96 || im.Bounds().Dy() != 96 {
			t.Fatalf("expected 96x96 collage(%d, %d), got %v", tc.photos, tc.members, im.Bounds())
		}
		if tc.members >= 4 {
			r, g, b, a := im.At(50, 50).RGBA()
			if a != 0xffff || (r>>8) != 55 || (g>>8) != 65 || (b>>8) != 81 {
				t.Fatalf("expected #374151 count tile bg for %d members, got rgba(%d,%d,%d,%d)", tc.members, r>>8, g>>8, b>>8, a>>8)
			}
			hasWhite := false
			for y := 49; y < 96; y++ {
				for x := 49; x < 96; x++ {
					pr, pg, pb, _ := im.At(x, y).RGBA()
					if (pr>>8) == 255 && (pg>>8) == 255 && (pb>>8) == 255 {
						hasWhite = true
						break
					}
				}
				if hasWhite {
					break
				}
			}
			if !hasWhite {
				t.Fatalf("expected white digit pixels in count tile for %d members", tc.members)
			}
		}
	}
}

func TestExtractFacebookShareLinkURLs(t *testing.T) {
	// LightSpeed XMA with non-HTTP ActionUrl falling back to CTA ActionUrl.
	xma := &table.WrappedXMA{
		LSInsertXmaAttachment: &table.LSInsertXmaAttachment{
			ActionUrl: "fb://story/123",
			TitleText: "Shared FB Post",
		},
		CTA: &table.LSInsertAttachmentCta{
			ActionUrl: "https://l.facebook.com/l.php?u=https%3A%2F%2Fwww.facebook.com%2Fshare%2Fp%2F1NtdMxCtf6%2F",
		},
	}
	if got := extractWrappedXMAURL(xma); got != "https://www.facebook.com/share/p/1NtdMxCtf6/" {
		t.Fatalf("expected unwrapped CTA URL, got %q", got)
	}

	// LightSpeed XMA with URL embedded inside escaped JSON XmaDataclass.
	xmaBlob := &table.WrappedXMA{
		LSInsertXmaAttachment: &table.LSInsertXmaAttachment{
			TitleText:    "Shared FB Post",
			XmaDataclass: `{"share_url":"https:\/\/web.facebook.com\/share\/p\/abc123\/"}`,
		},
	}
	if got := extractWrappedXMAURL(xmaBlob); got != "https://web.facebook.com/share/p/abc123/" {
		t.Fatalf("expected URL extracted from XmaDataclass, got %q", got)
	}

	// E2EE Armadillo ExtendedContentMessage with URL in ContentRef.
	ref := "https://www.facebook.com/share/r/1CmVjBWjYv/"
	ext := &waArmadilloXMA.ExtendedContentMessage{
		ContentRef: &ref,
	}
	if got := extractExtURL(ext); got != ref {
		t.Fatalf("expected ContentRef URL %q, got %q", ref, got)
	}

	// Android fb://facewebmodal deep link with URL-encoded href.
	if got := unwrapFBRedirectURL("fb://facewebmodal/f?href=https%3A%2F%2Fm.facebook.com%2Fshare%2Fp%2F123%2F"); got != "https://m.facebook.com/share/p/123/" {
		t.Fatalf("expected unwrapped facewebmodal URL, got %q", got)
	}

	// Android fb://reel/<id> deep link.
	if got := unwrapFBRedirectURL("fb://reel/987654321"); got != "https://www.facebook.com/reel/987654321" {
		t.Fatalf("expected reel URL, got %q", got)
	}

	// E2EE Armadillo ExtendedContentMessage with TargetType + TargetID only.
	reelID := "123456"
	reelType := waArmadilloXMA.ExtendedContentMessage_FB_SHORT
	extReel := &waArmadilloXMA.ExtendedContentMessage{
		TargetType: &reelType,
		TargetID:   &reelID,
	}
	if got := extractExtURL(extReel); got != "https://www.facebook.com/reel/123456" {
		t.Fatalf("expected reel fallback URL, got %q", got)
	}

	// LightSpeed XMA with TargetId + LoggingGenericXMAContentType only.
	xmaFeed := &table.WrappedXMA{
		LSInsertXmaAttachment: &table.LSInsertXmaAttachment{
			TitleText:                    "FB Android Post",
			TargetId:                     555666,
			LoggingGenericXMAContentType: "FB_FEED_SHARE",
		},
	}
	if got := extractWrappedXMAURL(xmaFeed); got != "https://www.facebook.com/555666" {
		t.Fatalf("expected feed fallback URL, got %q", got)
	}
}

func TestOrphanLSUpsertMessagePreservesAttachments(t *testing.T) {
	tbl := &table.LSTable{
		LSUpsertMessage: []*table.LSUpsertMessage{
			{
				ThreadKey:   999888,
				MessageId:   "mid.$comm_photo_1",
				TimestampMs: 1700000000000,
				SenderId:    42,
			},
		},
		LSInsertBlobAttachment: []*table.LSInsertBlobAttachment{
			{
				ThreadKey:          999888,
				MessageId:          "mid.$comm_photo_1",
				AttachmentFbid:     "att_1",
				PreviewUrl:         "https://scontent.example.com/photo.jpg",
				PreviewUrlMimeType: "image/jpeg",
			},
		},
	}
	upserts, inserts := tbl.WrapMessages()
	if len(upserts) != 0 {
		t.Fatalf("expected no range-less upsert buckets, got %d", len(upserts))
	}
	if len(inserts) != 1 {
		t.Fatalf("expected orphan LSUpsertMessage in inserts, got %d", len(inserts))
	}
	if len(inserts[0].BlobAttachments) != 1 {
		t.Fatalf("expected orphan LSUpsertMessage to keep BlobAttachments, got %d", len(inserts[0].BlobAttachments))
	}
}

func TestHistoryScrollDoesNotEvictOrSkipGap(t *testing.T) {
	mgr := newTestManager(t)
	tid := int64(9128669357257632)
	mgr.mu.Lock()
	mgr.threads[tid] = &Thread{ID: tid, ThreadType: 18, Name: "Community"}
	mgr.ranges[tid] = &msgRange{MinTimestampMs: 1000, MinMessageID: "m-1", HasMoreBefore: true}
	for i := 1; i <= maxMessagesPerChat; i++ {
		mgr.upsertMessageLocked(&Message{
			ID:          fmt.Sprintf("m-%d", i),
			ThreadID:    tid,
			TimestampMs: int64(i * 1000),
			Text:        "msg",
		}, false)
	}
	// Evicting via a newer realtime message must advance range.MinTimestampMs to the oldest kept message.
	mgr.upsertMessageLocked(&Message{
		ID:          fmt.Sprintf("m-%d", maxMessagesPerChat+1),
		ThreadID:    tid,
		TimestampMs: (maxMessagesPerChat + 1) * 1000,
		Text:        "new",
	}, false)
	if len(mgr.messages[tid]) != maxMessagesPerChat {
		mgr.mu.Unlock()
		t.Fatalf("expected %d kept messages, got %d", maxMessagesPerChat, len(mgr.messages[tid]))
	}
	if mgr.ranges[tid].MinTimestampMs != 2000 || mgr.ranges[tid].MinMessageID != "m-2" || !mgr.ranges[tid].HasMoreBefore {
		got := *mgr.ranges[tid]
		mgr.mu.Unlock()
		t.Fatalf("expected range cursor aligned to m-2@2000 with HasMoreBefore=true, got %+v", got)
	}
	// Raising historyCap allows older fetched messages to be kept instead of immediately evicted.
	mgr.historyCap[tid] = maxMessagesPerChat + 50
	mgr.upsertMessageLocked(&Message{
		ID:          "m-0",
		ThreadID:    tid,
		TimestampMs: 500,
		Text:        "older fetched",
	}, false)
	if len(mgr.messages[tid]) != maxMessagesPerChat+1 || mgr.messages[tid][0].ID != "m-0" {
		mgr.mu.Unlock()
		t.Fatalf("expected older fetched message to be kept at index 0, len=%d first=%+v", len(mgr.messages[tid]), mgr.messages[tid][0])
	}
	// A newer partial range must not overwrite HasMoreBefore=true.
	mgr.ingestTableLocked(&table.LSTable{
		LSInsertNewMessageRange: []*table.LSInsertNewMessageRange{
			{ThreadKey: tid, MinTimestampMs: 400000, MinMessageId: "m-400", HasMoreBefore: false},
		},
	}, false)
	hasMore := mgr.ranges[tid].HasMoreBefore
	mgr.mu.Unlock()
	if !hasMore {
		t.Fatal("expected newer partial range not to clobber HasMoreBefore")
	}
}
