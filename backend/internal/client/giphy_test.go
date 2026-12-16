package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestSearchGifsTrendingSearchAndMissingKey(t *testing.T) {
	mgr := newTestManager(t)

	// Clear env override for deterministic missing-key check
	origEnv := os.Getenv("GIPHY_API_KEY")
	_ = os.Setenv("GIPHY_API_KEY", "")
	defer func() { _ = os.Setenv("GIPHY_API_KEY", origEnv) }()

	origDefault := defaultGiphyAPIKey
	defaultGiphyAPIKey = ""
	defer func() { defaultGiphyAPIKey = origDefault }()

	if _, err := mgr.SearchGifs(context.Background(), "", "", 6); !errors.Is(err, ErrBadInput) {
		t.Fatalf("expected ErrBadInput when API key missing, got %v", err)
	}

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/gifs/trending", "/v1/gifs/search":
			if got := r.URL.Query().Get("api_key"); got != "test_key" {
				t.Fatalf("api_key = %q, want test_key", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{
					"id":    "abc123",
					"title": "Happy cat",
					"images": map[string]any{
						"fixed_width_small_still": map[string]string{"url": srv.URL + "/thumb.jpg"},
						"downsized":               map[string]string{"url": srv.URL + "/anim.gif"},
					},
				}},
			})
		case "/thumb.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xD9})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	origBase := giphyAPIBase
	giphyAPIBase = srv.URL + "/v1/gifs"
	defer func() { giphyAPIBase = origBase }()

	items, err := mgr.SearchGifs(context.Background(), "cat", "test_key", 6)
	if err != nil {
		t.Fatalf("SearchGifs: %v", err)
	}
	if len(items) != 1 || items[0].ID != "abc123" || items[0].PreviewPath == "" {
		t.Fatalf("unexpected gif items: %+v", items)
	}
	if _, err := os.Stat(items[0].PreviewPath); err != nil {
		t.Fatalf("expected cached preview file %q: %v", items[0].PreviewPath, err)
	}

	// Also reject non-giphy URL in SendGifURL
	if _, err := mgr.SendGifURL(context.Background(), 100, "https://example.com/bad.gif"); !errors.Is(err, ErrBadInput) {
		t.Fatalf("expected ErrBadInput for non-giphy URL, got %v", err)
	}
}
