package client

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/useragent"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waConsumerApplication"
	"go.mau.fi/whatsmeow/proto/waMediaTransport"
	"golang.org/x/image/webp"
	"google.golang.org/protobuf/proto"
)

const (
	mediaDownloadTimeout = 25 * time.Second
	maxMediaDownloadSize = 8 << 20   // 8 MiB
	maxFileDownloadSize  = 25 << 20  // 25 MiB
	maxMediaUploadSize   = 25 << 20 // 25 MiB
)

var errPermanentMedia = errors.New("permanent media error")

var allowPrivateMediaForTest atomic.Bool

var mediaHTTP = &http.Client{
	Timeout: mediaDownloadTimeout,
	Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
			if allowPrivateMediaForTest.Load() {
				return d.DialContext(ctx, "tcp4", addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			var safeIP net.IP
			for _, ipAddr := range ips {
				if ip4 := ipAddr.IP.To4(); ip4 != nil && !isBlockedPreviewIP(ip4) {
					safeIP = ip4
					break
				}
			}
			if safeIP == nil {
				for _, ipAddr := range ips {
					if !isBlockedPreviewIP(ipAddr.IP) {
						safeIP = ipAddr.IP
						break
					}
				}
			}
			if safeIP == nil {
				return nil, net.InvalidAddrError("blocked private media IP")
			}
			if safeIP.To4() != nil {
				return d.DialContext(ctx, "tcp4", net.JoinHostPort(safeIP.String(), port))
			}
			return d.DialContext(ctx, "tcp", net.JoinHostPort(safeIP.String(), port))
		},
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 12,
		MaxConnsPerHost:     12,
		IdleConnTimeout:     60 * time.Second,
		ForceAttemptHTTP2:   true,
	},
}

func mediaHashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:24]
}

func mediaFileBase(key string) string {
	base := mediaHashKey(key)
	for _, pfx := range []string{"grp_col_", "grp_mock_"} {
		if strings.HasPrefix(key, pfx) {
			return pfx + base
		}
	}
	return base
}

func findCachedMedia(mediaDir, key string) string {
	if mediaDir == "" || key == "" {
		return ""
	}
	base := mediaFileBase(key)
	for _, ext := range []string{".png", ".jpg", ".gif"} {
		p := filepath.Join(mediaDir, base+ext)
		if info, err := os.Stat(p); err == nil && info.Size() > 0 {
			return p
		}
	}
	return ""
}

func findCachedFile(mediaDir, key string) string {
	if mediaDir == "" || key == "" {
		return ""
	}
	matches, err := filepath.Glob(filepath.Join(mediaDir, mediaFileBase(key)+".*"))
	if err != nil {
		return ""
	}
	for _, p := range matches {
		if strings.HasSuffix(p, ".tmp") {
			continue
		}
		if info, err := os.Stat(p); err == nil && info.Size() > 0 {
			return p
		}
	}
	return ""
}

func sanitizeFileName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	if name == "" {
		return ""
	}
	base := filepath.Base(name)
	base = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '/' {
			return -1
		}
		return r
	}, base)
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == ".." {
		return ""
	}
	return base
}

func extForFile(fileName, mimeType string, data []byte) string {
	if safe := sanitizeFileName(fileName); safe != "" {
		if ext := strings.ToLower(filepath.Ext(safe)); len(ext) >= 2 && len(ext) <= 10 {
			return ext
		}
	}
	if mimeType == "" && len(data) > 0 {
		mimeType = http.DetectContentType(data)
	}
	baseMime := strings.ToLower(strings.TrimSpace(strings.Split(mimeType, ";")[0]))
	switch baseMime {
	case "application/pdf":
		return ".pdf"
	case "video/mp4":
		return ".mp4"
	case "audio/mp4", "audio/x-m4a", "audio/m4a":
		return ".m4a"
	case "audio/mpeg":
		return ".mp3"
	case "audio/ogg", "application/ogg":
		return ".ogg"
	case "audio/aac":
		return ".aac"
	case "application/zip", "application/x-zip-compressed":
		return ".zip"
	case "text/plain":
		return ".txt"
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	}
	if len(data) >= 4 {
		if bytes.HasPrefix(data, []byte("OggS")) {
			return ".ogg"
		}
		if len(data) >= 12 && bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WAVE")) {
			return ".wav"
		}
		if len(data) >= 12 && bytes.Equal(data[4:8], []byte("ftyp")) {
			return ".m4a"
		}
		if bytes.HasPrefix(data, []byte("ID3")) || (data[0] == 0xFF && (data[1]&0xE0) == 0xE0) {
			return ".mp3"
		}
	}
	if baseMime != "" && baseMime != "application/octet-stream" {
		if exts, err := mime.ExtensionsByType(baseMime); err == nil && len(exts) > 0 {
			return exts[0]
		}
	}
	return ".bin"
}

func writeMediaAtomic(mediaDir, finalName string, data []byte) (string, error) {
	if mediaDir == "" || finalName == "" || len(data) == 0 {
		return "", errors.New("empty media payload")
	}
	return writeMediaStreamAtomic(mediaDir, finalName, bytes.NewReader(data), int64(len(data)))
}

func writeMediaStreamAtomic(mediaDir, finalName string, src io.Reader, limit int64) (string, error) {
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		return "", fmt.Errorf("mkdir media dir: %w", err)
	}
	finalPath := filepath.Join(mediaDir, finalName)
	tmpFile, err := os.CreateTemp(mediaDir, finalName+".*.tmp")
	if err != nil {
		return "", fmt.Errorf("create media temp: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)
	n, writeErr := io.Copy(tmpFile, io.LimitReader(src, limit+1))
	closeErr := tmpFile.Close()
	if writeErr != nil {
		return "", fmt.Errorf("write media temp: %w", writeErr)
	}
	if n == 0 || n > limit {
		if n > limit {
			return "", fmt.Errorf("%w: payload length %d exceeds limit %d", errPermanentMedia, n, limit)
		}
		return "", fmt.Errorf("invalid payload length %d", n)
	}
	if closeErr != nil {
		return "", fmt.Errorf("close media temp: %w", closeErr)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return "", fmt.Errorf("rename media: %w", err)
	}
	return finalPath, nil
}

func imageHasAlpha(img image.Image) bool {
	if op, ok := img.(interface{ Opaque() bool }); ok {
		return !op.Opaque()
	}
	return true
}

// extractFirstWebPFrame extracts the first static VP8/VP8L frame (with optional ALPH chunk)
// from an animated/extended VP8X+ANMF WebP container so golang.org/x/image/webp can decode it.
func extractFirstWebPFrame(data []byte) []byte {
	if len(data) < 20 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return nil
	}
	pos := 12
	for pos+8 <= len(data) {
		fourCC := string(data[pos : pos+4])
		chunkSize := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		payloadStart := pos + 8
		payloadEnd := payloadStart + chunkSize
		if chunkSize < 0 || payloadEnd > len(data) {
			break
		}
		if fourCC == "ANMF" && chunkSize > 16 {
			anmf := data[payloadStart:payloadEnd]
			var alphChunk []byte
			subPos := 16
			for subPos+8 <= len(anmf) {
				subCC := string(anmf[subPos : subPos+4])
				subLen := int(binary.LittleEndian.Uint32(anmf[subPos+4 : subPos+8]))
				subEnd := subPos + 8 + subLen
				if subLen < 0 || subEnd > len(anmf) {
					break
				}
				paddedEnd := subEnd
				if subLen%2 == 1 && paddedEnd < len(anmf) {
					paddedEnd++
				}
				rawChunk := anmf[subPos:paddedEnd]
				switch subCC {
				case "ALPH":
					alphChunk = rawChunk
				case "VP8L":
					out := make([]byte, 12+len(rawChunk))
					copy(out[0:4], "RIFF")
					binary.LittleEndian.PutUint32(out[4:8], uint32(4+len(rawChunk)))
					copy(out[8:12], "WEBP")
					copy(out[12:], rawChunk)
					return out
				case "VP8 ":
					if len(alphChunk) > 0 {
						// Build minimal VP8X (alpha flag 0x10) + ALPH + VP8 using ANMF's 24-bit width-1/height-1.
						var vp8x [18]byte
						copy(vp8x[0:4], "VP8X")
						binary.LittleEndian.PutUint32(vp8x[4:8], 10)
						vp8x[8] = 0x10
						copy(vp8x[12:18], anmf[6:12])
						total := 4 + len(vp8x) + len(alphChunk) + len(rawChunk)
						out := make([]byte, 8+total)
						copy(out[0:4], "RIFF")
						binary.LittleEndian.PutUint32(out[4:8], uint32(total))
						copy(out[8:12], "WEBP")
						off := 12
						off += copy(out[off:], vp8x[:])
						off += copy(out[off:], alphChunk)
						copy(out[off:], rawChunk)
						return out
					}
					out := make([]byte, 12+len(rawChunk))
					copy(out[0:4], "RIFF")
					binary.LittleEndian.PutUint32(out[4:8], uint32(4+len(rawChunk)))
					copy(out[8:12], "WEBP")
					copy(out[12:], rawChunk)
					return out
				}
				subPos = subEnd + (subLen % 2)
			}
			return nil
		}
		pos = payloadEnd + (chunkSize % 2)
	}
	return nil
}

func decodeWebPImage(data []byte) (image.Image, error) {
	img, err := webp.Decode(bytes.NewReader(data))
	if err == nil {
		return img, nil
	}
	if firstFrame := extractFirstWebPFrame(data); len(firstFrame) > 0 {
		if fImg, fErr := webp.Decode(bytes.NewReader(firstFrame)); fErr == nil {
			return fImg, nil
		}
	}
	return nil, err
}

func transcodeWebPToBB10(data []byte) ([]byte, string, error) {
	img, err := decodeWebPImage(data)
	if err != nil {
		return nil, "", fmt.Errorf("%w: decode webp: %w", errPermanentMedia, err)
	}
	var out bytes.Buffer
	if imageHasAlpha(img) {
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := enc.Encode(&out, img); err != nil {
			return nil, "", fmt.Errorf("encode webp to png: %w", err)
		}
		return out.Bytes(), ".png", nil
	}
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, "", fmt.Errorf("encode webp to jpeg: %w", err)
	}
	return out.Bytes(), ".jpg", nil
}

func saveMediaBytes(mediaDir, key, mimeType string, data []byte) (string, error) {
	if mediaDir == "" || key == "" || len(data) == 0 {
		return "", errors.New("empty media payload")
	}
	sniffed := strings.ToLower(http.DetectContentType(data))
	if mimeType == "" {
		mimeType = sniffed
	}
	mimeLower := strings.ToLower(mimeType)

	// BB10 Qt 4.8 ImageView cannot decode WebP: transcode alpha WebP (e.g. stickers) to PNG
	// to avoid turning transparent backgrounds black, and opaque WebP to compact JPEG.
	// Prioritize sniffed content type over caller mimeType hint (e.g. WebP served under image/gif).
	ext := ".jpg"
	switch {
	case strings.Contains(sniffed, "webp"):
		var err error
		data, ext, err = transcodeWebPToBB10(data)
		if err != nil {
			return "", err
		}
	case strings.Contains(sniffed, "gif") || strings.Contains(mimeLower, "gif") && !strings.Contains(mimeLower, "webp"):
		ext = ".gif"
	case strings.Contains(mimeLower, "webp"):
		var err error
		data, ext, err = transcodeWebPToBB10(data)
		if err != nil {
			return "", err
		}
	case strings.Contains(sniffed, "png") || strings.Contains(mimeLower, "png"):
		ext = ".png"
	}
	finalPath, err := writeMediaAtomic(mediaDir, mediaFileBase(key)+ext, data)
	if err == nil && (ext == ".jpg" || ext == ".png") && len(data) > 96*1024 {
		maybeWriteBubbleThumb(mediaDir, mediaFileBase(key), data)
	}
	return finalPath, err
}

func downscaleImageFast(src image.Image, maxEdge int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	dw, dh := sw, sh
	if sw >= sh {
		dw = maxEdge
		dh = (sh * maxEdge) / sw
	} else {
		dh = maxEdge
		dw = (sw * maxEdge) / sh
	}
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	switch s := src.(type) {
	case *image.YCbCr:
		for y := 0; y < dh; y++ {
			sy := b.Min.Y + (y*sh)/dh
			dstRow := y * dst.Stride
			for x := 0; x < dw; x++ {
				sx := b.Min.X + (x*sw)/dw
				yi := s.YOffset(sx, sy)
				ci := s.COffset(sx, sy)
				r, g, bl := color.YCbCrToRGB(s.Y[yi], s.Cb[ci], s.Cr[ci])
				di := dstRow + x*4
				dst.Pix[di+0] = r
				dst.Pix[di+1] = g
				dst.Pix[di+2] = bl
				dst.Pix[di+3] = 255
			}
		}
	case *image.RGBA:
		for y := 0; y < dh; y++ {
			rowOff := s.PixOffset(b.Min.X, b.Min.Y+(y*sh)/dh)
			dstRow := y * dst.Stride
			for x := 0; x < dw; x++ {
				si := rowOff + ((x*sw)/dw)*4
				di := dstRow + x*4
				dst.Pix[di+0] = s.Pix[si+0]
				dst.Pix[di+1] = s.Pix[si+1]
				dst.Pix[di+2] = s.Pix[si+2]
				dst.Pix[di+3] = s.Pix[si+3]
			}
		}
	default:
		for y := 0; y < dh; y++ {
			sy := b.Min.Y + (y*sh)/dh
			for x := 0; x < dw; x++ {
				sx := b.Min.X + (x*sw)/dw
				r, g, bl, a := src.At(sx, sy).RGBA()
				dst.SetRGBA(x, y, color.RGBA{
					R: uint8(r >> 8),
					G: uint8(g >> 8),
					B: uint8(bl >> 8),
					A: uint8(a >> 8),
				})
			}
		}
	}
	return dst
}

// maybeWriteBubbleThumb creates a <=640px display thumbnail beside large photos
// so BB10 Cascades bubbles don't decode multi-megapixel images while scrolling.
func maybeWriteBubbleThumb(mediaDir, fileBase string, data []byte) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return
	}
	if cfg.Width <= 720 && cfg.Height <= 720 {
		return
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxDecodeImagePixels {
		return
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return
	}
	thumb := downscaleImageFast(src, 640)
	var out bytes.Buffer
	if imageHasAlpha(src) {
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := enc.Encode(&out, thumb); err != nil {
			return
		}
		_, _ = writeMediaAtomic(mediaDir, fileBase+"_thumb.png", out.Bytes())
		return
	}
	if err := jpeg.Encode(&out, thumb, &jpeg.Options{Quality: 82}); err != nil {
		return
	}
	_, _ = writeMediaAtomic(mediaDir, fileBase+"_thumb.jpg", out.Bytes())
}

func saveFileBytes(mediaDir, key, origName, mimeType string, data []byte) (string, error) {
	if mediaDir == "" || key == "" || len(data) == 0 {
		return "", errors.New("empty file payload")
	}
	ext := extForFile(origName, mimeType, data)
	return writeMediaAtomic(mediaDir, mediaFileBase(key)+ext, data)
}

func (m *Manager) mediaDir() string {
	return filepath.Join(m.store.Dir(), "media")
}

func (m *Manager) downloadWAMedia(
	ctx context.Context,
	e2ee *whatsmeow.Client,
	transport *waMediaTransport.WAMediaTransport,
	archivePaths map[string]string,
	mimeType string,
	cacheKey string,
) string {
	return m.downloadWAMediaType(ctx, e2ee, transport, archivePaths, whatsmeow.MediaImage, mimeType, "", cacheKey)
}

func (m *Manager) downloadWAMediaType(
	ctx context.Context,
	e2ee *whatsmeow.Client,
	transport *waMediaTransport.WAMediaTransport,
	archivePaths map[string]string,
	mediaType whatsmeow.MediaType,
	mimeType string,
	fileName string,
	cacheKey string,
) string {
	if e2ee == nil || transport == nil || transport.GetIntegral() == nil {
		return ""
	}
	dir := m.mediaDir()
	if mediaType == whatsmeow.MediaImage {
		if cached := findCachedMedia(dir, cacheKey); cached != "" {
			return cached
		}
	} else {
		if cached := findCachedFile(dir, cacheKey); cached != "" {
			return cached
		}
	}
	if len(archivePaths) > 0 {
		path := archivePaths[transport.GetAncillary().GetObjectID()]
		if path == "" {
			path = archivePaths["_single"]
		}
		if path != "" {
			if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
				if parsed, err := url.Parse(path); err == nil {
					path = parsed.RequestURI()
				}
			}
			transport = proto.CloneOf(transport)
			transport.Integral.DirectPath = proto.String(path)
		}
	}
	if transport.GetIntegral().GetDirectPath() == "" {
		return ""
	}
	if fl := transport.GetAncillary().GetFileLength(); fl > uint64(maxFileDownloadSize) {
		m.logger.Warn().Uint64("file_length", fl).Str("key", cacheKey).Msg("Skipping oversized E2EE attachment")
		return ""
	}
	dlCtx, cancel := context.WithTimeout(ctx, mediaDownloadTimeout)
	defer cancel()
	var saved string
	var err error
	if mediaType == whatsmeow.MediaImage {
		// Keep the existing image conversion for formats Cascades cannot display.
		var data []byte
		data, err = e2ee.DownloadFB(dlCtx, transport.GetIntegral(), mediaType)
		if err == nil {
			saved, err = saveMediaBytes(dir, cacheKey, mimeType, data)
		}
	} else {
		saved, err = saveE2EEFileToDisk(dir, cacheKey, fileName, mimeType, func(file *os.File) error {
			return e2ee.DownloadFBToFile(dlCtx, transport.GetIntegral(), mediaType, file)
		})
	}
	if err != nil {
		m.logger.Warn().Err(err).Str("key", cacheKey).Msg("Download or save E2EE media failed")
		return ""
	}
	return saved
}

// The downloader must finish verifying the attachment before it enters the cache.
func saveE2EEFileToDisk(dir, key, fileName, mimeType string, download func(*os.File) error) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(dir, mediaFileBase(key)+".*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := download(file); err != nil {
		return "", err
	}
	if st, stErr := file.Stat(); stErr != nil {
		return "", stErr
	} else if st.Size() > maxFileDownloadSize {
		return "", fmt.Errorf("E2EE attachment exceeds %d byte limit", maxFileDownloadSize)
	}

	var prefix [512]byte
	n, err := file.ReadAt(prefix[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if n == 0 {
		return "", errors.New("empty E2EE attachment")
	}
	finalPath := filepath.Join(dir, mediaFileBase(key)+extForFile(fileName, mimeType, prefix[:n]))
	if err := file.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(file.Name(), finalPath); err != nil {
		return "", err
	}
	return finalPath, nil
}

func isMetaCookieHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "facebook.com" ||
		strings.HasSuffix(h, ".facebook.com") ||
		h == "messenger.com" ||
		strings.HasSuffix(h, ".messenger.com")
}

func (m *Manager) openHTTPMedia(ctx context.Context, rawURL, acceptHeader string) (*http.Response, error) {
	m.mu.RLock()
	cli := m.cli
	m.mu.RUnlock()

	var baseURL, cookieHeader string
	if cli != nil {
		baseURL = cli.GetEndpoint("base_url")
		if ck := cli.GetCookies(); ck != nil {
			cookieHeader = ck.String()
		}
	}
	if baseURL == "" {
		baseURL = "https://web.facebook.com"
	}
	fetchURL := rawURL
	if strings.HasPrefix(fetchURL, "/") {
		fetchURL = strings.TrimRight(baseURL, "/") + fetchURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fetchURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", useragent.UserAgent)
	if acceptHeader != "" {
		req.Header.Set("Accept", acceptHeader)
	}
	if cookieHeader != "" && strings.EqualFold(req.URL.Scheme, "https") && isMetaCookieHost(req.URL.Hostname()) {
		req.Header.Set("Cookie", cookieHeader)
		req.Header.Set("Referer", strings.TrimRight(baseURL, "/")+"/")
	}

	hc := *mediaHTTP
	hc.CheckRedirect = func(nextReq *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return http.ErrUseLastResponse
		}
		if len(via) > 0 &&
			strings.EqualFold(nextReq.URL.Scheme, "https") &&
			strings.EqualFold(via[0].URL.Scheme, "https") &&
			isMetaCookieHost(nextReq.URL.Hostname()) &&
			isMetaCookieHost(via[0].URL.Hostname()) {
			if c := via[0].Header.Get("Cookie"); c != "" && nextReq.Header.Get("Cookie") == "" {
				nextReq.Header.Set("Cookie", c)
			}
		}
		return nil
	}

	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("http status %d", resp.StatusCode)
	}
	if cli != nil && resp.Request != nil && strings.EqualFold(resp.Request.URL.Scheme, "https") && isMetaCookieHost(resp.Request.URL.Hostname()) {
		if ck := cli.GetCookies(); ck != nil {
			ck.UpdateFromResponse(resp)
			go m.syncCookiesIfChanged()
		}
	}
	trackDownload(ctx, resp)
	return resp, nil
}

func (m *Manager) fetchHTTPBytes(ctx context.Context, rawURL, acceptHeader string, maxSize int64) ([]byte, string, error) {
	resp, err := m.openHTTPMedia(ctx, rawURL, acceptHeader)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 || int64(len(data)) > maxSize {
		return nil, "", fmt.Errorf("invalid payload length %d", len(data))
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func looksLikeImageBytes(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	if data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return true // JPEG
	}
	if data[0] == 0x89 && data[1] == 0x50 && data[2] == 0x4E && data[3] == 0x47 {
		return true // PNG
	}
	if len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a") {
		return true // GIF
	}
	if data[0] == 'B' && data[1] == 'M' {
		return true // BMP
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return true // WebP
	}
	return false
}

func isValidDownloadedDocument(fileName, mimeType string, data []byte) bool {
	if len(data) == 0 {
		return false
	}
	lowerName := strings.ToLower(strings.TrimSpace(fileName))
	lowerMime := strings.ToLower(strings.TrimSpace(mimeType))
	isPDF := strings.HasSuffix(lowerName, ".pdf") || strings.Contains(lowerMime, "application/pdf")
	isOpenXML := strings.HasSuffix(lowerName, ".docx") || strings.HasSuffix(lowerName, ".xlsx") || strings.HasSuffix(lowerName, ".pptx")
	isLegacyOffice := strings.HasSuffix(lowerName, ".doc") || strings.HasSuffix(lowerName, ".xls") || strings.HasSuffix(lowerName, ".ppt")
	if !isPDF && !isOpenXML && !isLegacyOffice {
		return true
	}
	n := len(data)
	if n > 64 {
		n = 64
	}
	head := strings.TrimSpace(string(data[:n]))
	headLower := strings.ToLower(head)
	if strings.HasPrefix(headLower, "<!doctype") || strings.HasPrefix(headLower, "<html") || strings.HasPrefix(headLower, "{\"error") {
		return false
	}
	if isPDF && !strings.HasPrefix(head, "%PDF") {
		return false
	}
	if isOpenXML && !strings.HasPrefix(head, "PK") {
		return false
	}
	return true
}

func (m *Manager) downloadHTTPImage(ctx context.Context, rawURL, mimeType, cacheKey string) string {
	saved, _ := m.downloadHTTPImageErr(ctx, rawURL, mimeType, cacheKey)
	return saved
}

func (m *Manager) downloadHTTPImageErr(ctx context.Context, rawURL, mimeType, cacheKey string) (string, error) {
	if rawURL == "" || cacheKey == "" {
		return "", nil
	}
	dir := m.mediaDir()
	if cached := findCachedMedia(dir, cacheKey); cached != "" {
		return cached, nil
	}
	data, respMime, err := m.fetchHTTPBytes(ctx, rawURL, "image/jpeg,image/png,image/gif,image/webp,*/*", maxMediaDownloadSize)
	if err != nil {
		m.logger.Warn().Err(err).Str("key", cacheKey).Msg("HTTP image download failed")
		return "", err
	}
	if !looksLikeImageBytes(data) {
		m.logger.Warn().Str("key", cacheKey).Str("mime", respMime).Int("bytes", len(data)).Msg("Rejected non-image download response")
		return "", fmt.Errorf("%w: non-image download response", errPermanentMedia)
	}
	if mimeType == "" {
		mimeType = respMime
	}
	saved, err := saveMediaBytes(dir, cacheKey, mimeType, data)
	if err != nil {
		m.logger.Warn().Err(err).Str("mime", mimeType).Str("key", cacheKey).Msg("HTTP image save failed")
		return "", err
	}
	return saved, nil
}

func squareAvatarFilePath(mediaDir, key string) string {
	if mediaDir == "" || key == "" {
		return ""
	}
	return filepath.Join(mediaDir, mediaFileBase(key)+"_sq.png")
}

func (m *Manager) downloadCircleAvatar(ctx context.Context, rawURL, cacheKey string) string {
	if rawURL == "" || cacheKey == "" {
		return ""
	}
	dir := m.mediaDir()
	cached := findCachedMedia(dir, cacheKey)
	sqPath := squareAvatarFilePath(dir, cacheKey)
	sqInfo, sqErr := os.Stat(sqPath)
	sqReady := sqErr == nil && sqInfo.Size() > 0
	if cached != "" && sqReady {
		return cached
	}
	data, respMime, err := m.fetchHTTPBytes(ctx, rawURL, "image/jpeg,image/png,image/gif,image/webp,*/*", maxMediaDownloadSize)
	if err != nil {
		m.logger.Warn().Err(err).Str("key", cacheKey).Msg("HTTP circle avatar download failed")
		return cached
	}
	if !sqReady {
		if sqBytes, err := buildSquareAvatarPNG(data); err == nil {
			if _, err := writeMediaAtomic(dir, mediaFileBase(cacheKey)+"_sq.png", sqBytes); err != nil {
				m.logger.Warn().Err(err).Str("key", cacheKey).Msg("HTTP square avatar save failed")
			}
		}
	}
	if cached != "" {
		return cached
	}
	out := data
	outMime := respMime
	if pngBytes, err := buildCircleAvatarPNG(data); err == nil {
		out = pngBytes
		outMime = "image/png"
	}
	saved, err := saveMediaBytes(dir, cacheKey, outMime, out)
	if err != nil {
		m.logger.Warn().Err(err).Str("mime", outMime).Str("key", cacheKey).Msg("HTTP circle avatar save failed")
		return ""
	}
	return saved
}

func (m *Manager) downloadHTTPFile(ctx context.Context, rawURL, fileName, mimeType, cacheKey string) string {
	saved, _ := m.downloadHTTPFileErr(ctx, rawURL, fileName, mimeType, cacheKey)
	return saved
}

func (m *Manager) downloadHTTPFileErr(ctx context.Context, rawURL, fileName, mimeType, cacheKey string) (string, error) {
	if rawURL == "" || cacheKey == "" {
		return "", nil
	}
	dir := m.mediaDir()
	if cached := findCachedFile(dir, cacheKey); cached != "" {
		return cached, nil
	}
	saved, err := m.streamHTTPFile(ctx, dir, rawURL, fileName, mimeType, cacheKey)
	if err != nil {
		m.logger.Warn().Err(err).Str("key", cacheKey).Msg("HTTP file download failed")
	}
	return saved, err
}

func (m *Manager) streamHTTPFile(ctx context.Context, dir, rawURL, fileName, mimeType, cacheKey string) (string, error) {
	resp, err := m.openHTTPMedia(ctx, rawURL, "*/*")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected file response status %d", resp.StatusCode)
	}
	if resp.ContentLength > maxFileDownloadSize {
		return "", fmt.Errorf("%w: file size %d exceeds download limit", errPermanentMedia, resp.ContentLength)
	}

	if mimeType == "" {
		mimeType = resp.Header.Get("Content-Type")
	}
	// Sniff only the prefix. Keep the attachment out of the daemon heap.
	body := bufio.NewReader(resp.Body)
	prefix, err := body.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if !isValidDownloadedDocument(fileName, mimeType, prefix) {
		return "", errors.New("invalid document download response")
	}
	finalName := mediaFileBase(cacheKey) + extForFile(fileName, mimeType, prefix)
	return writeMediaStreamAtomic(dir, finalName, body, maxFileDownloadSize)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func blendOver(dst *image.NRGBA, x, y int, c color.NRGBA, cov float64) {
	if cov <= 0 || c.A == 0 {
		return
	}
	srcA := clamp01((float64(c.A) / 255.0) * cov)
	cur := dst.NRGBAAt(x, y)
	dstA := float64(cur.A) / 255.0
	outA := srcA + dstA*(1-srcA)
	if outA <= 0 {
		return
	}
	mix := func(sc, dc uint8) uint8 {
		v := (float64(sc)*srcA + float64(dc)*dstA*(1-srcA)) / outA
		if v > 255 {
			return 255
		}
		return uint8(v + 0.5)
	}
	dst.SetNRGBA(x, y, color.NRGBA{
		R: mix(c.R, cur.R),
		G: mix(c.G, cur.G),
		B: mix(c.B, cur.B),
		A: uint8(outA*255.0 + 0.5),
	})
}

func pixelNRGBA(src image.Image, x, y int) color.NRGBA {
	switch im := src.(type) {
	case *image.NRGBA:
		return im.NRGBAAt(x, y)
	case *image.RGBA:
		c := im.RGBAAt(x, y)
		if c.A == 0 || c.A == 255 {
			return color.NRGBA{R: c.R, G: c.G, B: c.B, A: c.A}
		}
		return color.NRGBA{
			R: uint8(uint32(c.R) * 255 / uint32(c.A)),
			G: uint8(uint32(c.G) * 255 / uint32(c.A)),
			B: uint8(uint32(c.B) * 255 / uint32(c.A)),
			A: c.A,
		}
	case *image.YCbCr:
		yi := im.YOffset(x, y)
		ci := im.COffset(x, y)
		r, g, b := color.YCbCrToRGB(im.Y[yi], im.Cb[ci], im.Cr[ci])
		return color.NRGBA{R: r, G: g, B: b, A: 255}
	default:
		return color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
	}
}

func sampleSquareImage(src image.Image, u, v float64) color.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return color.NRGBA{}
	}
	side := w
	if h < side {
		side = h
	}
	ox := b.Min.X + (w-side)/2
	oy := b.Min.Y + (h-side)/2
	sx := float64(ox) + clamp01(u)*float64(side-1)
	sy := float64(oy) + clamp01(v)*float64(side-1)
	x0 := int(math.Floor(sx))
	y0 := int(math.Floor(sy))
	x1 := x0 + 1
	y1 := y0 + 1
	if x1 >= ox+side {
		x1 = ox + side - 1
	}
	if y1 >= oy+side {
		y1 = oy + side - 1
	}
	fx := sx - float64(x0)
	fy := sy - float64(y0)
	c00 := pixelNRGBA(src, x0, y0)
	c10 := pixelNRGBA(src, x1, y0)
	c01 := pixelNRGBA(src, x0, y1)
	c11 := pixelNRGBA(src, x1, y1)
	lerp := func(a, b, t float64) float64 { return a + (b-a)*t }
	ch := func(v00, v10, v01, v11 uint8) uint8 {
		top := lerp(float64(v00), float64(v10), fx)
		bot := lerp(float64(v01), float64(v11), fx)
		return uint8(lerp(top, bot, fy) + 0.5)
	}
	return color.NRGBA{
		R: ch(c00.R, c10.R, c01.R, c11.R),
		G: ch(c00.G, c10.G, c01.G, c11.G),
		B: ch(c00.B, c10.B, c01.B, c11.B),
		A: ch(c00.A, c10.A, c01.A, c11.A),
	}
}

func drawCircleAvatar(dst *image.NRGBA, src image.Image, cx, cy, r float64) {
	b := dst.Bounds()
	minX := int(math.Max(float64(b.Min.X), math.Floor(cx-r-1)))
	maxX := int(math.Min(float64(b.Max.X-1), math.Ceil(cx+r+1)))
	minY := int(math.Max(float64(b.Min.Y), math.Floor(cy-r-1)))
	maxY := int(math.Min(float64(b.Max.Y-1), math.Ceil(cy+r+1)))
	for y := minY; y <= maxY; y++ {
		py := float64(y) + 0.5
		v := (py - (cy - r)) / (2 * r)
		for x := minX; x <= maxX; x++ {
			px := float64(x) + 0.5
			d := math.Hypot(px-cx, py-cy)
			cov := clamp01(r + 0.5 - d)
			if cov <= 0 {
				continue
			}
			u := (px - (cx - r)) / (2 * r)
			blendOver(dst, x, y, sampleSquareImage(src, u, v), cov)
		}
	}
}

func punchCircleCutout(dst *image.NRGBA, cx, cy, r float64) {
	b := dst.Bounds()
	minX := int(math.Max(float64(b.Min.X), math.Floor(cx-r-1)))
	maxX := int(math.Min(float64(b.Max.X-1), math.Ceil(cx+r+1)))
	minY := int(math.Max(float64(b.Min.Y), math.Floor(cy-r-1)))
	maxY := int(math.Min(float64(b.Max.Y-1), math.Ceil(cy+r+1)))
	for y := minY; y <= maxY; y++ {
		py := float64(y) + 0.5
		for x := minX; x <= maxX; x++ {
			px := float64(x) + 0.5
			d := math.Hypot(px-cx, py-cy)
			cut := clamp01(r + 0.5 - d)
			if cut <= 0 {
				continue
			}
			cur := dst.NRGBAAt(x, y)
			cur.A = uint8(float64(cur.A)*(1-cut) + 0.5)
			dst.SetNRGBA(x, y, cur)
		}
	}
}

func decodeLocalImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

// buildCircleAvatarPNG crops and masks raw avatar image bytes into a 96x96 circular PNG.
func buildCircleAvatarPNG(raw []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	dst := image.NewNRGBA(image.Rect(0, 0, 96, 96))
	drawCircleAvatar(dst, img, 48, 48, 46.5)
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// buildSquareAvatarPNG crops raw avatar image bytes into a full 96x96 opaque square PNG.
func buildSquareAvatarPNG(raw []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	dst := image.NewNRGBA(image.Rect(0, 0, 96, 96))
	for y := 0; y < 96; y++ {
		v := (float64(y) + 0.5) / 96.0
		for x := 0; x < 96; x++ {
			u := (float64(x) + 0.5) / 96.0
			dst.SetNRGBA(x, y, sampleSquareImage(img, u, v))
		}
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// buildGroupCollagePNG builds a 96x96 Messenger-style 2-avatar overlapping circle collage.
func buildGroupCollagePNG(path1, path2 string) ([]byte, error) {
	img1, err := decodeLocalImage(path1)
	if err != nil {
		return nil, err
	}
	img2, err := decodeLocalImage(path2)
	if err != nil {
		return nil, err
	}
	dst := image.NewNRGBA(image.Rect(0, 0, 96, 96))
	drawCircleAvatar(dst, img1, 63, 33, 27)
	punchCircleCutout(dst, 33, 63, 30.5)
	drawCircleAvatar(dst, img2, 33, 63, 27)
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func drawTileCrop(dst *image.NRGBA, src image.Image, x0, y0, w, h int) {
	if dst == nil || src == nil || w <= 0 || h <= 0 {
		return
	}
	sb := src.Bounds()
	sw := sb.Dx()
	sh := sb.Dy()
	if sw <= 0 || sh <= 0 {
		return
	}
	scaleX := float64(w) / float64(sw)
	scaleY := float64(h) / float64(sh)
	scale := math.Max(scaleX, scaleY)
	cropW := float64(w) / scale
	cropH := float64(h) / scale
	offX := float64(sb.Min.X) + (float64(sw)-cropW)*0.5
	offY := float64(sb.Min.Y) + (float64(sh)-cropH)*0.5
	for y := 0; y < h; y++ {
		sy := int(offY + (float64(y)+0.5)*cropH/float64(h))
		if sy < sb.Min.Y {
			sy = sb.Min.Y
		} else if sy >= sb.Max.Y {
			sy = sb.Max.Y - 1
		}
		for x := 0; x < w; x++ {
			sx := int(offX + (float64(x)+0.5)*cropW/float64(w))
			if sx < sb.Min.X {
				sx = sb.Min.X
			} else if sx >= sb.Max.X {
				sx = sb.Max.X - 1
			}
			c := color.NRGBAModel.Convert(src.At(sx, sy)).(color.NRGBA)
			c.A = 255
			dst.SetNRGBA(x0+x, y0+y, c)
		}
	}
}

var groupCountGlyphs = map[byte][7]string{
	'0': {"01110", "10001", "10011", "10101", "11001", "10001", "01110"},
	'1': {"00100", "01100", "00100", "00100", "00100", "00100", "01110"},
	'2': {"01110", "10001", "00001", "00110", "01000", "10000", "11111"},
	'3': {"11110", "00001", "00001", "01110", "00001", "00001", "11110"},
	'4': {"00010", "00110", "01010", "10010", "11111", "00010", "00010"},
	'5': {"11111", "10000", "11110", "00001", "00001", "10001", "01110"},
	'6': {"00110", "01000", "10000", "11110", "10001", "10001", "01110"},
	'7': {"11111", "00001", "00010", "00100", "01000", "01000", "01000"},
	'8': {"01110", "10001", "10001", "01110", "10001", "10001", "01110"},
	'9': {"01110", "10001", "10001", "01111", "00001", "00010", "01100"},
	'+': {"00000", "00100", "00100", "11111", "00100", "00100", "00000"},
}

func drawGroupCountTile(dst *image.NRGBA, x0, y0, w, h int, memberCount int) {
	bg := color.NRGBA{R: 55, G: 65, B: 81, A: 255} // #374151
	fg := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetNRGBA(x0+x, y0+y, bg)
		}
	}
	label := "99+"
	if memberCount <= 99 {
		label = fmt.Sprintf("%d", memberCount)
	}
	scale := 3
	gap := 3
	if len(label) >= 3 {
		scale = 2
		gap = 2
	}
	totalW := len(label)*(5*scale) + (len(label)-1)*gap
	totalH := 7 * scale
	startX := x0 + (w-totalW)/2
	startY := y0 + (h-totalH)/2
	for i := 0; i < len(label); i++ {
		glyph, ok := groupCountGlyphs[label[i]]
		if !ok {
			continue
		}
		gx := startX + i*(5*scale+gap)
		for row := 0; row < 7; row++ {
			for col := 0; col < 5; col++ {
				if glyph[row][col] != '1' {
					continue
				}
				for sy := 0; sy < scale; sy++ {
					py := startY + row*scale + sy
					if py < y0 || py >= y0+h {
						continue
					}
					for sx := 0; sx < scale; sx++ {
						px := gx + col*scale + sx
						if px < x0 || px >= x0+w {
							continue
						}
						dst.SetNRGBA(px, py, fg)
					}
				}
			}
		}
	}
}

// buildGroupCollageSquarePNG builds a 96x96 BBM-style opaque square tile collage.
// Groups with 4+ members show up to 3 member photos and render the member count in the last tile.
func buildGroupCollageSquarePNG(paths []string, memberCount int) ([]byte, error) {
	var imgs []image.Image
	for _, p := range paths {
		if p == "" {
			continue
		}
		img, err := decodeLocalImage(p)
		if err != nil {
			continue
		}
		imgs = append(imgs, img)
		if len(imgs) >= 3 {
			break
		}
	}
	if len(imgs) < 2 {
		return nil, errors.New("need at least 2 images for square group collage")
	}
	const size = 96
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	divider := color.NRGBA{R: 229, G: 231, B: 235, A: 255}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dst.SetNRGBA(x, y, divider)
		}
	}
	if memberCount >= 4 && len(imgs) >= 3 {
		drawTileCrop(dst, imgs[0], 0, 0, 47, 47)
		drawTileCrop(dst, imgs[1], 49, 0, 47, 47)
		drawTileCrop(dst, imgs[2], 0, 49, 47, 47)
		drawGroupCountTile(dst, 49, 49, 47, 47, memberCount)
	} else if memberCount >= 4 {
		drawTileCrop(dst, imgs[0], 0, 0, 47, 96)
		drawTileCrop(dst, imgs[1], 49, 0, 47, 47)
		drawGroupCountTile(dst, 49, 49, 47, 47, memberCount)
	} else if len(imgs) == 3 {
		drawTileCrop(dst, imgs[0], 0, 0, 47, 96)
		drawTileCrop(dst, imgs[1], 49, 0, 47, 47)
		drawTileCrop(dst, imgs[2], 49, 49, 47, 47)
	} else {
		drawTileCrop(dst, imgs[0], 0, 0, 47, 96)
		drawTileCrop(dst, imgs[1], 49, 0, 47, 96)
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// buildGroupPlaceholderSquarePNG draws a full-bleed 96x96 opaque blue square group icon.
func buildGroupPlaceholderSquarePNG() ([]byte, error) {
	const size = 96
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	bg := color.NRGBA{R: 0, G: 132, B: 255, A: 255}
	fgBack := color.NRGBA{R: 205, G: 232, B: 255, A: 255}
	fgFront := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	for y := 0; y < size; y++ {
		py := float64(y) + 0.5
		for x := 0; x < size; x++ {
			px := float64(x) + 0.5
			dst.SetNRGBA(x, y, bg)
			backHead := clamp01(8.5 - math.Hypot(px-59, py-36))
			backBody := 0.0
			if py <= 64.5 && py >= 46 {
				ed := math.Hypot((px-59)/14.5, (py-64)/14.5)
				backBody = clamp01((1.0-ed)*14.5 + 0.5)
				if py > 63.5 {
					backBody *= clamp01(64.5 - py)
				}
			}
			backCov := math.Max(backHead, backBody)
			if backCov > 0 {
				blendOver(dst, x, y, fgBack, backCov)
			}
			frontHead := clamp01(10.0 - math.Hypot(px-40, py-39))
			frontBody := 0.0
			if py <= 67.5 && py >= 48 {
				ed := math.Hypot((px-40)/18.0, (py-67)/15.5)
				frontBody = clamp01((1.0-ed)*16.0 + 0.5)
				if py > 66.5 {
					frontBody *= clamp01(67.5 - py)
				}
			}
			frontCov := math.Max(frontHead, frontBody)
			if frontCov > 0 {
				blendOver(dst, x, y, fgFront, frontCov)
			}
		}
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// buildGroupPlaceholderPNG draws a 96x96 Messenger blue circular group icon.
func buildGroupPlaceholderPNG() ([]byte, error) {
	const size = 96
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	bg := color.NRGBA{R: 0, G: 132, B: 255, A: 255}
	fgBack := color.NRGBA{R: 205, G: 232, B: 255, A: 255}
	fgFront := color.NRGBA{R: 255, G: 255, B: 255, A: 255}

	for y := 0; y < size; y++ {
		py := float64(y) + 0.5
		for x := 0; x < size; x++ {
			px := float64(x) + 0.5
			mainD := math.Hypot(px-48, py-48)
			mainCov := clamp01(44.5 - mainD)
			if mainCov <= 0 {
				continue
			}
			blendOver(dst, x, y, bg, mainCov)

			innerClip := clamp01(41.5 - mainD)
			if innerClip <= 0 {
				continue
			}
			// Back person (right)
			backHead := clamp01(8.5 - math.Hypot(px-59, py-36))
			backBody := 0.0
			if py <= 64.5 && py >= 46 {
				ed := math.Hypot((px-59)/14.5, (py-64)/14.5)
				backBody = clamp01((1.0-ed)*14.5 + 0.5)
				if py > 63.5 {
					backBody *= clamp01(64.5 - py)
				}
			}
			backCov := math.Max(backHead, backBody) * innerClip
			if backCov > 0 {
				blendOver(dst, x, y, fgBack, backCov)
			}

			// Front person (left)
			frontHead := clamp01(10.0 - math.Hypot(px-40, py-39))
			frontBody := 0.0
			if py <= 67.5 && py >= 48 {
				ed := math.Hypot((px-40)/18.0, (py-67)/15.5)
				frontBody = clamp01((1.0-ed)*16.0 + 0.5)
				if py > 66.5 {
					frontBody *= clamp01(67.5 - py)
				}
			}
			frontCov := math.Max(frontHead, frontBody) * innerClip
			if frontCov > 0 {
				blendOver(dst, x, y, fgFront, frontCov)
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type outgoingMediaData struct {
	fileName   string
	mimeType   string
	data       []byte
	isImage    bool
	isVideo    bool
	isVoice    bool
	durationMS int
	width      uint32
	height     uint32
}

func isBlockedExecutableExt(ext string) bool {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".exe", ".msi", ".bat", ".cmd", ".sh", ".apk", ".bar", ".dmg",
		".deb", ".rpm", ".jar", ".com", ".scr", ".vbs", ".ps1":
		return true
	}
	return false
}

func mimeForOutgoingExt(ext string) string {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	case ".mp4":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".avi":
		return "video/x-msvideo"
	case ".mkv":
		return "video/x-matroska"
	case ".webm":
		return "video/webm"
	case ".3gp":
		return "video/3gpp"
	case ".mp3", ".mpeg":
		return "audio/mpeg"
	case ".aac":
		return "audio/aac"
	case ".m4a":
		return "audio/mp4"
	case ".ogg":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	case ".flac":
		return "audio/flac"
	case ".amr":
		return "audio/amr"
	case ".pdf":
		return "application/pdf"
	case ".doc":
		return "application/msword"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xls":
		return "application/vnd.ms-excel"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".ppt":
		return "application/vnd.ms-powerpoint"
	case ".pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case ".txt":
		return "text/plain"
	case ".csv":
		return "text/csv"
	case ".rtf":
		return "application/rtf"
	case ".zip":
		return "application/zip"
	}
	return ""
}

func resolvePathForCheck(p string) string {
	cleaned := filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		cleaned = resolved
	}
	if abs, err := filepath.Abs(cleaned); err == nil {
		return abs
	}
	return cleaned
}

func pathWithinDir(target, dir string) bool {
	if target == "" || dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func outgoingLocalPath(filePath string) string {
	cleaned := strings.TrimSpace(filePath)
	if !strings.HasPrefix(cleaned, "file://") {
		return cleaned
	}
	uri, err := url.Parse(cleaned)
	if err != nil || uri.User != nil || uri.RawQuery != "" || uri.Fragment != "" ||
		(uri.Host != "" && !strings.EqualFold(uri.Host, "localhost")) || !filepath.IsAbs(uri.Path) {
		return ""
	}
	return uri.Path
}

func isBlockedOutgoingPath(filePath, blockedDataDir string) bool {
	cleaned := outgoingLocalPath(filePath)
	if cleaned == "" {
		return false
	}
	target := resolvePathForCheck(cleaned)
	if blockedDataDir != "" {
		resolvedStore := resolvePathForCheck(blockedDataDir)
		resolvedMedia := resolvePathForCheck(filepath.Join(blockedDataDir, "media"))
		if pathWithinDir(target, resolvedStore) && !pathWithinDir(target, resolvedMedia) {
			return true
		}
	}
	for _, sysDir := range []string{"/etc", "/proc", "/dev", "/var/rootdata"} {
		if pathWithinDir(target, resolvePathForCheck(sysDir)) {
			return true
		}
	}
	return false
}

func readOutgoingMedia(filePath string) (*outgoingMediaData, error) {
	cleaned := outgoingLocalPath(filePath)
	if cleaned == "" {
		return nil, fmt.Errorf("%w: file path is required", ErrBadInput)
	}
	ext := strings.ToLower(filepath.Ext(cleaned))
	if isBlockedExecutableExt(ext) {
		return nil, fmt.Errorf("%w: executable/installer files are not supported", ErrBadInput)
	}
	info, err := os.Stat(cleaned)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: file not found", ErrBadInput)
	}
	if info.Size() <= 0 {
		return nil, fmt.Errorf("%w: file is empty", ErrBadInput)
	}
	if info.Size() > maxMediaUploadSize {
		return nil, fmt.Errorf("%w: file exceeds 25 MB limit", ErrBadInput)
	}
	data, err := os.ReadFile(cleaned)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	fileName := sanitizeFileName(filepath.Base(cleaned))
	if fileName == "" {
		fileName = "attachment.bin"
	}
	mimeType := mimeForOutgoingExt(ext)
	if mimeType == "" {
		mimeType = mime.TypeByExtension(ext)
		if semi := strings.IndexByte(mimeType, ';'); semi >= 0 {
			mimeType = strings.TrimSpace(mimeType[:semi])
		}
	}
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
		if semi := strings.IndexByte(mimeType, ';'); semi >= 0 {
			mimeType = strings.TrimSpace(mimeType[:semi])
		}
	} else if mimeType == "application/ogg" {
		mimeType = "audio/ogg"
	}
	if mimeType == "image/png" {
		data = trimPNGTrailing(data)
	}
	isImage := strings.HasPrefix(mimeType, "image/")
	isVideo := strings.HasPrefix(mimeType, "video/")
	var w, h uint32
	if isImage {
		if cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(data)); cfgErr == nil && cfg.Width > 0 && cfg.Height > 0 {
			w = uint32(cfg.Width)
			h = uint32(cfg.Height)
		}
	}
	return &outgoingMediaData{
		fileName: fileName,
		mimeType: mimeType,
		data:     data,
		isImage:  isImage,
		isVideo:  isVideo,
		width:    w,
		height:   h,
	}, nil
}

func trimPNGTrailing(data []byte) []byte {
	const pngSig = "\x89PNG\r\n\x1a\n"
	if len(data) < 20 || string(data[:8]) != pngSig {
		return data
	}
	pos := 8
	for pos+12 <= len(data) {
		chunkLen := uint32(data[pos])<<24 | uint32(data[pos+1])<<16 | uint32(data[pos+2])<<8 | uint32(data[pos+3])
		if chunkLen > uint32(len(data)-pos-12) {
			return data
		}
		chunkType := string(data[pos+4 : pos+8])
		next := pos + 12 + int(chunkLen)
		if chunkType == "IEND" {
			if next < len(data) {
				return data[:next]
			}
			return data
		}
		pos = next
	}
	return data
}

func compressOutgoingImage(media *outgoingMediaData) {
	if media == nil || !media.isImage || media.mimeType == "image/gif" {
		return
	}
	cfg, _, cfgErr := image.DecodeConfig(bytes.NewReader(media.data))
	if cfgErr != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxDecodeImagePixels {
		return
	}
	src, _, err := image.Decode(bytes.NewReader(media.data))
	if err != nil {
		return
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return
	}
	const maxEdge = 1600
	dw, dh := sw, sh
	if sw > maxEdge || sh > maxEdge {
		if sw >= sh {
			dw = maxEdge
			dh = int(math.Round(float64(sh) * float64(maxEdge) / float64(sw)))
		} else {
			dh = maxEdge
			dw = int(math.Round(float64(sw) * float64(maxEdge) / float64(sh)))
		}
		if dw < 1 {
			dw = 1
		}
		if dh < 1 {
			dh = 1
		}
	}
	hasAlpha := imageHasAlpha(src)
	if hasAlpha && dw == sw && dh == sh && strings.EqualFold(media.mimeType, "image/png") {
		return
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := b.Min.Y + y*sh/dh
		for x := 0; x < dw; x++ {
			sx := b.Min.X + x*sw/dw
			r, g, bl, a := src.At(sx, sy).RGBA()
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(r >> 8),
				G: uint8(g >> 8),
				B: uint8(bl >> 8),
				A: uint8(a >> 8),
			})
		}
	}
	var buf bytes.Buffer
	if hasAlpha {
		if err := png.Encode(&buf, dst); err != nil {
			return
		}
		if buf.Len() > 0 && (dw != sw || dh != sh || !strings.EqualFold(media.mimeType, "image/png") || buf.Len() < len(media.data)) {
			media.data = buf.Bytes()
			media.mimeType = "image/png"
			media.width = uint32(dw)
			media.height = uint32(dh)
			base := strings.TrimSuffix(media.fileName, filepath.Ext(media.fileName))
			if base == "" {
				base = "photo"
			}
			media.fileName = base + ".png"
		}
		return
	}
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82}); err != nil {
		return
	}
	if buf.Len() > 0 && (dw != sw || dh != sh || buf.Len() < len(media.data)) {
		media.data = buf.Bytes()
		media.mimeType = "image/jpeg"
		media.width = uint32(dw)
		media.height = uint32(dh)
		base := strings.TrimSuffix(media.fileName, filepath.Ext(media.fileName))
		if base == "" {
			base = "photo"
		}
		media.fileName = base + ".jpg"
	}
}

func clampThumb400(w, h uint32) (uint32, uint32) {
	if w == 0 || h == 0 {
		return 400, 400
	}
	if w <= 400 && h <= 400 {
		return w, h
	}
	if w >= h {
		return 400, uint32((uint64(h) * 400) / uint64(w))
	}
	return uint32((uint64(w) * 400) / uint64(h)), 400
}

func wrapOutgoingE2EEMedia(media *outgoingMediaData, up whatsmeow.UploadResponse) (waConsumerApplication.ConsumerApplication_Content_Content, error) {
	return wrapOutgoingE2EEMediaWithCaption(media, up, "")
}

func captionTextProto(caption string) *waCommon.MessageText {
	if strings.TrimSpace(caption) == "" {
		return &waCommon.MessageText{}
	}
	return &waCommon.MessageText{Text: proto.String(caption)}
}

func wrapOutgoingE2EEMediaWithCaption(media *outgoingMediaData, up whatsmeow.UploadResponse, caption string) (waConsumerApplication.ConsumerApplication_Content_Content, error) {
	tw, th := clampThumb400(media.width, media.height)
	anc := &waMediaTransport.WAMediaTransport_Ancillary{
		FileLength: proto.Uint64(uint64(len(media.data))),
		Mimetype:   proto.String(media.mimeType),
	}
	if media.isImage {
		anc.Thumbnail = &waMediaTransport.WAMediaTransport_Ancillary_Thumbnail{
			ThumbnailWidth:  proto.Uint32(tw),
			ThumbnailHeight: proto.Uint32(th),
		}
	}
	if up.ObjectID != "" {
		anc.ObjectID = proto.String(up.ObjectID)
	}
	transport := &waMediaTransport.WAMediaTransport{
		Integral: &waMediaTransport.WAMediaTransport_Integral{
			FileSHA256:        up.FileSHA256,
			MediaKey:          up.MediaKey,
			FileEncSHA256:     up.FileEncSHA256,
			DirectPath:        proto.String(up.DirectPath),
			MediaKeyTimestamp: proto.Int64(time.Now().Unix()),
		},
		Ancillary: anc,
	}
	if media.isImage && !strings.EqualFold(media.mimeType, "image/gif") {
		w := media.width
		h := media.height
		if w == 0 || h == 0 {
			w, h = tw, th
		}
		imgMsg := &waConsumerApplication.ConsumerApplication_ImageMessage{
			Caption: captionTextProto(caption),
		}
		if err := imgMsg.Set(&waMediaTransport.ImageTransport{
			Integral: &waMediaTransport.ImageTransport_Integral{Transport: transport},
			Ancillary: &waMediaTransport.ImageTransport_Ancillary{
				Height: proto.Uint32(h),
				Width:  proto.Uint32(w),
			},
		}); err != nil {
			return nil, err
		}
		return &waConsumerApplication.ConsumerApplication_Content_ImageMessage{ImageMessage: imgMsg}, nil
	}
	if media.isVideo || strings.EqualFold(media.mimeType, "image/gif") {
		isGif := strings.EqualFold(media.mimeType, "image/gif")
		vidMsg := &waConsumerApplication.ConsumerApplication_VideoMessage{
			Caption: captionTextProto(caption),
		}
		vidAnc := &waMediaTransport.VideoTransport_Ancillary{
			Caption: captionTextProto(caption),
		}
		if isGif {
			vidAnc.GifPlayback = proto.Bool(true)
			if media.width > 0 {
				vidAnc.Width = proto.Uint32(media.width)
			}
			if media.height > 0 {
				vidAnc.Height = proto.Uint32(media.height)
			}
		}
		if err := vidMsg.Set(&waMediaTransport.VideoTransport{
			Integral:  &waMediaTransport.VideoTransport_Integral{Transport: transport},
			Ancillary: vidAnc,
		}); err != nil {
			return nil, err
		}
		return &waConsumerApplication.ConsumerApplication_Content_VideoMessage{VideoMessage: vidMsg}, nil
	}
	if media.isVoice || strings.HasPrefix(media.mimeType, "audio/") {
		sec := (media.durationMS + 500) / 1000
		if sec < 1 {
			sec = 1
		}
		audioMsg := &waConsumerApplication.ConsumerApplication_AudioMessage{
			PTT: proto.Bool(media.isVoice),
		}
		if err := audioMsg.Set(&waMediaTransport.AudioTransport{
			Integral: &waMediaTransport.AudioTransport_Integral{Transport: transport},
			Ancillary: &waMediaTransport.AudioTransport_Ancillary{
				Seconds: proto.Uint32(uint32(sec)),
			},
		}); err != nil {
			return nil, err
		}
		return &waConsumerApplication.ConsumerApplication_Content_AudioMessage{AudioMessage: audioMsg}, nil
	}
	docMsg := &waConsumerApplication.ConsumerApplication_DocumentMessage{
		FileName: proto.String(media.fileName),
	}
	if err := docMsg.Set(&waMediaTransport.DocumentTransport{
		Integral:  &waMediaTransport.DocumentTransport_Integral{Transport: transport},
		Ancillary: &waMediaTransport.DocumentTransport_Ancillary{},
	}); err != nil {
		return nil, err
	}
	return &waConsumerApplication.ConsumerApplication_Content_DocumentMessage{DocumentMessage: docMsg}, nil
}
