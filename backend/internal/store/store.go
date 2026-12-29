package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// AccountSummary identifies a saved account profile on disk without exposing credentials.
type AccountSummary struct {
	UserID    int64  `json:"user_id"`
	UserName  string `json:"user_name"`
	UserEmail string `json:"user_email,omitempty"`
}

// State holds the persisted session cookies, E2EE history device, and basic account metadata.
type State struct {
	Cookies       map[string]string `json:"cookies"`
	Platform      string            `json:"platform,omitempty"`
	NativeSession json.RawMessage   `json:"native_session,omitempty"`
	LoginDevice   json.RawMessage   `json:"login_device,omitempty"`
	UserID        int64             `json:"user_id"`
	UserName      string            `json:"user_name"`
	UserEmail     string            `json:"user_email,omitempty"`
	UserUsername  string            `json:"user_username,omitempty"`
	HistoryDevice json.RawMessage   `json:"history_device,omitempty"`
}

// Store persists State and message cache atomically inside a directory.
type Store struct {
	dir       string
	path      string
	cachePath string
}

// New creates a Store rooted at dataDir.
func New(dataDir string) *Store {
	return &Store{
		dir:       dataDir,
		path:      filepath.Join(dataDir, "state.json"),
		cachePath: filepath.Join(dataDir, "cache.json"),
	}
}

// Dir returns the root directory of the store.
func (s *Store) Dir() string {
	return s.dir
}

// Load reads State from disk. Returns nil, nil if no state exists yet.
func (s *Store) Load() (*State, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read state: %w", err)
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("decode state: %w", err)
	}
	return &st, nil
}

// Save writes State atomically with 0600 permissions.
func (s *Store) Save(st *State) error {
	if st == nil {
		return errors.New("nil state")
	}
	return writeAtomicJSON(s.path, st, true)
}

// LoadCache decodes cached threads/messages into dst. Returns false, nil if no cache exists.
func (s *Store) LoadCache(dst any) (bool, error) {
	data, err := os.ReadFile(s.cachePath)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read cache: %w", err)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return false, fmt.Errorf("decode cache: %w", err)
	}
	return true, nil
}

// SaveCache writes cached threads/messages atomically with 0600 permissions.
func (s *Store) SaveCache(v any) error {
	return writeAtomicJSON(s.cachePath, v, false)
}

// Clear deletes persisted state and cache files if present.
func (s *Store) Clear() error {
	for _, p := range []string{s.path, s.cachePath} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func writeAtomicJSON(path string, v any, indent bool) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("mkdir data dir: %w", err)
	}
	f, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("open temp file: %w", err)
	}
	tmp := f.Name()
	bw := bufio.NewWriterSize(f, 32*1024)
	enc := json.NewEncoder(bw)
	if indent {
		enc.SetIndent("", "  ")
	}
	err = enc.Encode(v)
	if err == nil {
		err = bw.Flush()
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename file: %w", err)
	}
	if d, openErr := os.Open(dir); openErr == nil {
		_ = d.Sync() // directory fsync is unsupported on some QNX filesystems
		_ = d.Close()
	}
	return nil
}

func (s *Store) profilePath(userID int64) string {
	return filepath.Join(s.dir, "profiles", fmt.Sprintf("%d.json", userID))
}

// SaveProfile writes a per-user State snapshot to profiles/<user_id>.json with 0600 permissions.
func (s *Store) SaveProfile(st *State) error {
	if st == nil || st.UserID <= 0 {
		return nil
	}
	return writeAtomicJSON(s.profilePath(st.UserID), st, true)
}

// LoadProfile reads a saved per-user State snapshot, returning nil, nil if not found.
func (s *Store) LoadProfile(userID int64) (*State, error) {
	if userID <= 0 {
		return nil, nil
	}
	data, err := os.ReadFile(s.profilePath(userID))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read profile: %w", err)
	}
	var st State
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("decode profile: %w", err)
	}
	return &st, nil
}

// DeleteProfile removes a saved per-user profile snapshot if present.
func (s *Store) DeleteProfile(userID int64) error {
	if userID <= 0 {
		return nil
	}
	err := os.Remove(s.profilePath(userID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ListProfiles returns summaries of all saved account profiles sorted by name/ID.
func (s *Store) ListProfiles() ([]AccountSummary, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, "profiles"))
	if errors.Is(err, os.ErrNotExist) {
		return []AccountSummary{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read profiles dir: %w", err)
	}
	out := make([]AccountSummary, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, "profiles", e.Name()))
		if err != nil {
			continue
		}
		var st State
		if err := json.Unmarshal(data, &st); err != nil || st.UserID <= 0 {
			continue
		}
		out = append(out, AccountSummary{
			UserID:    st.UserID,
			UserName:  st.UserName,
			UserEmail: st.UserEmail,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UserName != out[j].UserName {
			return out[i].UserName < out[j].UserName
		}
		return out[i].UserID < out[j].UserID
	})
	return out, nil
}
