package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestStoreSaveLoadClear(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested")
	s := New(dir)

	st, err := s.Load()
	if err != nil || st != nil {
		t.Fatalf("expected nil state on fresh dir, got st=%v err=%v", st, err)
	}

	in := &State{
		Cookies: map[string]string{
			"xs":     "secret-xs",
			"c_user": "100001",
			"datr":   "secret-datr",
		},
		UserID:        100001,
		UserName:      "Test User",
		HistoryDevice: []byte(`{"id":"dev1"}`),
	}
	if err := s.Save(in); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	info, err := os.Stat(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", perm)
	}

	got, err := s.Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	var devMap map[string]string
	if err := json.Unmarshal(got.HistoryDevice, &devMap); err != nil || devMap["id"] != "dev1" {
		t.Fatalf("HistoryDevice mismatch: raw=%q err=%v", string(got.HistoryDevice), err)
	}
	if got.UserID != in.UserID || got.UserName != in.UserName || got.Cookies["xs"] != "secret-xs" {
		t.Fatalf("loaded mismatch: %+v", got)
	}

	cacheIn := map[string]string{"hello": "world"}
	if err := s.SaveCache(cacheIn); err != nil {
		t.Fatalf("SaveCache failed: %v", err)
	}
	var cacheOut map[string]string
	ok, err := s.LoadCache(&cacheOut)
	if err != nil || !ok || cacheOut["hello"] != "world" {
		t.Fatalf("LoadCache mismatch: ok=%v out=%v err=%v", ok, cacheOut, err)
	}

	if err := s.Clear(); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	ok, err = s.LoadCache(&cacheOut)
	if err != nil || ok {
		t.Fatalf("expected no cache after Clear, got ok=%v err=%v", ok, err)
	}
	got, err = s.Load()
	if err != nil || got != nil {
		t.Fatalf("expected nil after Clear, got st=%v err=%v", got, err)
	}
}

func TestStoreProfilesSaveListLoadDelete(t *testing.T) {
	s := New(t.TempDir())
	if err := s.SaveProfile(&State{UserID: 200, UserName: "Bob", UserEmail: "bob@example.com", Platform: "MESSENGER_LITE"}); err != nil {
		t.Fatalf("SaveProfile 200: %v", err)
	}
	if err := s.SaveProfile(&State{UserID: 100, UserName: "Alice", UserEmail: "alice@example.com"}); err != nil {
		t.Fatalf("SaveProfile 100: %v", err)
	}

	list, err := s.ListProfiles()
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	if len(list) != 2 || list[0].UserID != 100 || list[1].UserID != 200 {
		t.Fatalf("unexpected profiles order: %+v", list)
	}

	loaded, err := s.LoadProfile(200)
	if err != nil || loaded == nil || loaded.Platform != "MESSENGER_LITE" {
		t.Fatalf("LoadProfile 200 mismatch: loaded=%+v err=%v", loaded, err)
	}

	if err := s.DeleteProfile(100); err != nil {
		t.Fatalf("DeleteProfile 100: %v", err)
	}
	list2, err := s.ListProfiles()
	if err != nil || len(list2) != 1 || list2[0].UserID != 200 {
		t.Fatalf("expected 1 profile left, got %+v err=%v", list2, err)
	}
}

func BenchmarkWriteAtomicJSON(b *testing.B) {
	dir := b.TempDir()
	path := filepath.Join(dir, "cache.json")
	payload := make(map[string][]map[string]any, 20)
	for t := 0; t < 20; t++ {
		msgs := make([]map[string]any, 100)
		for i := 0; i < 100; i++ {
			msgs[i] = map[string]any{
				"id":           "mid.sample_message_identifier",
				"sender_name":  "Alice",
				"text":         "Hello BlackBerry 10 MessengerX benchmark payload",
				"timestamp_ms": int64(1700000000000 + i),
			}
		}
		payload[string(rune('A'+t))] = msgs
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := writeAtomicJSON(path, payload, false); err != nil {
			b.Fatal(err)
		}
	}
}
