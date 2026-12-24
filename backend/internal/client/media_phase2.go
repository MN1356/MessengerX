package client

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// GifFramesResult holds cached extracted PNG frames for an animated GIF.
type GifFramesResult struct {
	Animated bool     `json:"animated"`
	DelayMs  int      `json:"delay_ms"`
	Frames   []string `json:"frames"`
}

func gifPathKey(cleanPath string) string {
	sum := sha1.Sum([]byte(cleanPath))
	return hex.EncodeToString(sum[:8])
}

func cleanInputMediaPath(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "file://") {
		s = strings.TrimPrefix(s, "file://")
	}
	if s == "" {
		return ""
	}
	return filepath.Clean(s)
}

func downscaleNearest(src *image.RGBA, maxEdge int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= maxEdge && sh <= maxEdge {
		return src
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
	for y := 0; y < dh; y++ {
		sy := (y * sh) / dh
		for x := 0; x < dw; x++ {
			sx := (x * sw) / dw
			dst.SetRGBA(x, y, src.RGBAAt(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return dst
}

// ExtractGifFrames decodes an animated GIF into cached PNG frames on disk.
func (m *Manager) ExtractGifFrames(rawPath string) (*GifFramesResult, error) {
	clean := cleanInputMediaPath(rawPath)
	if clean == "" {
		return nil, fmt.Errorf("%w: empty gif path", ErrBadInput)
	}
	blockedDir := ""
	if m.store != nil {
		blockedDir = m.store.Dir()
	}
	if isBlockedOutgoingPath(clean, blockedDir) {
		return nil, fmt.Errorf("%w: access denied", ErrBadInput)
	}
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxMediaDownloadSize {
		return nil, fmt.Errorf("%w: invalid gif file", ErrBadInput)
	}

	cacheKey := gifPathKey(fmt.Sprintf("%s|%d|%d", clean, info.Size(), info.ModTime().UnixNano()))
	outDir := filepath.Join(m.mediaDir(), "gframes", cacheKey)
	manifestPath := filepath.Join(outDir, "manifest.json")
	if rawManifest, readErr := os.ReadFile(manifestPath); readErr == nil {
		var cached GifFramesResult
		if json.Unmarshal(rawManifest, &cached) == nil && (!cached.Animated || len(cached.Frames) > 1) {
			allOk := true
			for _, fp := range cached.Frames {
				if st, stErr := os.Stat(fp); stErr != nil || st.Size() == 0 {
					allOk = false
					break
				}
			}
			if allOk {
				return &cached, nil
			}
		}
	}

	f, err := os.Open(clean)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	g, err := gif.DecodeAll(f)
	if err != nil {
		return nil, fmt.Errorf("decode gif: %w", err)
	}
	if len(g.Image) <= 1 {
		res := &GifFramesResult{Animated: false, DelayMs: 0, Frames: []string{}}
		return res, nil
	}

	w, h := g.Config.Width, g.Config.Height
	if w <= 0 || h <= 0 {
		b := g.Image[0].Bounds()
		w, h = b.Dx(), b.Dy()
	}
	if w <= 0 || h <= 0 {
		return &GifFramesResult{Animated: false}, nil
	}

	const maxKeepFrames = 18
	const maxGifEdge = 260
	total := len(g.Image)
	step := 1
	if total > maxKeepFrames {
		step = (total + maxKeepFrames - 1) / maxKeepFrames
	}

	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return nil, err
	}

	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	prev := image.NewRGBA(image.Rect(0, 0, w, h))
	bgColor := color.RGBA{}
	if p, ok := g.Config.ColorModel.(color.Palette); ok && int(g.BackgroundIndex) < len(p) {
		r, gg, bb, aa := p[g.BackgroundIndex].RGBA()
		bgColor = color.RGBA{R: uint8(r >> 8), G: uint8(gg >> 8), B: uint8(bb >> 8), A: uint8(aa >> 8)}
	}

	var framePaths []string
	totalDelayMs := 0
	for i, frame := range g.Image {
		disposal := byte(gif.DisposalNone)
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		if disposal == gif.DisposalPrevious {
			copy(prev.Pix, canvas.Pix)
		}
		draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)

		d := 10
		if i < len(g.Delay) && g.Delay[i] > 0 {
			d = g.Delay[i]
		}
		totalDelayMs += d * 10

		if i%step == 0 && len(framePaths) < maxKeepFrames {
			frameName := fmt.Sprintf("f%02d.png", len(framePaths))
			scaled := downscaleNearest(canvas, maxGifEdge)
			var buf bytes.Buffer
			if encErr := png.Encode(&buf, scaled); encErr == nil {
				if outFile, wErr := writeMediaAtomic(outDir, frameName, buf.Bytes()); wErr == nil {
					framePaths = append(framePaths, outFile)
				}
			}
		}

		switch disposal {
		case gif.DisposalBackground:
			draw.Draw(canvas, frame.Bounds(), &image.Uniform{C: bgColor}, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			copy(canvas.Pix, prev.Pix)
		}
	}

	if len(framePaths) <= 1 {
		return &GifFramesResult{Animated: false}, nil
	}
	avgDelay := totalDelayMs / len(framePaths)
	if avgDelay < 60 {
		avgDelay = 60
	} else if avgDelay > 300 {
		avgDelay = 300
	}
	res := &GifFramesResult{
		Animated: true,
		DelayMs:  avgDelay,
		Frames:   framePaths,
	}
	if raw, mErr := json.Marshal(res); mErr == nil {
		_, _ = writeMediaAtomic(outDir, "manifest.json", raw)
	}
	return res, nil
}

// RotateImage90 rotates a local JPEG/PNG image 90 degrees clockwise and writes a temporary preview file.
func (m *Manager) RotateImage90(rawPath string) (string, error) {
	clean := cleanInputMediaPath(rawPath)
	if clean == "" {
		return "", fmt.Errorf("%w: empty image path", ErrBadInput)
	}
	blockedDir := ""
	if m.store != nil {
		blockedDir = m.store.Dir()
	}
	if isBlockedOutgoingPath(clean, blockedDir) {
		return "", fmt.Errorf("%w: access denied", ErrBadInput)
	}
	info, err := os.Stat(clean)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxMediaUploadSize {
		return "", fmt.Errorf("%w: invalid image file", ErrBadInput)
	}
	f, err := os.Open(clean)
	if err != nil {
		return "", err
	}
	defer f.Close()

	src, format, err := image.Decode(f)
	if err != nil {
		return "", fmt.Errorf("decode image: %w", err)
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return "", fmt.Errorf("%w: empty image", ErrBadInput)
	}
	dst := image.NewRGBA(image.Rect(0, 0, sh, sw))
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			dst.Set(sh-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}

	dir := m.mediaDir()
	_ = os.MkdirAll(dir, 0o700)
	ext := ".jpg"
	if strings.EqualFold(format, "png") || imageHasAlpha(src) {
		ext = ".png"
	}
	outPath := filepath.Join(dir, fmt.Sprintf("rot_%s_%d%s", gifPathKey(clean), time.Now().UnixMilli(), ext))
	outF, err := os.Create(outPath)
	if err != nil {
		return "", err
	}
	var encErr error
	if ext == ".png" {
		encErr = png.Encode(outF, dst)
	} else {
		encErr = jpeg.Encode(outF, dst, &jpeg.Options{Quality: 90})
	}
	closeErr := outF.Close()
	if encErr != nil {
		_ = os.Remove(outPath)
		return "", encErr
	}
	if closeErr != nil {
		_ = os.Remove(outPath)
		return "", closeErr
	}
	return outPath, nil
}
