package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// defaultGiphyAPIKey can be injected at build time via -ldflags "-X messenger-bb10/backend/internal/client.defaultGiphyAPIKey=...".
var defaultGiphyAPIKey = ""

var (
	giphyAPIBase      = "https://api.giphy.com/v1/gifs"
	giphyStickersBase = "https://api.giphy.com/v1/stickers"
)

// GifItem describes a GIPHY search or trending result cached locally for preview.
type GifItem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	PreviewPath string `json:"preview_path"`
	GifURL      string `json:"gif_url"`
}

type giphySearchResponse struct {
	Data []struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Images struct {
			FixedWidthSmallStill struct {
				URL string `json:"url"`
			} `json:"fixed_width_small_still"`
			FixedWidthStill struct {
				URL string `json:"url"`
			} `json:"fixed_width_still"`
			Downsized struct {
				URL string `json:"url"`
			} `json:"downsized"`
			FixedWidth struct {
				URL string `json:"url"`
			} `json:"fixed_width"`
		} `json:"images"`
	} `json:"data"`
}

func isAllowedGiphyHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "giphy.com" || strings.HasSuffix(h, ".giphy.com") || h == "127.0.0.1" || h == "localhost"
}

func sanitizeGifCacheID(id string) string {
	var b strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "item"
	}
	return b.String()
}

// SearchGifs queries GIPHY trending or search endpoints and caches still thumbnails locally.
func (m *Manager) SearchGifs(ctx context.Context, query, apiKey string, limit int) ([]GifItem, error) {
	return m.searchGiphyEndpoint(ctx, giphyAPIBase, "giphy_prev_", query, apiKey, limit)
}

// SearchStickers queries GIPHY sticker trending or search endpoints and caches still thumbnails locally.
func (m *Manager) SearchStickers(ctx context.Context, query, apiKey string, limit int) ([]GifItem, error) {
	return m.searchGiphyEndpoint(ctx, giphyStickersBase, "giphy_stk_", query, apiKey, limit)
}

func (m *Manager) searchGiphyEndpoint(ctx context.Context, apiBase, cachePrefix, query, apiKey string, limit int) ([]GifItem, error) {
	key := firstNonEmpty(strings.TrimSpace(apiKey), strings.TrimSpace(os.Getenv("GIPHY_API_KEY")), strings.TrimSpace(defaultGiphyAPIKey))
	if key == "" {
		return nil, fmt.Errorf("%w: GIPHY API key not configured", ErrBadInput)
	}
	if limit <= 0 {
		limit = 18
	} else if limit > 24 {
		limit = 24
	}

	q := strings.TrimSpace(query)
	var endpoint string
	if q == "" {
		endpoint = fmt.Sprintf("%s/trending?api_key=%s&limit=%d&rating=g", strings.TrimRight(apiBase, "/"), url.QueryEscape(key), limit)
	} else {
		endpoint = fmt.Sprintf("%s/search?api_key=%s&q=%s&limit=%d&rating=g", strings.TrimRight(apiBase, "/"), url.QueryEscape(key), url.QueryEscape(q), limit)
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := mediaHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("giphy status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	var parsed giphySearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode giphy: %w", err)
	}

	items := make([]GifItem, 0, len(parsed.Data))
	prevURLs := make([]string, 0, len(parsed.Data))
	for _, d := range parsed.Data {
		gifURL := firstNonEmpty(d.Images.Downsized.URL, d.Images.FixedWidth.URL)
		prevURL := firstNonEmpty(d.Images.FixedWidthSmallStill.URL, d.Images.FixedWidthStill.URL, gifURL)
		if d.ID == "" || gifURL == "" || prevURL == "" {
			continue
		}
		items = append(items, GifItem{
			ID:     d.ID,
			Title:  d.Title,
			GifURL: gifURL,
		})
		prevURLs = append(prevURLs, prevURL)
	}

	// Download still thumbnails concurrently (max 4 workers, 4s timeout each).
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range items {
		wg.Add(1)
		go func(idx int, pURL string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			dlCtx, dlCancel := context.WithTimeout(ctx, 4*time.Second)
			defer dlCancel()
			items[idx].PreviewPath = m.downloadHTTPImage(dlCtx, pURL, "image/jpeg", cachePrefix+sanitizeGifCacheID(items[idx].ID))
		}(i, prevURLs[i])
	}
	wg.Wait()

	out := make([]GifItem, 0, len(items))
	for _, it := range items {
		if it.PreviewPath != "" {
			out = append(out, it)
		}
	}
	return out, nil
}

// SendGifURL downloads a GIPHY GIF to local cache and sends it as media to threadID.
func (m *Manager) SendGifURL(ctx context.Context, threadID int64, gifURL string) (*Message, error) {
	raw := strings.TrimSpace(gifURL)
	if raw == "" {
		return nil, fmt.Errorf("%w: gif_url required", ErrBadInput)
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || !isAllowedGiphyHost(parsed.Hostname()) {
		return nil, fmt.Errorf("%w: invalid giphy url", ErrBadInput)
	}
	sum := sha256.Sum256([]byte(raw))
	cacheKey := "giphy_gif_" + hex.EncodeToString(sum[:8])
	localPath := m.downloadHTTPImage(ctx, raw, "image/gif", cacheKey)
	if localPath == "" {
		return nil, fmt.Errorf("download gif failed")
	}
	return m.SendMediaWithOptions(ctx, threadID, localPath, false, 0)
}
