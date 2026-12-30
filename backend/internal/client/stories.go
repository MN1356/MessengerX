package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/go-querystring/query"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
)

const (
	storiesCacheTTL      = 3 * time.Minute
	storiesForceCooldown = 15 * time.Second
	storiesMaxBuckets    = 48
	storiesMaxCards      = 40
	storiesMaxWalkDepth  = 36
	storiesMaxPages      = 4
)

var (
	validStoryBucketIDRe = regexp.MustCompile(`^[A-Za-z0-9_=:.-]{1,180}$`)
	// Matches Relay compiled query parameter descriptors in Comet HTML/JS chunks:
	// e.g. id:"1234567890123456",metadata:{},name:"StoriesSuspenseNavigationPaneRootWithEntryPointPaginationQuery"
	storyDocIDNameRe  = regexp.MustCompile(`"id"\s*:\s*"(\d{10,24})".{0,400}?"name"\s*:\s*"([A-Za-z0-9_]*Stor(?:y|ies)[A-Za-z0-9_]*(?:Pagination|Tray|Bucket|Pane)[A-Za-z0-9_]*Query)"`)
	storyNameDocIDRe  = regexp.MustCompile(`"name"\s*:\s*"([A-Za-z0-9_]*Stor(?:y|ies)[A-Za-z0-9_]*(?:Pagination|Tray|Bucket|Pane)[A-Za-z0-9_]*Query)".{0,400}?"id"\s*:\s*"(\d{10,24})"`)
	storyJSParamRe    = regexp.MustCompile(`id\s*:\s*"(\d{10,24})".{0,320}?name\s*:\s*"([A-Za-z0-9_]*Stor(?:y|ies)[A-Za-z0-9_]*(?:Pagination|Tray|Bucket|Pane)[A-Za-z0-9_]*Query)"`)
	storyJSParamRevRe = regexp.MustCompile(`name\s*:\s*"([A-Za-z0-9_]*Stor(?:y|ies)[A-Za-z0-9_]*(?:Pagination|Tray|Bucket|Pane)[A-Za-z0-9_]*Query)".{0,320}?id\s*:\s*"(\d{10,24})"`)
	storyRelayDefRe   = regexp.MustCompile(`__d\("([A-Za-z0-9_]*Stor(?:y|ies)[A-Za-z0-9_]*(?:Pagination|Tray|Bucket|Pane)[A-Za-z0-9_]*Query)\$Parameters".{0,600}?id\s*:\s*"(\d{10,24})"`)
	storyRelayOpRe    = regexp.MustCompile(`__d\("([A-Za-z0-9_]*(?:Stor(?:y|ies)|Bucket)[A-Za-z0-9_]*)_facebookRelayOperation".{0,220}?exports\s*=\s*"(\d{10,24})"`)
	storyArgNameRe    = regexp.MustCompile(`kind\s*:\s*"LocalArgument"\s*,\s*name\s*:\s*"([A-Za-z0-9_]+)"`)
	storyLinkScriptRe = regexp.MustCompile(`(?:<link[^>]+as=["']script["'][^>]+href=|<script[^>]+src=)["'](https://static\.xx\.fbcdn\.net/rsrc\.php[^"']+\.js[^"']*)["']`)
	storyScriptURLRe  = regexp.MustCompile(`https:\\?/\\?/static\.xx\.fbcdn\.net\\?/rsrc\.php[^"'\s<>\\]+\.js[^"'\s<>\\]*`)
)

// StoryBucket represents one person's active Stories collection in the tray.
type StoryBucket struct {
	ID          string `json:"id"`
	OwnerID     int64  `json:"owner_id"`
	OwnerName   string `json:"owner_name"`
	AvatarPath  string `json:"avatar_path,omitempty"`
	PreviewPath string `json:"preview_path,omitempty"`
	PreviewText string `json:"preview_text,omitempty"`
	BgColor     string `json:"bg_color,omitempty"`
	CardCount   int    `json:"card_count"`
	UnseenCount int    `json:"unseen_count"`
	LatestTsMs  int64  `json:"latest_ts_ms"`
	IsSelf      bool   `json:"is_self"`
	HasUnseen   bool   `json:"has_unseen"`

	avatarURL  string
	previewURL string
	cards      []StoryCard
}

// StoryPreviewInfo carries a hydrated tile preview (photo/video poster or text card).
type StoryPreviewInfo struct {
	BucketID    string `json:"bucket_id"`
	PreviewPath string `json:"preview_path,omitempty"`
	PreviewText string `json:"preview_text,omitempty"`
	BgColor     string `json:"bg_color,omitempty"`
	CardCount   int    `json:"card_count,omitempty"`
}

// StoryCard represents a single photo, video, or text/note story slide.
type StoryCard struct {
	ID          string `json:"id"`
	BucketID    string `json:"bucket_id"`
	OwnerID     int64  `json:"owner_id"`
	OwnerName   string `json:"owner_name"`
	MediaType   string `json:"media_type"` // "photo" | "video" | "text"
	ImagePath   string `json:"image_path,omitempty"`
	VideoPath   string `json:"video_path,omitempty"`
	HasVideo    bool   `json:"has_video,omitempty"`
	Caption     string `json:"caption,omitempty"`
	BgColor     string `json:"bg_color,omitempty"`
	CreatedTsMs int64  `json:"created_ts_ms"`
	ExpiresTsMs int64  `json:"expires_ts_ms,omitempty"`
	DurationMs  int64  `json:"duration_ms,omitempty"`
	Seen        bool   `json:"seen"`

	imageURL string
	videoURL string
}

type storyBucketCache struct {
	bucket    StoryBucket
	cards     []StoryCard
	fetchedAt time.Time
	full      bool
}

type storyPaginationInfo struct {
	endCursor   string
	hasNextPage bool
	sourceKey   string
	containerID string
}

type storyRelayQuery struct {
	docID        string
	friendlyName string
	argNames     []string
}

type storyParseStats struct {
	jsonScripts int
	totalCards  int
	pagination  storyPaginationInfo
	matchedKeys []string
	emptyCards  []string
}

func (m *Manager) resetStoriesCache() {
	m.storiesMu.Lock()
	m.storiesCache = nil
	m.storiesFetchedAt = time.Time{}
	m.storyBuckets = nil
	m.storiesPageDocID = ""
	m.storiesPageQueryName = ""
	m.storiesPageArgNames = nil
	m.storiesMu.Unlock()
}

// Stories returns the user's Facebook/Messenger Stories tray using the active
// messagix web cookie session. Only fetches on-demand (never polled in background).
func (m *Manager) Stories(ctx context.Context, force bool) ([]StoryBucket, error) {
	m.mu.RLock()
	loggedIn := m.loggedIn
	cli := m.cli
	selfID := m.userID
	gen := m.sessionGen
	m.mu.RUnlock()
	if !loggedIn || cli == nil {
		return nil, ErrNotLoggedIn
	}
	httpCli := cli.GetHTTP()
	if httpCli == nil {
		return nil, ErrNotConnected
	}

	m.storiesMu.Lock()
	now := time.Now()
	if !m.storiesFetchedAt.IsZero() && len(m.storiesCache) > 0 {
		age := now.Sub(m.storiesFetchedAt)
		if (!force && age < storiesCacheTTL) || (force && age < storiesForceCooldown) {
			out := cloneStoryBuckets(m.storiesCache)
			m.storiesMu.Unlock()
			return out, nil
		}
	}
	m.storiesMu.Unlock()

	baseURL := strings.TrimRight(cli.GetEndpoint("base_url"), "/")
	if baseURL == "" {
		baseURL = "https://web.facebook.com"
	}

	mergedMap := make(map[string]*StoryBucket)
	mergedOrder := make([]string, 0, 32)
	addMerged := func(list []StoryBucket) int {
		added := 0
		for i := range list {
			b := &list[i]
			if existing, ok := mergedMap[b.ID]; ok {
				mergeStoryBucket(existing, b)
			} else if len(mergedOrder) < storiesMaxBuckets {
				cp := *b
				cp.cards = cloneStoryCards(b.cards)
				mergedMap[b.ID] = &cp
				mergedOrder = append(mergedOrder, b.ID)
				added++
			}
		}
		return added
	}

	// Fetch /stories/ first (full Stories navigation pane + pagination cursor),
	// then merge with / (home feed tray carries preview thumbnails & extra buckets).
	var storiesHTML, homeHTML []byte
	var pageInfo storyPaginationInfo
	var lastErr error

	if body, err := m.fetchFacebookDocument(ctx, httpCli, baseURL+"/stories/"); err != nil {
		lastErr = err
		m.logger.Warn().Err(err).Msg("[Stories] /stories/ fetch failed")
	} else {
		storiesHTML = body
		parsed, stats := parseStoriesFromHTML(body, selfID)
		addMerged(parsed)
		if stats.pagination.hasNextPage && stats.pagination.endCursor != "" {
			pageInfo = stats.pagination
		}
		m.logger.Info().
			Str("url", baseURL+"/stories/").
			Int("html_bytes", len(body)).
			Int("buckets", len(parsed)).
			Int("cards", stats.totalCards).
			Bool("has_next_page", stats.pagination.hasNextPage).
			Str("cursor_key", stats.pagination.sourceKey).
			Msg("[Stories] tray parsed")
	}

	// Only fall back to the 5 MB home page when /stories/ yielded 0 buckets.
	if ctx.Err() == nil && len(mergedOrder) == 0 {
		if body, err := m.fetchFacebookDocument(ctx, httpCli, baseURL+"/"); err != nil {
			if lastErr == nil {
				lastErr = err
			}
			m.logger.Warn().Err(err).Msg("[Stories] / fetch failed")
		} else {
			homeHTML = body
			parsed, stats := parseStoriesFromHTML(body, selfID)
			addMerged(parsed)
			if !pageInfo.hasNextPage && stats.pagination.hasNextPage && stats.pagination.endCursor != "" {
				pageInfo = stats.pagination
			}
			m.logger.Info().
				Str("url", baseURL+"/").
				Int("html_bytes", len(body)).
				Int("buckets", len(parsed)).
				Int("cards", stats.totalCards).
				Bool("has_next_page", stats.pagination.hasNextPage).
				Msg("[Stories] home tray parsed")
		}
	}

	// Paginate remaining Stories pages via auto-discovered Relay GraphQL doc_id.
	if ctx.Err() == nil && pageInfo.hasNextPage && pageInfo.endCursor != "" && len(mergedOrder) < storiesMaxBuckets {
		q := m.discoverStoriesPaginationQuery(ctx, httpCli, storiesHTML, homeHTML)
		if q.docID != "" {
			baseVars := extractInitialStoryVariables(storiesHTML, homeHTML)
			cursor := pageInfo.endCursor
			containerID := pageInfo.containerID
			seenCursors := map[string]bool{cursor: true}
			for page := 1; page <= storiesMaxPages && cursor != "" && len(mergedOrder) < storiesMaxBuckets && ctx.Err() == nil; page++ {
				nextBuckets, nextPage, err := m.fetchStoriesGraphQLPage(ctx, httpCli, baseURL, q, baseVars, containerID, cursor, selfID)
				if err != nil {
					m.logger.Warn().Err(err).Str("query", q.friendlyName).Int("page", page).Msg("[Stories] GraphQL pagination failed")
					break
				}
				added := addMerged(nextBuckets)
				m.logger.Info().
					Str("query", q.friendlyName).
					Int("page", page).
					Int("got", len(nextBuckets)).
					Int("added", added).
					Int("total", len(mergedOrder)).
					Bool("has_next", nextPage.hasNextPage).
					Msg("[Stories] GraphQL page fetched")
				if !nextPage.hasNextPage || nextPage.endCursor == "" || seenCursors[nextPage.endCursor] || added == 0 {
					break
				}
				cursor = nextPage.endCursor
				seenCursors[cursor] = true
			}
		}
	}

	buckets := make([]StoryBucket, 0, len(mergedOrder))
	for _, id := range mergedOrder {
		buckets = append(buckets, *mergedMap[id])
	}
	sortStoryBuckets(buckets)
	if len(buckets) == 0 && lastErr != nil {
		return nil, lastErr
	}

	m.mu.RLock()
	for i := range buckets {
		if buckets[i].OwnerName == "" && buckets[i].OwnerID > 0 {
			buckets[i].OwnerName = m.contacts[buckets[i].OwnerID]
		}
		if buckets[i].OwnerName == "" && buckets[i].IsSelf && m.userName != "" {
			buckets[i].OwnerName = m.userName
		}
		if buckets[i].avatarURL == "" && buckets[i].OwnerID > 0 {
			if urls := m.contactAvatars[buckets[i].OwnerID]; len(urls) > 0 {
				buckets[i].avatarURL = urls[0]
			}
		}
	}
	m.mu.RUnlock()

	m.prefetchStoryBucketThumbs(ctx, gen, buckets)

	m.storiesMu.Lock()
	m.storiesCache = cloneStoryBuckets(buckets)
	m.storiesFetchedAt = time.Now()
	if m.storyBuckets == nil {
		m.storyBuckets = make(map[string]*storyBucketCache)
	}
	for _, b := range buckets {
		existing := m.storyBuckets[b.ID]
		if existing != nil && existing.full && time.Since(existing.fetchedAt) < storiesCacheTTL {
			existing.bucket = b
			continue
		}
		cardsCopy := cloneStoryCards(b.cards)
		m.storyBuckets[b.ID] = &storyBucketCache{
			bucket:    b,
			cards:     cardsCopy,
			fetchedAt: time.Now(),
			full:      storyCardsHavePayload(cardsCopy) && (b.CardCount == 0 || len(cardsCopy) >= b.CardCount),
		}
	}
	out := cloneStoryBuckets(m.storiesCache)
	m.storiesMu.Unlock()
	return out, nil
}

// StoryBucketCards returns all story slides for a specific bucket ID, fetching
// the dedicated /stories/<bucketID>/ SSR page when needed and downloading
// slide preview images locally so BB10 Cascades can display them directly.
func (m *Manager) StoryBucketCards(ctx context.Context, bucketID string, force bool) (*StoryBucket, []StoryCard, error) {
	bucketID = strings.TrimSpace(bucketID)
	if !validStoryBucketIDRe.MatchString(bucketID) {
		return nil, nil, fmt.Errorf("%w: invalid story bucket id", ErrBadInput)
	}
	m.mu.RLock()
	loggedIn := m.loggedIn
	cli := m.cli
	selfID := m.userID
	gen := m.sessionGen
	m.mu.RUnlock()
	if !loggedIn || cli == nil {
		return nil, nil, ErrNotLoggedIn
	}
	httpCli := cli.GetHTTP()
	if httpCli == nil {
		return nil, nil, ErrNotConnected
	}

	m.storiesMu.Lock()
	cached := m.storyBuckets[bucketID]
	var bucket StoryBucket
	var cards []StoryCard
	needFetch := true
	if cached != nil {
		bucket = cached.bucket
		cards = cloneStoryCards(cached.cards)
		age := time.Since(cached.fetchedAt)
		if cached.full && ((!force && age < storiesCacheTTL) || (force && age < storiesForceCooldown)) {
			needFetch = false
		}
	}
	m.storiesMu.Unlock()

	if needFetch {
		baseURL := strings.TrimRight(cli.GetEndpoint("base_url"), "/")
		if baseURL == "" {
			baseURL = "https://web.facebook.com"
		}
		pageURL := baseURL + "/stories/" + url.PathEscape(bucketID) + "/"
		body, err := m.fetchFacebookDocument(ctx, httpCli, pageURL)
		if err != nil {
			if len(cards) == 0 {
				return nil, nil, err
			}
			m.logger.Warn().Err(err).Str("bucket_id", bucketID).Msg("[Stories] bucket fetch failed, using tray cache")
		} else {
			parsedBuckets, stats := parseStoriesFromHTML(body, selfID)
			ev := m.logger.Info().
				Str("bucket_id", bucketID).
				Int("html_bytes", len(body)).
				Int("buckets", len(parsedBuckets)).
				Int("cards", stats.totalCards)
			if len(stats.emptyCards) > 0 {
				ev.Strs("empty_card_keys", stats.emptyCards)
			}
			ev.Msg("[Stories] bucket page parsed")
			if matched := findMatchingBucket(parsedBuckets, bucketID); matched != nil {
				if matched.OwnerName == "" {
					matched.OwnerName = bucket.OwnerName
				}
				if matched.OwnerID == 0 {
					matched.OwnerID = bucket.OwnerID
				}
				if matched.AvatarPath == "" {
					matched.AvatarPath = bucket.AvatarPath
				}
				if matched.avatarURL == "" {
					matched.avatarURL = bucket.avatarURL
				}
				bucket = *matched
				if len(matched.cards) > 0 {
					cards = matched.cards
				}
			} else if len(cards) == 0 && len(parsedBuckets) > 0 && len(parsedBuckets[0].cards) > 0 {
				bucket = parsedBuckets[0]
				cards = parsedBuckets[0].cards
			}
		}
	}

	if bucket.ID == "" {
		bucket.ID = bucketID
	}
	for i := range cards {
		if cards[i].BucketID == "" {
			cards[i].BucketID = bucket.ID
		}
		if cards[i].OwnerID == 0 {
			cards[i].OwnerID = bucket.OwnerID
		}
		if cards[i].OwnerName == "" {
			cards[i].OwnerName = bucket.OwnerName
		}
	}

	m.prefetchStoryCardImages(ctx, gen, cards)

	if bucket.CardCount < len(cards) {
		bucket.CardCount = len(cards)
	}

	m.storiesMu.Lock()
	if m.storyBuckets == nil {
		m.storyBuckets = make(map[string]*storyBucketCache)
	}
	if len(cards) > 0 {
		if cards[0].ImagePath != "" {
			bucket.PreviewPath = cards[0].ImagePath
		} else if cards[0].MediaType == "text" && cards[0].Caption != "" {
			bucket.PreviewText = cards[0].Caption
			bucket.BgColor = cards[0].BgColor
		}
	}
	m.storyBuckets[bucketID] = &storyBucketCache{
		bucket:    bucket,
		cards:     cloneStoryCards(cards),
		fetchedAt: time.Now(),
		full:      storyCardsHavePayload(cards),
	}
	for i := range m.storiesCache {
		if m.storiesCache[i].ID == bucketID {
			if bucket.PreviewPath != "" {
				m.storiesCache[i].PreviewPath = bucket.PreviewPath
			}
			if bucket.PreviewText != "" {
				m.storiesCache[i].PreviewText = bucket.PreviewText
			}
			if bucket.BgColor != "" {
				m.storiesCache[i].BgColor = bucket.BgColor
			}
			if bucket.CardCount > m.storiesCache[i].CardCount {
				m.storiesCache[i].CardCount = bucket.CardCount
			}
			break
		}
	}
	m.storiesMu.Unlock()

	return &bucket, cloneStoryCards(cards), nil
}

// HydrateStoryPreviews fetches the first-card preview image (or text card snippet)
// for a small batch of buckets (<=6) so grid tiles show real Story previews instead
// of avatar fallbacks, and warms the bucket cache for instant Story opens.
func (m *Manager) HydrateStoryPreviews(ctx context.Context, bucketIDs []string) ([]StoryPreviewInfo, error) {
	m.mu.RLock()
	loggedIn := m.loggedIn
	m.mu.RUnlock()
	if !loggedIn {
		return nil, ErrNotLoggedIn
	}
	clean := make([]string, 0, len(bucketIDs))
	seen := make(map[string]bool)
	for _, raw := range bucketIDs {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] || !validStoryBucketIDRe.MatchString(id) {
			continue
		}
		seen[id] = true
		clean = append(clean, id)
		if len(clean) >= 6 {
			break
		}
	}
	if len(clean) == 0 {
		return []StoryPreviewInfo{}, nil
	}

	results := make([]StoryPreviewInfo, len(clean))
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for i, bid := range clean {
		idx, bucketID := i, bid
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			b, cards, err := m.StoryBucketCards(ctx, bucketID, false)
			if err != nil {
				return
			}
			info := StoryPreviewInfo{BucketID: bucketID}
			if b != nil {
				info.PreviewPath = b.PreviewPath
				info.PreviewText = b.PreviewText
				info.BgColor = b.BgColor
				info.CardCount = b.CardCount
			}
			if len(cards) > 0 {
				if info.CardCount < len(cards) {
					info.CardCount = len(cards)
				}
				if info.PreviewPath == "" {
					for _, c := range cards {
						if c.ImagePath != "" {
							info.PreviewPath = c.ImagePath
							break
						}
					}
				}
				if info.PreviewPath == "" && info.PreviewText == "" && cards[0].Caption != "" {
					info.PreviewText = cards[0].Caption
					info.BgColor = cards[0].BgColor
				}
			}
			results[idx] = info
		}()
	}
	wg.Wait()

	out := make([]StoryPreviewInfo, 0, len(results))
	for _, r := range results {
		if r.BucketID != "" && (r.PreviewPath != "" || r.PreviewText != "") {
			out = append(out, r)
		}
	}
	return out, nil
}

// DownloadStoryMedia downloads a specific story slide's image and/or progressive MP4
// video into the local media cache so BB10 MediaPlayer can play it locally.
func (m *Manager) DownloadStoryMedia(ctx context.Context, bucketID, cardID string) (*StoryCard, error) {
	bucketID = strings.TrimSpace(bucketID)
	cardID = strings.TrimSpace(cardID)
	if !validStoryBucketIDRe.MatchString(bucketID) || cardID == "" {
		return nil, fmt.Errorf("%w: invalid story bucket or card id", ErrBadInput)
	}
	m.mu.RLock()
	loggedIn := m.loggedIn
	gen := m.sessionGen
	m.mu.RUnlock()
	if !loggedIn {
		return nil, ErrNotLoggedIn
	}

	m.storiesMu.Lock()
	cached := m.storyBuckets[bucketID]
	var target *StoryCard
	targetIdx := -1
	if cached != nil {
		for i := range cached.cards {
			if cached.cards[i].ID == cardID {
				cp := cached.cards[i]
				target = &cp
				targetIdx = i
				break
			}
		}
	}
	m.storiesMu.Unlock()

	if target == nil {
		if _, cards, err := m.StoryBucketCards(ctx, bucketID, false); err == nil {
			for i := range cards {
				if cards[i].ID == cardID {
					cp := cards[i]
					target = &cp
					targetIdx = i
					break
				}
			}
		}
	}
	if target == nil {
		return nil, fmt.Errorf("%w: story card not found", ErrThreadNotFound)
	}

	dlCtx := m.downloadContext(ctx, gen, target.OwnerID, "story-"+cardID)
	if target.ImagePath == "" && target.imageURL != "" {
		if p := m.downloadHTTPImage(dlCtx, target.imageURL, "image/jpeg", "st-img-"+cardID); p != "" {
			target.ImagePath = p
		}
	}
	if target.VideoPath == "" && target.videoURL != "" {
		if p := m.downloadHTTPFile(dlCtx, target.videoURL, "story_"+cardID+".mp4", "video/mp4", "st-vid-"+cardID); p != "" {
			target.VideoPath = p
		}
	}

	m.storiesMu.Lock()
	if c := m.storyBuckets[bucketID]; c != nil && targetIdx >= 0 && targetIdx < len(c.cards) && c.cards[targetIdx].ID == cardID {
		c.cards[targetIdx].ImagePath = target.ImagePath
		c.cards[targetIdx].VideoPath = target.VideoPath
	}
	m.storiesMu.Unlock()
	return target, nil
}

func (m *Manager) discoverStoriesPaginationQuery(ctx context.Context, httpCli *httpclient.HTTPClient, htmlDocs ...[]byte) storyRelayQuery {
	m.storiesMu.Lock()
	cached := storyRelayQuery{docID: m.storiesPageDocID, friendlyName: m.storiesPageQueryName, argNames: m.storiesPageArgNames}
	m.storiesMu.Unlock()
	if cached.docID != "" {
		return cached
	}

	// 1. Check inline HTML scripts first (0 extra HTTP requests).
	for _, doc := range htmlDocs {
		if q := findStoriesPaginationQueryInBytes(doc); q.docID != "" {
			m.cacheStoriesPaginationQuery(q)
			return q
		}
	}

	// 2. Use Comet's embedded compMap -> rsrcMap inside HTML to pinpoint the exact
	// Stories Relay JS bundle(s) without downloading random unrelated scripts.
	jsURLs := extractTargetedStoryJSURLs(htmlDocs...)
	if len(jsURLs) == 0 {
		seen := make(map[string]bool)
		for _, doc := range htmlDocs {
			if len(doc) == 0 {
				continue
			}
			for _, raw := range storyScriptURLRe.FindAll(doc, 80) {
				u := strings.ReplaceAll(string(raw), `\/`, `/`)
				if !seen[u] {
					seen[u] = true
					jsURLs = append(jsURLs, u)
				}
			}
		}
	}
	if len(jsURLs) > 60 {
		jsURLs = jsURLs[:60]
	}

	type jsRes struct {
		q     storyRelayQuery
		names []string
	}
	scanCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	sem := make(chan struct{}, 8)
	resCh := make(chan jsRes, len(jsURLs))
	var wg sync.WaitGroup
	for _, u := range jsURLs {
		jsURL := u
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-scanCtx.Done():
				return
			}
			defer func() { <-sem }()
			if scanCtx.Err() != nil {
				return
			}
			_, body, err := httpCli.MakeRequest(scanCtx, jsURL, "GET", nil, nil, types.NONE)
			if err != nil || len(body) == 0 {
				return
			}
			q, names := findStoriesPaginationQueryDetailed(body)
			if q.docID != "" {
				q.argNames = extractRelayArgNames(body, q.friendlyName)
			}
			if q.docID != "" || len(names) > 0 {
				resCh <- jsRes{q: q, names: names}
				if q.docID != "" && scorePaginationQueryName(q.friendlyName) >= 90 {
					cancel()
				}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(resCh)
	}()

	var best storyRelayQuery
	seenNames := make(map[string]struct{})
	for r := range resCh {
		for _, n := range r.names {
			seenNames[n] = struct{}{}
		}
		if r.q.docID != "" {
			if best.docID == "" || scorePaginationQueryName(r.q.friendlyName) > scorePaginationQueryName(best.friendlyName) {
				best = r.q
			}
		}
	}
	var allNames []string
	for n := range seenNames {
		allNames = append(allNames, n)
	}
	sort.Strings(allNames)
	if len(allNames) > 12 {
		allNames = allNames[:12]
	}
	if best.docID != "" {
		m.cacheStoriesPaginationQuery(best)
		m.logger.Info().Str("query", best.friendlyName).Str("doc_id", best.docID).Strs("args", best.argNames).Msg("[Stories] discovered pagination doc_id")
	} else {
		m.logger.Info().Int("scanned_js", len(jsURLs)).Strs("ops", allNames).Msg("[Stories] no pagination doc_id found in preloaded JS")
	}
	return best
}

func (m *Manager) cacheStoriesPaginationQuery(q storyRelayQuery) {
	m.storiesMu.Lock()
	m.storiesPageDocID = q.docID
	m.storiesPageQueryName = q.friendlyName
	m.storiesPageArgNames = append([]string(nil), q.argNames...)
	m.storiesMu.Unlock()
}

func findStoriesPaginationQueryInBytes(data []byte) storyRelayQuery {
	q, _ := findStoriesPaginationQueryDetailed(data)
	return q
}

func findStoriesPaginationQueryDetailed(data []byte) (storyRelayQuery, []string) {
	if len(data) == 0 {
		return storyRelayQuery{}, nil
	}
	var best storyRelayQuery
	var ops []string
	seenOp := make(map[string]bool)
	consider := func(docID, name string) {
		if docID == "" || name == "" {
			return
		}
		if !seenOp[name] {
			seenOp[name] = true
			ops = append(ops, name)
		}
		sc := scorePaginationQueryName(name)
		if sc < 50 {
			return
		}
		if best.docID == "" || sc > scorePaginationQueryName(best.friendlyName) {
			best = storyRelayQuery{docID: docID, friendlyName: name}
		}
	}
	for _, re := range []*regexp.Regexp{storyDocIDNameRe, storyJSParamRe} {
		for _, m := range re.FindAllSubmatch(data, 16) {
			if len(m) == 3 {
				consider(string(m[1]), string(m[2]))
			}
		}
	}
	for _, re := range []*regexp.Regexp{storyNameDocIDRe, storyJSParamRevRe, storyRelayDefRe, storyRelayOpRe} {
		for _, m := range re.FindAllSubmatch(data, 32) {
			if len(m) == 3 {
				consider(string(m[2]), string(m[1]))
			}
		}
	}
	return best, ops
}

// extractTargetedStoryJSURLs collects active page JS bundles (<link as="script">
// and <script src="...">) first, since Comet's main Stories tray/pane Relay
// operations live in the active page bundles rather than lazy compMap dialogs.
func extractTargetedStoryJSURLs(htmlDocs ...[]byte) []string {
	seenURL := make(map[string]bool)
	out := make([]string, 0, 64)
	addURL := func(u string) {
		u = strings.ReplaceAll(strings.TrimSpace(u), "&amp;", "&")
		if u == "" || seenURL[u] {
			return
		}
		seenURL[u] = true
		out = append(out, u)
	}
	for _, doc := range htmlDocs {
		if len(doc) == 0 {
			continue
		}
		for _, m := range storyLinkScriptRe.FindAllSubmatch(doc, 80) {
			if len(m) == 2 {
				addURL(string(m[1]))
			}
		}
	}
	// Fallback: also include compMap entries specifically referencing tray/pane/buckets pagination.
	rsrcURLs := make(map[string]string)
	targetKeys := make(map[string]int)
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 14 || v == nil {
			return
		}
		switch node := v.(type) {
		case map[string]any:
			if rm := asMap(node["rsrcMap"]); rm != nil {
				for key, entry := range rm {
					em := asMap(entry)
					if em == nil || asString(em["type"]) != "js" {
						continue
					}
					if src := firstValidHTTPURL(asString(em["src"])); src != "" {
						rsrcURLs[key] = src
					}
				}
			}
			if cm := asMap(node["compMap"]); cm != nil {
				for modName, entry := range cm {
					low := strings.ToLower(modName)
					if !strings.Contains(low, "stor") || !(strings.Contains(low, "tray") || strings.Contains(low, "pane") || strings.Contains(low, "bucket") || strings.Contains(low, "pagination")) {
						continue
					}
					if strings.Contains(low, "picker") || strings.Contains(low, "settings") || strings.Contains(low, "archive") || strings.Contains(low, "muted") {
						continue
					}
					em := asMap(entry)
					if em == nil {
						continue
					}
					for _, rk := range asSlice(em["r"]) {
						if k := asString(rk); k != "" {
							targetKeys[k] = 1
						}
					}
				}
			}
			for _, val := range node {
				walk(val, depth+1)
			}
		case []any:
			for _, item := range node {
				walk(item, depth+1)
			}
		}
	}
	for _, doc := range htmlDocs {
		if len(doc) == 0 {
			continue
		}
		for _, raw := range extractJSONScripts(doc) {
			if !bytes.Contains(raw, []byte("rsrcMap")) && !bytes.Contains(raw, []byte("compMap")) {
				continue
			}
			var root any
			if json.Unmarshal(raw, &root) == nil {
				walk(root, 0)
			}
		}
	}
	for key := range targetKeys {
		if u := rsrcURLs[key]; u != "" {
			addURL(u)
		}
	}
	return out
}

func scorePaginationQueryName(name string) int {
	low := strings.ToLower(name)
	for _, bad := range []string{"avatar", "picker", "feedback", "search", "comment", "reaction", "sticker", "music", "archive", "highlight", "viewerlist", "seenby", "reply", "mute"} {
		if strings.Contains(low, bad) {
			return -100
		}
	}
	score := 0
	if strings.Contains(low, "pagination") {
		score += 50
	}
	if strings.Contains(low, "tray") || strings.Contains(low, "navigationpane") || strings.Contains(low, "buckets") || strings.Contains(low, "bucket") {
		score += 40
	}
	if strings.Contains(low, "stories") {
		score += 10
	}
	return score
}

func (m *Manager) fetchStoriesGraphQLPage(
	ctx context.Context,
	httpCli *httpclient.HTTPClient,
	baseURL string,
	q storyRelayQuery,
	baseVars map[string]any,
	containerID string,
	cursor string,
	selfID int64,
) ([]StoryBucket, storyPaginationInfo, error) {
	vars := make(map[string]any, len(baseVars)+16)
	for k, v := range baseVars {
		vars[k] = v
	}
	vars["cursor"] = cursor
	vars["bucketsCursor"] = cursor
	vars["after"] = cursor
	vars["count"] = 16
	vars["bucketsCount"] = 16
	vars["first"] = 16
	if containerID != "" {
		vars["id"] = containerID
	} else if _, ok := vars["id"]; !ok && selfID > 0 {
		vars["id"] = strconv.FormatInt(selfID, 10)
	}
	if _, ok := vars["hideSelfBucket"]; !ok {
		vars["hideSelfBucket"] = false
	}
	if _, ok := vars["isFbNotesIncluded"]; !ok {
		vars["isFbNotesIncluded"] = true
	}
	if _, ok := vars["pinnedIDs"]; !ok {
		vars["pinnedIDs"] = []string{}
	}
	if _, ok := vars["showNavPane"]; !ok {
		vars["showNavPane"] = true
	}
	if _, ok := vars["scale"]; !ok {
		vars["scale"] = 2
	}
	if _, ok := vars["blur"]; !ok {
		vars["blur"] = 10
	}
	if _, ok := vars["shouldDefer"]; !ok {
		vars["shouldDefer"] = false
	}
	if _, ok := vars["shouldDeferLoad"]; !ok {
		vars["shouldDeferLoad"] = false
	}
	if _, ok := vars["useDefaultActor"]; !ok {
		vars["useDefaultActor"] = false
	}
	if _, ok := vars["feedLocation"]; !ok {
		vars["feedLocation"] = "STORIES_VIEWER"
	}
	// Ensure every declared LocalArgument from Relay's .graphql definition has a value.
	for _, arg := range q.argNames {
		if _, exists := vars[arg]; exists {
			continue
		}
		low := strings.ToLower(arg)
		switch {
		case strings.Contains(low, "cursor") || low == "after":
			vars[arg] = cursor
		case strings.Contains(low, "count") || low == "first":
			vars[arg] = 16
		case strings.Contains(low, "scale"):
			vars[arg] = 2
		case strings.Contains(low, "blur"):
			vars[arg] = 10
		case strings.HasSuffix(low, "ids"):
			vars[arg] = []string{}
		case strings.HasPrefix(low, "is") || strings.HasPrefix(low, "should") || strings.HasPrefix(low, "use") || strings.HasPrefix(low, "enable") || strings.HasPrefix(low, "has") || strings.HasPrefix(low, "include") || strings.HasPrefix(low, "hide") || strings.HasPrefix(low, "show"):
			vars[arg] = false
		case strings.Contains(low, "userid") || low == "actorid":
			if selfID > 0 {
				vars[arg] = strconv.FormatInt(selfID, 10)
			}
		}
	}
	vBytes, err := json.Marshal(vars)
	if err != nil {
		return nil, storyPaginationInfo{}, err
	}
	payload := httpCli.NewHTTPQuery()
	payload.FbAPICallerClass = "RelayModern"
	payload.FbAPIReqFriendlyName = q.friendlyName
	payload.Variables = string(vBytes)
	payload.ServerTimestamps = "true"
	payload.DocID = q.docID

	form, err := query.Values(payload)
	if err != nil {
		return nil, storyPaginationInfo{}, err
	}
	headers := httpCli.BuildHeaders(true, false)
	headers.Set("x-fb-friendly-name", q.friendlyName)
	headers.Set("sec-fetch-dest", "empty")
	headers.Set("sec-fetch-mode", "cors")
	headers.Set("sec-fetch-site", "same-origin")
	headers.Set("origin", baseURL)
	headers.Set("referer", baseURL+"/stories/")

	reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	_, respBody, err := httpCli.MakeRequest(reqCtx, baseURL+"/api/graphql/", "POST", headers, []byte(form.Encode()), types.FORM)
	if err != nil {
		return nil, storyPaginationInfo{}, err
	}
	respBody = bytes.TrimPrefix(respBody, httpclient.AntiJSPrefix)

	bucketMap := make(map[string]*StoryBucket)
	bucketOrder := make([]string, 0, 16)
	matchedKeys := make(map[string]struct{})
	var nextPage storyPaginationInfo
	addBucket := func(b *StoryBucket) {
		if b == nil || b.ID == "" {
			return
		}
		if existing, ok := bucketMap[b.ID]; ok {
			mergeStoryBucket(existing, b)
		} else if len(bucketOrder) < storiesMaxBuckets {
			cp := *b
			cp.cards = cloneStoryCards(b.cards)
			bucketMap[b.ID] = &cp
			bucketOrder = append(bucketOrder, b.ID)
		}
	}

	var gqlErrMsg string
	for _, line := range bytes.Split(respBody, []byte("\n")) {
		chunk := bytes.TrimSpace(line)
		if len(chunk) < 2 || chunk[0] != '{' {
			continue
		}
		var root any
		if json.Unmarshal(chunk, &root) != nil {
			continue
		}
		if gqlErrMsg == "" {
			if rm := asMap(root); rm != nil {
				if errs := asSlice(rm["errors"]); len(errs) > 0 {
					if em := asMap(errs[0]); em != nil {
						gqlErrMsg = firstNonEmpty(asString(em["message"]), asString(em["summary"]))
					}
				}
				if gqlErrMsg == "" {
					if desc := asString(rm["errorDescription"]); desc != "" {
						gqlErrMsg = desc
					}
				}
			}
		}
		walkStoriesJSON(root, 0, selfID, addBucket, matchedKeys, &nextPage)
	}

	out := finalizeParsedBuckets(bucketMap, bucketOrder, nil)
	if len(out) == 0 && gqlErrMsg != "" {
		m.logger.Warn().Str("query", q.friendlyName).Str("gql_err", gqlErrMsg).Strs("args", q.argNames).Msg("[Stories] GraphQL page schema error")
	}
	return out, nextPage, nil
}

func extractRelayArgNames(jsBody []byte, queryName string) []string {
	if len(jsBody) == 0 || queryName == "" {
		return nil
	}
	needle := []byte(`__d("` + queryName + `.graphql"`)
	idx := bytes.Index(jsBody, needle)
	if idx < 0 {
		return nil
	}
	end := idx + 8192
	if end > len(jsBody) {
		end = len(jsBody)
	}
	chunk := jsBody[idx:end]
	seen := make(map[string]bool)
	var out []string
	for _, m := range storyArgNameRe.FindAllSubmatch(chunk, 48) {
		if len(m) == 2 {
			name := string(m[1])
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	sort.Strings(out)
	return out
}

// extractInitialStoryVariables extracts the Relay query variables map already
// embedded in /stories/ SSR HTML (RelayPrefetchedStreamCache) so pagination
// passes the exact same Comet feature flags without hardcoding them.
func extractInitialStoryVariables(htmlDocs ...[]byte) map[string]any {
	out := make(map[string]any)
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 14 || v == nil {
			return
		}
		switch node := v.(type) {
		case map[string]any:
			if vars := asMap(node["variables"]); vars != nil {
				// Only merge variables maps that look like Stories queries.
				looksStories := false
				for k := range vars {
					low := strings.ToLower(k)
					if strings.Contains(low, "bucket") || strings.Contains(low, "stor") || low == "blur" || low == "initialbucketid" || low == "feedlocation" {
						looksStories = true
						break
					}
				}
				if looksStories {
					for k, val := range vars {
						if _, exists := out[k]; !exists {
							out[k] = val
						}
					}
				}
			}
			for _, val := range node {
				walk(val, depth+1)
			}
		case []any:
			for _, item := range node {
				walk(item, depth+1)
			}
		}
	}
	for _, doc := range htmlDocs {
		if len(doc) == 0 {
			continue
		}
		for _, raw := range extractJSONScripts(doc) {
			if !bytes.Contains(raw, []byte(`"variables"`)) {
				continue
			}
			if !bytes.Contains(raw, []byte("Stories")) && !bytes.Contains(raw, []byte("bucket")) {
				continue
			}
			var root any
			if json.Unmarshal(raw, &root) == nil {
				walk(root, 0)
			}
		}
	}
	return out
}

func (m *Manager) fetchFacebookDocument(ctx context.Context, httpCli *httpclient.HTTPClient, pageURL string) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	headers := httpCli.BuildHeaders(true, true)
	_, body, err := httpCli.MakeRequest(reqCtx, pageURL, "GET", headers, nil, types.NONE)
	if err != nil {
		return nil, err
	}
	return body, nil
}

func (m *Manager) prefetchStoryBucketThumbs(ctx context.Context, gen uint64, buckets []StoryBucket) {
	if len(buckets) == 0 {
		return
	}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	limit := len(buckets)
	if limit > 36 {
		limit = 36
	}
	for i := 0; i < limit; i++ {
		idx := i
		if buckets[idx].avatarURL == "" && buckets[idx].previewURL == "" {
			continue
		}
		wg.Add(1)
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Done()
			break
		}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			dlCtx := m.downloadContext(ctx, gen, buckets[idx].OwnerID, "st-b-"+buckets[idx].ID)
			if buckets[idx].avatarURL != "" {
				if p := m.downloadHTTPImage(dlCtx, buckets[idx].avatarURL, "image/jpeg", "st-av-"+strconv.FormatInt(buckets[idx].OwnerID, 10)+"-"+buckets[idx].ID); p != "" {
					buckets[idx].AvatarPath = p
				}
			}
			if buckets[idx].previewURL != "" {
				if p := m.downloadHTTPImage(dlCtx, buckets[idx].previewURL, "image/jpeg", "st-prev-"+buckets[idx].ID); p != "" {
					buckets[idx].PreviewPath = p
				}
			}
		}()
	}
	wg.Wait()
}

func (m *Manager) prefetchStoryCardImages(ctx context.Context, gen uint64, cards []StoryCard) {
	if len(cards) == 0 {
		return
	}
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	limit := len(cards)
	if limit > 12 {
		limit = 12
	}
	for i := 0; i < limit; i++ {
		idx := i
		if cards[idx].ImagePath != "" || cards[idx].imageURL == "" {
			continue
		}
		wg.Add(1)
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			wg.Done()
			break
		}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			dlCtx := m.downloadContext(ctx, gen, cards[idx].OwnerID, "st-c-"+cards[idx].ID)
			if p := m.downloadHTTPImage(dlCtx, cards[idx].imageURL, "image/jpeg", "st-img-"+cards[idx].ID); p != "" {
				cards[idx].ImagePath = p
			}
		}()
	}
	wg.Wait()
}

func cloneStoryBuckets(in []StoryBucket) []StoryBucket {
	if len(in) == 0 {
		return []StoryBucket{}
	}
	out := make([]StoryBucket, len(in))
	copy(out, in)
	for i := range out {
		out[i].cards = nil
	}
	return out
}

func storyCardsHavePayload(cards []StoryCard) bool {
	if len(cards) == 0 {
		return false
	}
	for _, c := range cards {
		if c.imageURL == "" && c.ImagePath == "" && c.videoURL == "" && c.VideoPath == "" && c.Caption == "" {
			return false
		}
	}
	return true
}

func cloneStoryCards(in []StoryCard) []StoryCard {
	if len(in) == 0 {
		return []StoryCard{}
	}
	out := make([]StoryCard, len(in))
	copy(out, in)
	return out
}

func findMatchingBucket(buckets []StoryBucket, bucketID string) *StoryBucket {
	for i := range buckets {
		if buckets[i].ID == bucketID {
			cp := buckets[i]
			cp.cards = cloneStoryCards(buckets[i].cards)
			return &cp
		}
	}
	return nil
}

// extractJSONScripts extracts raw JSON payloads from <script type="application/json"...> tags.
func extractJSONScripts(htmlBytes []byte) [][]byte {
	var out [][]byte
	lower := bytes.ToLower(htmlBytes)
	pos := 0
	for {
		idx := bytes.Index(lower[pos:], []byte("<script"))
		if idx < 0 {
			break
		}
		tagStart := pos + idx
		tagEnd := bytes.IndexByte(htmlBytes[tagStart:], '>')
		if tagEnd < 0 {
			break
		}
		openTag := lower[tagStart : tagStart+tagEnd+1]
		contentStart := tagStart + tagEnd + 1
		closeIdx := bytes.Index(lower[contentStart:], []byte("</script>"))
		if closeIdx < 0 {
			break
		}
		contentEnd := contentStart + closeIdx
		pos = contentEnd + len("</script>")
		if !bytes.Contains(openTag, []byte("application/json")) {
			continue
		}
		chunk := bytes.TrimSpace(htmlBytes[contentStart:contentEnd])
		if len(chunk) > 2 && (chunk[0] == '{' || chunk[0] == '[') {
			out = append(out, chunk)
		}
	}
	return out
}

func parseStoriesFromHTML(htmlBytes []byte, selfID int64) ([]StoryBucket, storyParseStats) {
	scripts := extractJSONScripts(htmlBytes)
	stats := storyParseStats{jsonScripts: len(scripts)}
	bucketMap := make(map[string]*StoryBucket)
	bucketOrder := make([]string, 0, 24)
	matchedKeySet := make(map[string]struct{})

	addBucket := func(b *StoryBucket) {
		if b == nil || b.ID == "" {
			return
		}
		existing, ok := bucketMap[b.ID]
		if !ok {
			if len(bucketOrder) >= storiesMaxBuckets {
				return
			}
			cp := *b
			cp.cards = cloneStoryCards(b.cards)
			bucketMap[b.ID] = &cp
			bucketOrder = append(bucketOrder, b.ID)
			return
		}
		mergeStoryBucket(existing, b)
	}

	for _, raw := range scripts {
		if !bytes.Contains(raw, []byte("story_bucket_owner")) &&
			!bytes.Contains(raw, []byte("unified_stories")) &&
			!bytes.Contains(raw, []byte("stories_tray")) &&
			!bytes.Contains(raw, []byte("StoryBucket")) {
			continue
		}
		var root any
		if err := json.Unmarshal(raw, &root); err != nil {
			continue
		}
		walkStoriesJSON(root, 0, selfID, addBucket, matchedKeySet, &stats.pagination)
	}

	out := finalizeParsedBuckets(bucketMap, bucketOrder, &stats)
	for k := range matchedKeySet {
		stats.matchedKeys = append(stats.matchedKeys, k)
	}
	sort.Strings(stats.matchedKeys)
	return out, stats
}

func finalizeParsedBuckets(bucketMap map[string]*StoryBucket, bucketOrder []string, stats *storyParseStats) []StoryBucket {
	out := make([]StoryBucket, 0, len(bucketOrder))
	for _, id := range bucketOrder {
		b := bucketMap[id]
		if b == nil {
			continue
		}
		// Skip empty viewer self-shell ("Add to story" with 0 cards) and anonymous shells.
		if b.IsSelf && b.CardCount == 0 && len(b.cards) == 0 && b.previewURL == "" {
			continue
		}
		if b.OwnerID == 0 && b.OwnerName == "" && len(b.cards) == 0 {
			continue
		}
		if b.CardCount < len(b.cards) {
			b.CardCount = len(b.cards)
		}
		if len(b.cards) > 0 {
			unseen := 0
			for _, c := range b.cards {
				if !c.Seen {
					unseen++
				}
				if c.CreatedTsMs > b.LatestTsMs {
					b.LatestTsMs = c.CreatedTsMs
				}
				if b.previewURL == "" && c.imageURL != "" {
					b.previewURL = c.imageURL
				}
			}
			if unseen > 0 {
				b.UnseenCount = unseen
				b.HasUnseen = true
			}
		}
		if b.UnseenCount > 0 {
			b.HasUnseen = true
		}
		if stats != nil {
			stats.totalCards += len(b.cards)
		}
		out = append(out, *b)
	}
	sortStoryBuckets(out)
	return out
}

func sortStoryBuckets(out []StoryBucket) {
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsSelf != out[j].IsSelf {
			return out[i].IsSelf
		}
		if out[i].HasUnseen != out[j].HasUnseen {
			return out[i].HasUnseen
		}
		return out[i].LatestTsMs > out[j].LatestTsMs
	})
}

func walkStoriesJSON(v any, depth int, selfID int64, addBucket func(*StoryBucket), matchedKeys map[string]struct{}, pageInfo *storyPaginationInfo) {
	if depth > storiesMaxWalkDepth || v == nil {
		return
	}
	switch node := v.(type) {
	case map[string]any:
		if looksLikeStoryBucket(node) {
			if b := parseStoryBucketNode(node, selfID); b != nil {
				matchedKeys["bucket_node"] = struct{}{}
				addBucket(b)
			}
		}
		for k, val := range node {
			if k == "unified_stories_buckets" || k == "stories_tray" || k == "unified_stories_with_notes" || k == "unified_stories" {
				matchedKeys[k] = struct{}{}
				if pageInfo != nil && (k == "unified_stories_buckets" || k == "stories_tray") {
					if m := asMap(val); m != nil {
						if pi := asMap(m["page_info"]); pi != nil {
							ec := asString(pi["end_cursor"])
							hn, _ := pi["has_next_page"].(bool)
							if hn && ec != "" && (!pageInfo.hasNextPage || pageInfo.endCursor == "" || k == "unified_stories_buckets") {
								pageInfo.hasNextPage = true
								pageInfo.endCursor = ec
								pageInfo.sourceKey = k
								if pid := asString(node["id"]); pid != "" {
									pageInfo.containerID = pid
								}
							}
						}
					}
				}
			}
			walkStoriesJSON(val, depth+1, selfID, addBucket, matchedKeys, pageInfo)
		}
	case []any:
		for _, item := range node {
			walkStoriesJSON(item, depth+1, selfID, addBucket, matchedKeys, pageInfo)
		}
	}
}

func looksLikeStoryBucket(m map[string]any) bool {
	if asString(m["id"]) == "" {
		return false
	}
	if _, hasOwner := m["story_bucket_owner"]; hasOwner {
		return true
	}
	if tn := asString(m["__typename"]); strings.Contains(tn, "StoryBucket") {
		return true
	}
	_, hasUnified := m["unified_stories"]
	_, hasUnifiedNotes := m["unified_stories_with_notes"]
	_, hasFirst := m["first_story_to_show"]
	_, hasLatest := m["latest_card"]
	if hasUnified || hasUnifiedNotes || hasFirst || hasLatest {
		if _, hasOwner := m["owner"]; hasOwner {
			return true
		}
		if hasUnified || hasUnifiedNotes {
			return true
		}
	}
	return false
}

func extractOwnerAvatarURL(owner map[string]any) string {
	if owner == nil {
		return ""
	}
	for _, k := range []string{"profile_picture", "profilePicture", "picture", "avatar", "image"} {
		if obj := asMap(owner[k]); obj != nil {
			if u := firstValidHTTPURL(asString(obj["uri"]), asString(obj["url"])); u != "" {
				return u
			}
		}
	}
	if u := firstValidHTTPURL(asString(owner["profile_pic_uri"]), asString(owner["profile_picture_uri"])); u != "" {
		return u
	}
	for k, val := range owner {
		low := strings.ToLower(k)
		if !strings.Contains(low, "pic") && !strings.Contains(low, "avatar") && !strings.Contains(low, "photo") {
			continue
		}
		if s := firstValidHTTPURL(asString(val)); s != "" {
			return s
		}
		if obj := asMap(val); obj != nil {
			if u := firstValidHTTPURL(asString(obj["uri"]), asString(obj["url"])); u != "" {
				return u
			}
		}
	}
	return ""
}

func parseStoryBucketNode(m map[string]any, selfID int64) *StoryBucket {
	id := asString(m["id"])
	if id == "" || !validStoryBucketIDRe.MatchString(id) {
		return nil
	}
	b := &StoryBucket{ID: id}

	owner := asMap(m["story_bucket_owner"])
	if owner == nil {
		owner = asMap(m["owner"])
	}
	if owner == nil {
		owner = asMap(m["story_owner"])
	}
	if owner != nil {
		b.OwnerID = parseInt64Any(owner["id"])
		b.OwnerName = firstNonEmpty(asString(owner["name"]), asString(owner["short_name"]))
		b.avatarURL = extractOwnerAvatarURL(owner)
	}
	if selfID > 0 && b.OwnerID == selfID {
		b.IsSelf = true
	}
	if seenByViewer, ok := m["is_bucket_seen_by_viewer"].(bool); ok {
		b.HasUnseen = !seenByViewer
	}
	if seenState := strings.ToUpper(asString(m["story_bucket_seen_state"])); seenState != "" {
		b.HasUnseen = seenState == "UNSEEN" || seenState == "PARTIALLY_SEEN"
	}

	for _, tk := range []string{"story_thumbnail", "preview_image", "thumbnail"} {
		if thumb := asMap(m[tk]); thumb != nil {
			if u := firstValidHTTPURL(asString(thumb["uri"]), asString(thumb["url"])); u != "" {
				b.previewURL = u
				break
			}
		}
	}

	cardMap := make(map[string]int)
	appendCard := func(c *StoryCard, rawNode map[string]any) {
		if c == nil || c.ID == "" {
			return
		}
		if b.avatarURL == "" && rawNode != nil {
			if actors := asSlice(rawNode["actors"]); len(actors) > 0 {
				if act := asMap(actors[0]); act != nil {
					if u := extractOwnerAvatarURL(act); u != "" {
						b.avatarURL = u
					}
					if b.OwnerID == 0 {
						b.OwnerID = parseInt64Any(act["id"])
					}
					if b.OwnerName == "" {
						b.OwnerName = firstNonEmpty(asString(act["name"]), asString(act["short_name"]))
					}
				}
			}
		}
		if c.BucketID == "" {
			c.BucketID = b.ID
		}
		if c.OwnerID == 0 {
			c.OwnerID = b.OwnerID
		}
		if c.OwnerName == "" {
			c.OwnerName = b.OwnerName
		}
		if idx, exists := cardMap[c.ID]; exists {
			mergeStoryCard(&b.cards[idx], c)
			return
		}
		if len(b.cards) >= storiesMaxCards {
			return
		}
		cardMap[c.ID] = len(b.cards)
		b.cards = append(b.cards, *c)
	}

	ingestConn := func(conn map[string]any) {
		if conn == nil {
			return
		}
		if cnt := int(parseInt64Any(conn["count"])); cnt > b.CardCount {
			b.CardCount = cnt
		}
		for _, edge := range asSlice(conn["edges"]) {
			em := asMap(edge)
			if em == nil {
				continue
			}
			if node := asMap(em["node"]); node != nil {
				appendCard(parseStoryCardNode(node, b.ID, b.OwnerID, b.OwnerName), node)
			}
		}
		for _, item := range asSlice(conn["nodes"]) {
			if node := asMap(item); node != nil {
				appendCard(parseStoryCardNode(node, b.ID, b.OwnerID, b.OwnerName), node)
			}
		}
	}

	ingestConn(asMap(m["unified_stories"]))
	ingestConn(asMap(m["unified_stories_with_notes"]))
	if first := asMap(m["first_story_to_show"]); first != nil {
		appendCard(parseStoryCardNode(first, b.ID, b.OwnerID, b.OwnerName), first)
	}
	if latest := asMap(m["latest_card"]); latest != nil {
		appendCard(parseStoryCardNode(latest, b.ID, b.OwnerID, b.OwnerName), latest)
	}
	for _, c := range b.cards {
		if c.CreatedTsMs > b.LatestTsMs {
			b.LatestTsMs = c.CreatedTsMs
		}
		if b.previewURL == "" && c.imageURL != "" {
			b.previewURL = c.imageURL
		}
	}
	return b
}

func parseStoryCardNode(m map[string]any, bucketID string, ownerID int64, ownerName string) *StoryCard {
	id := asString(m["id"])
	if id == "" {
		return nil
	}
	c := &StoryCard{
		ID:          id,
		BucketID:    bucketID,
		OwnerID:     ownerID,
		OwnerName:   ownerName,
		MediaType:   "photo",
		CreatedTsMs: normalizeStoryTsMs(parseInt64Any(m["creation_time"])),
		ExpiresTsMs: normalizeStoryTsMs(parseInt64Any(m["expiration_time"])),
	}
	if seenMap := asMap(m["story_card_seen_state"]); seenMap != nil {
		if seen, ok := seenMap["is_seen_by_viewer"].(bool); ok {
			c.Seen = seen
		}
	}
	if seen, ok := m["is_seen_by_viewer"].(bool); ok {
		c.Seen = seen
	}

	// Extract direct text/note caption & background color across text stories and notes.
	c.Caption = firstNonEmpty(
		extractStoryTextField(m["message"]),
		extractStoryTextField(m["text_with_entities"]),
		extractStoryTextField(m["story_message"]),
		extractStoryTextField(m["note_text"]),
		extractStoryTextField(m["lightweight_status_text"]),
		extractStoryTextField(m["text"]),
		extractStoryTextField(m["body"]),
		extractStoryTextField(m["description"]),
	)
	if tfm := asMap(m["text_format_metadata"]); tfm != nil {
		if bg := asString(tfm["background_color"]); bg != "" {
			c.BgColor = normalizeStoryHexColor(bg)
		}
		if c.imageURL == "" {
			if bgImg := asMap(tfm["background_image"]); bgImg != nil {
				c.imageURL = firstValidHTTPURL(asString(bgImg["uri"]))
			}
		}
	}
	if bg := asString(m["background_color"]); bg != "" && c.BgColor == "" {
		c.BgColor = normalizeStoryHexColor(bg)
	}
	if sdb := asMap(m["story_default_background"]); sdb != nil {
		if c.BgColor == "" {
			c.BgColor = normalizeStoryHexColor(asString(sdb["color"]))
		}
		if c.imageURL == "" {
			if img := asMap(sdb["image"]); img != nil {
				c.imageURL = firstValidHTTPURL(asString(img["uri"]))
			}
		}
	}
	if sci := asMap(m["story_card_info"]); sci != nil {
		if c.Caption == "" {
			c.Caption = firstNonEmpty(
				extractStoryTextField(sci["text"]),
				extractStoryTextField(sci["message"]),
				extractStoryTextField(sci["note_text"]),
			)
		}
		if c.BgColor == "" {
			c.BgColor = normalizeStoryHexColor(asString(sci["background_color"]))
		}
	}

	// 1. Direct attachments & subattachments (photos, videos, shared posts).
	for _, attRaw := range asSlice(m["attachments"]) {
		extractStoryAttachmentInto(asMap(attRaw), c)
	}

	// 2. Reshared / attached posts & overlays (shared feed posts, reels, text stickers).
	if attStory := asMap(m["attached_story"]); attStory != nil {
		if c.Caption == "" {
			c.Caption = extractStoryTextField(attStory["message"])
		}
		for _, attRaw := range asSlice(attStory["attachments"]) {
			extractStoryAttachmentInto(asMap(attRaw), c)
		}
	}
	for _, ovRaw := range asSlice(m["story_overlays"]) {
		ov := asMap(ovRaw)
		if ov == nil {
			continue
		}
		if c.Caption == "" {
			c.Caption = firstNonEmpty(
				extractStoryTextField(ov["text"]),
				extractStoryTextField(ov["message"]),
				extractStoryTextField(ov["overlay_text"]),
			)
		}
		for _, subKey := range []string{"reshared_story", "shared_story", "attached_story", "post", "story"} {
			if sub := asMap(ov[subKey]); sub != nil {
				if c.Caption == "" {
					c.Caption = extractStoryTextField(sub["message"])
				}
				for _, attRaw := range asSlice(sub["attachments"]) {
					extractStoryAttachmentInto(asMap(attRaw), c)
				}
			}
		}
	}

	if c.imageURL == "" {
		if preview := asMap(m["previewImage"]); preview != nil {
			c.imageURL = firstValidHTTPURL(asString(preview["uri"]))
		}
	}

	// 3. Bounded deep fallback for nested Comet shared-post / note structures when
	// standard paths yielded no image, video, or caption yet.
	if c.imageURL == "" && c.videoURL == "" {
		findNestedStoryPayload(m, 0, c)
	}
	if c.Caption == "" {
		if txt := findNestedStoryText(m, 0); txt != "" {
			c.Caption = txt
		}
	}

	if c.videoURL != "" {
		c.MediaType = "video"
		c.HasVideo = true
	} else if c.imageURL == "" {
		if c.Caption != "" || c.BgColor != "" {
			c.MediaType = "text"
		}
	}
	return c
}

func extractStoryAttachmentInto(att map[string]any, c *StoryCard) {
	if att == nil || c == nil {
		return
	}
	if media := asMap(att["media"]); media != nil {
		extractStoryMediaInto(media, c)
	}
	for _, subRaw := range asSlice(att["subattachments"]) {
		extractStoryAttachmentInto(asMap(subRaw), c)
	}
	if sub := asMap(att["all_subattachments"]); sub != nil {
		for _, item := range asSlice(sub["nodes"]) {
			extractStoryAttachmentInto(asMap(item), c)
		}
	}
	if target := asMap(att["target"]); target != nil {
		if media := asMap(target["media"]); media != nil {
			extractStoryMediaInto(media, c)
		}
		for _, subRaw := range asSlice(target["attachments"]) {
			extractStoryAttachmentInto(asMap(subRaw), c)
		}
		if c.Caption == "" {
			c.Caption = firstNonEmpty(
				extractStoryTextField(target["message"]),
				extractStoryTextField(target["title"]),
			)
		}
	}
	for _, siRaw := range asSlice(att["style_infos"]) {
		si := asMap(siRaw)
		if si == nil {
			continue
		}
		if attStory := asMap(si["attached_story"]); attStory != nil {
			if c.Caption == "" {
				c.Caption = extractStoryTextField(attStory["message"])
			}
			for _, subRaw := range asSlice(attStory["attachments"]) {
				extractStoryAttachmentInto(asMap(subRaw), c)
			}
		}
	}
	if c.Caption == "" {
		c.Caption = firstNonEmpty(
			extractStoryTextField(att["title_with_entities"]),
			extractStoryTextField(att["description"]),
			extractStoryTextField(att["title"]),
		)
	}
}

func extractStoryMediaInto(media map[string]any, c *StoryCard) {
	if media == nil || c == nil {
		return
	}
	tn := asString(media["__typename"])
	if c.imageURL == "" {
		c.imageURL = extractStoryMediaImageURL(media)
	}
	if c.videoURL == "" {
		c.videoURL = extractStoryMediaVideoURL(media)
	}
	if durMs := parseInt64Any(media["playable_duration_in_ms"]); durMs > 0 && c.DurationMs == 0 {
		c.DurationMs = durMs
	} else if durSec := parseFloat64Any(media["length_in_second"]); durSec > 0 && c.DurationMs == 0 {
		c.DurationMs = int64(durSec * 1000)
	}
	if c.videoURL != "" || strings.Contains(strings.ToLower(tn), "video") {
		c.MediaType = "video"
		c.HasVideo = c.videoURL != ""
	}
	if c.Caption == "" {
		if capText := strings.TrimSpace(asString(media["accessibility_caption"])); capText != "" && c.imageURL == "" && c.videoURL == "" {
			c.Caption = capText
		}
	}
}

var skipStoryMediaWalkKeys = map[string]bool{
	"story_bucket_owner": true,
	"owner":              true,
	"story_owner":        true,
	"actors":             true,
	"actor":              true,
	"profile_picture":    true,
	"profilePicture":     true,
	"viewer":             true,
	"feedback":           true,
	"reactors":           true,
	"seen_by":            true,
}

func findNestedStoryPayload(v any, depth int, c *StoryCard) {
	if depth > 14 || v == nil || (c.imageURL != "" && c.videoURL != "") {
		return
	}
	switch node := v.(type) {
	case map[string]any:
		if c.videoURL == "" {
			if u := extractStoryMediaVideoURL(node); u != "" {
				c.videoURL = u
			}
		}
		if c.imageURL == "" {
			if u := extractStoryMediaImageURL(node); u != "" {
				c.imageURL = u
			}
		}
		if c.BgColor == "" {
			if bg := asString(node["background_color"]); bg != "" {
				c.BgColor = normalizeStoryHexColor(bg)
			}
		}
		for k, val := range node {
			if skipStoryMediaWalkKeys[k] {
				continue
			}
			findNestedStoryPayload(val, depth+1, c)
		}
	case []any:
		for _, item := range node {
			findNestedStoryPayload(item, depth+1, c)
		}
	}
}

func findNestedStoryText(v any, depth int) string {
	if depth > 10 || v == nil {
		return ""
	}
	switch node := v.(type) {
	case map[string]any:
		for _, k := range []string{"note_text", "lightweight_status_text", "story_text", "story_message", "text_with_entities", "overlay_text", "message"} {
			if txt := extractStoryTextField(node[k]); txt != "" {
				return txt
			}
		}
		for k, val := range node {
			if skipStoryMediaWalkKeys[k] || k == "story_card_seen_state" || k == "unified_stories" {
				continue
			}
			if txt := findNestedStoryText(val, depth+1); txt != "" {
				return txt
			}
		}
	case []any:
		for _, item := range node {
			if txt := findNestedStoryText(item, depth+1); txt != "" {
				return txt
			}
		}
	}
	return ""
}

func extractStoryTextField(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	if m := asMap(v); m != nil {
		if s := strings.TrimSpace(asString(m["text"])); s != "" {
			return s
		}
		if s := strings.TrimSpace(asString(m["body"])); s != "" {
			return s
		}
	}
	return ""
}

func extractStoryMediaImageURL(media map[string]any) string {
	for _, key := range []string{
		"image", "photo_image", "image_high", "full_width_image",
		"previewImage", "preview_image", "large_share_image",
		"fallback_image", "thumbnailImage", "thumbnail_image", "satp_image",
	} {
		if obj := asMap(media[key]); obj != nil {
			if u := firstValidHTTPURL(asString(obj["uri"]), asString(obj["url"])); u != "" {
				return u
			}
		}
	}
	if pref := asMap(media["preferred_thumbnail"]); pref != nil {
		if img := asMap(pref["image"]); img != nil {
			if u := firstValidHTTPURL(asString(img["uri"])); u != "" {
				return u
			}
		}
	}
	return ""
}

// extractStoryMediaVideoURL picks a progressive muxed MP4 (audio+video in one file)
// so BB10 MediaPlayer plays with sound. Prefers SD over HD for fast BB10 playback.
func extractStoryMediaVideoURL(media map[string]any) string {
	if vdrf := asMap(media["videoDeliveryResponseFragment"]); vdrf != nil {
		if res := asMap(vdrf["videoDeliveryResponseResult"]); res != nil {
			var sdURL, hdURL, anyURL string
			for _, item := range asSlice(res["progressive_urls"]) {
				pm := asMap(item)
				if pm == nil {
					continue
				}
				u := firstValidHTTPURL(asString(pm["progressive_url"]))
				if u == "" {
					continue
				}
				if anyURL == "" {
					anyURL = u
				}
				meta := asMap(pm["metadata"])
				q := strings.ToUpper(asString(meta["quality"]))
				if q == "SD" && sdURL == "" {
					sdURL = u
				} else if q == "HD" && hdURL == "" {
					hdURL = u
				}
			}
			if u := firstNonEmpty(sdURL, hdURL, anyURL); u != "" {
				return u
			}
		}
	}
	if legacy := asMap(media["videoDeliveryLegacyFields"]); legacy != nil {
		if u := firstValidHTTPURL(asString(legacy["browser_native_sd_url"]), asString(legacy["browser_native_hd_url"])); u != "" {
			return u
		}
	}
	return firstValidHTTPURL(
		asString(media["browser_native_sd_url"]),
		asString(media["playable_url"]),
		asString(media["browser_native_hd_url"]),
		asString(media["playable_url_quality_hd"]),
	)
}

func mergeStoryBucket(dst, src *StoryBucket) {
	if dst.OwnerID == 0 && src.OwnerID > 0 {
		dst.OwnerID = src.OwnerID
	}
	if dst.OwnerName == "" && src.OwnerName != "" {
		dst.OwnerName = src.OwnerName
	}
	if dst.avatarURL == "" && src.avatarURL != "" {
		dst.avatarURL = src.avatarURL
	}
	if dst.previewURL == "" && src.previewURL != "" {
		dst.previewURL = src.previewURL
	}
	if src.CardCount > dst.CardCount {
		dst.CardCount = src.CardCount
	}
	if src.LatestTsMs > dst.LatestTsMs {
		dst.LatestTsMs = src.LatestTsMs
	}
	if src.IsSelf {
		dst.IsSelf = true
	}
	if src.HasUnseen {
		dst.HasUnseen = true
	}
	if len(src.cards) > 0 {
		idxMap := make(map[string]int, len(dst.cards))
		for i, c := range dst.cards {
			idxMap[c.ID] = i
		}
		for i := range src.cards {
			sc := &src.cards[i]
			if idx, ok := idxMap[sc.ID]; ok {
				mergeStoryCard(&dst.cards[idx], sc)
			} else if len(dst.cards) < storiesMaxCards {
				idxMap[sc.ID] = len(dst.cards)
				dst.cards = append(dst.cards, *sc)
			}
		}
	}
}

func mergeStoryCard(dst, src *StoryCard) {
	if dst.imageURL == "" && src.imageURL != "" {
		dst.imageURL = src.imageURL
	}
	if dst.videoURL == "" && src.videoURL != "" {
		dst.videoURL = src.videoURL
		dst.HasVideo = true
		dst.MediaType = "video"
	}
	if dst.Caption == "" && src.Caption != "" {
		dst.Caption = src.Caption
	}
	if dst.BgColor == "" && src.BgColor != "" {
		dst.BgColor = src.BgColor
	}
	if dst.CreatedTsMs == 0 && src.CreatedTsMs > 0 {
		dst.CreatedTsMs = src.CreatedTsMs
	}
	if dst.ExpiresTsMs == 0 && src.ExpiresTsMs > 0 {
		dst.ExpiresTsMs = src.ExpiresTsMs
	}
	if dst.DurationMs == 0 && src.DurationMs > 0 {
		dst.DurationMs = src.DurationMs
	}
	if dst.OwnerID == 0 && src.OwnerID > 0 {
		dst.OwnerID = src.OwnerID
	}
	if dst.OwnerName == "" && src.OwnerName != "" {
		dst.OwnerName = src.OwnerName
	}
}

func normalizeStoryTsMs(ts int64) int64 {
	if ts <= 0 {
		return 0
	}
	if ts < 1_000_000_000_000 {
		return ts * 1000
	}
	return ts
}

func normalizeStoryHexColor(raw string) string {
	s := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
	if len(s) == 8 {
		s = s[2:]
	}
	if len(s) != 6 {
		return ""
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return ""
		}
	}
	return "#" + strings.ToUpper(s)
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func parseInt64Any(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case int64:
		return t
	case int:
		return int64(t)
	case json.Number:
		n, _ := t.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(t), 10, 64)
		return n
	default:
		return 0
	}
}

func parseFloat64Any(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int64:
		return float64(t)
	case int:
		return float64(t)
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f
	default:
		return 0
	}
}
