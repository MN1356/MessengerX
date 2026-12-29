package client

import (
	"testing"

	"go.mau.fi/mautrix-meta/pkg/messagix/table"
)

func TestThreadPreviewLink(t *testing.T) {
	m := newTestManager(t)
	const tid = 1234
	m.mu.Lock()
	defer m.mu.Unlock()
	th := &Thread{ID: tid, Snippet: "Article title", LastActivityMs: 123}
	m.threads[tid] = th
	msg := &Message{ID: "article", ThreadID: tid, TimestampMs: 123, LinkTitle: "Article title"}
	m.upsertMessageLocked(msg, true)
	check := func(want string) {
		t.Helper()
		if got := m.sortedThreadsLocked()[0].Snippet; got != want {
			t.Fatalf("list: got %q, want %q", got, want)
		}
		for i := len(m.events) - 1; i >= 0; i-- {
			if e := m.events[i]; e.Type == "thread_update" && e.Thread != nil {
				if e.Thread.Snippet != want {
					t.Fatalf("event: got %q, want %q", e.Thread.Snippet, want)
				}
				return
			}
		}
		t.Fatal("missing thread event")
	}
	check("[Link]")
	for _, v := range []struct{ raw, want string }{
		{"Article title", "[Link]"}, {"Lan: Article title", "Lan: [Link]"}, {"Lan reacted ❤️ to your message", "Lan reacted ❤️ to your message"}, {"Different message", "Different message"},
	} {
		m.events = nil
		m.ingestTableLocked(&table.LSTable{LSUpdateThreadSnippet: []*table.LSUpdateThreadSnippet{{ThreadKey: tid, Snippet: v.raw}}}, false)
		check(v.want)
	}
	if msg.LinkTitle != "Article title" || messageSnippet(msg) != "Article title" {
		t.Fatal("modified card or reply")
	}
}
func TestThreadPreviewPreservesCaption(t *testing.T) {
	m := newTestManager(t)
	const link = "https://example.org/story"
	th := &Thread{ID: 1, LastActivityMs: 42}
	msg := &Message{ThreadID: 1, TimestampMs: 42, LinkTitle: "Story", LinkURL: link}
	m.messages[1] = []*Message{msg}
	for _, tc := range []struct{ raw, text, want string }{
		{"Story", "Story", "[Link]"}, {"Story", link, "[Link]"}, {"Story", "read this", "read this"}, {link, link, "[Link]"}, {"read this " + link, "read this " + link, "read this " + link}, {"Normal message", "", "Normal message"},
	} {
		th.Snippet = tc.raw
		msg.Text = tc.text
		if got := m.threadPreviewLocked(th); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestThreadPreviewMediaTypes(t *testing.T) {
	m := newTestManager(t)
	thread := &Thread{ID: 3, LastActivityMs: 123}
	for _, test := range []struct {
		message Message
		raw     string
		want    string
	}{
		{Message{ImagePath: "photo.jpg", Text: "caption"}, "A: Sent a photo", "A: [Photo] caption"},
		{Message{ImagePath: "thumbnail.jpg", FileMime: "video/mp4"}, "[File]", "[Video]"},
		{Message{Kind: "gif", Text: "caption"}, "caption", "[GIF] caption"},
		{Message{Kind: "file", FileName: "report.pdf"}, "", "[File] report.pdf"},
		{Message{Kind: "voice", AudioDurationMs: 15000}, "Sent a voice message", "🎤 Voice message (0:15)"},
		{Message{Kind: "audio", FileName: "voice_note.ogg"}, "Sent a voice message", "🎤 Voice message"},
		{Message{Kind: "audio", FileName: "track.mp3"}, "Sent a file", "[File] track.mp3"},
		{Message{Kind: "file", FileName: "track.mp3", FileMime: "audio/mpeg"}, "Sent a file", "[File] track.mp3"},
		{Message{Kind: "sticker"}, "[Sticker]", "[Sticker]"},
		{Message{Kind: "location", Text: "Hà Nội"}, "Hà Nội", "[Location] Hà Nội"},
		{Message{Kind: "unsent", Text: "Message unsent"}, "", "Message unsent"},
		{Message{Kind: "audio", TimestampMs: 120}, "Sent a file", "Sent a file"},
	} {
		if test.message.TimestampMs == 0 {
			test.message.TimestampMs = 123
		}
		thread.Snippet = test.raw
		m.messages[3] = []*Message{&test.message}
		if got := m.threadPreviewLocked(thread); got != test.want {
			t.Errorf("from %q with kind %q: got %q, want %q", test.raw, test.message.Kind, got, test.want)
		}
	}
}
