package client

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

func TestSyncTraceFlavor(t *testing.T) {
	if want := os.Getenv("EXPECT_TESTER_SYNC"); want != "" && (want == "1") != SyncTraceEnabled() {
		t.Fatal("wrong sync trace flavor")
	}
	m := newTestManager(t)
	var buf bytes.Buffer
	m.logger = zerolog.New(&buf)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m.RunSyncTrace(ctx)
	msg := &Message{ID: "private-message-id", ThreadID: 9876543210123456, Text: "private-message-text", SenderName: "private-sender"}
	m.mu.Lock()
	m.pushEventLocked(Event{Type: "message", Message: msg, Notify: true})
	m.mu.Unlock()
	if SyncTraceEnabled() {
		m.traceHistory("archive", msg.ThreadID)(nil, false, errors.New("private-token"))
		for _, part := range []string{"[SYNC_TRACE] tester enabled", "event queued", syncRef(msg.ID), "history end"} {
			if !strings.Contains(buf.String(), part) {
				t.Fatalf("missing %s", part)
			}
		}
	} else if strings.Contains(buf.String(), "SYNC_TRACE") {
		t.Fatal("normal build emitted tester data")
	}
	for _, part := range []string{"private-", "9876543210123456"} {
		if strings.Contains(buf.String(), part) {
			t.Fatal("private field exposed in trace")
		}
	}
}
