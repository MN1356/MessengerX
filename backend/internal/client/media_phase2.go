package client

import (
	"bufio"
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
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxDecodeImagePixels     = 16 * 1000 * 1000 // ~64 MiB RGBA worst case
	maxDecodeGifCanvasPixels = 2 * 1000 * 1000  // ~8 MiB RGBA canvas
	maxDecodeGifTotalPixels  = 32 * 1000 * 1000 // ~32 MiB paletted frames across all GIF frames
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
	s := outgoingLocalPath(raw)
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

// checkGifPixelBudget validates canvas dimensions and total frame*pixel budget before gif.DecodeAll
// so a small compressed GIF bomb cannot OOM the 85 MiB BB10 daemon.
func checkGifPixelBudget(f *os.File) error {
	cfg, err := gif.DecodeConfig(f)
	if err != nil {
		return fmt.Errorf("decode gif config: %w", err)
	}
	canvasPx := int64(cfg.Width) * int64(cfg.Height)
	if cfg.Width <= 0 || cfg.Height <= 0 || canvasPx > maxDecodeGifCanvasPixels {
		return fmt.Errorf("%w: gif dimensions exceed memory limit", ErrBadInput)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(f, 4096)
	var hdr [13]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return err
	}
	if hdr[10]&0x80 != 0 {
		gctSize := 3 * (1 << ((hdr[10] & 0x07) + 1))
		if _, err := io.CopyN(io.Discard, r, int64(gctSize)); err != nil {
			return err
		}
	}
	skipSubBlocks := func() error {
		for {
			sz, err := r.ReadByte()
			if err != nil {
				return err
			}
			if sz == 0 {
				return nil
			}
			if _, err := io.CopyN(io.Discard, r, int64(sz)); err != nil {
				return err
			}
		}
	}
	var totalPx int64
	for {
		b, err := r.ReadByte()
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}
		switch b {
		case 0x3B: // Trailer
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return err
			}
			return nil
		case 0x21: // Extension
			if _, err := r.ReadByte(); err != nil {
				return err
			}
			if err := skipSubBlocks(); err != nil {
				return err
			}
		case 0x2C: // Image Descriptor
			var desc [9]byte
			if _, err := io.ReadFull(r, desc[:]); err != nil {
				return err
			}
			fw := int64(desc[4]) | int64(desc[5])<<8
			fh := int64(desc[6]) | int64(desc[7])<<8
			framePx := fw * fh
			if framePx <= 0 {
				framePx = canvasPx
			}
			totalPx += framePx
			if totalPx > maxDecodeGifTotalPixels {
				return fmt.Errorf("%w: gif frame budget exceeds memory limit", ErrBadInput)
			}
			if desc[8]&0x80 != 0 {
				lctSize := 3 * (1 << ((desc[8] & 0x07) + 1))
				if _, err := io.CopyN(io.Discard, r, int64(lctSize)); err != nil {
					return err
				}
			}
			if _, err := r.ReadByte(); err != nil { // LZW min code size
				return err
			}
			if err := skipSubBlocks(); err != nil {
				return err
			}
		default:
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return err
			}
			return nil
		}
	}
	_, err = f.Seek(0, io.SeekStart)
	return err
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

	if err := checkGifPixelBudget(f); err != nil {
		return nil, err
	}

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
			enc := png.Encoder{CompressionLevel: png.BestSpeed}
			if encErr := enc.Encode(&buf, scaled); encErr == nil {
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

	cfg, _, cfgErr := image.DecodeConfig(f)
	if cfgErr != nil {
		return "", fmt.Errorf("decode image config: %w", cfgErr)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxDecodeImagePixels {
		return "", fmt.Errorf("%w: image dimensions exceed memory limit", ErrBadInput)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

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
	switch s := src.(type) {
	case *image.RGBA:
		for y := 0; y < sh; y++ {
			rowOff := s.PixOffset(b.Min.X, b.Min.Y+y)
			dx := (sh - 1 - y) * 4
			for x := 0; x < sw; x++ {
				si := rowOff + x*4
				di := x*dst.Stride + dx
				dst.Pix[di+0] = s.Pix[si+0]
				dst.Pix[di+1] = s.Pix[si+1]
				dst.Pix[di+2] = s.Pix[si+2]
				dst.Pix[di+3] = s.Pix[si+3]
			}
		}
	case *image.NRGBA:
		for y := 0; y < sh; y++ {
			rowOff := s.PixOffset(b.Min.X, b.Min.Y+y)
			dx := (sh - 1 - y) * 4
			for x := 0; x < sw; x++ {
				si := rowOff + x*4
				di := x*dst.Stride + dx
				a := uint32(s.Pix[si+3])
				if a == 255 {
					dst.Pix[di+0] = s.Pix[si+0]
					dst.Pix[di+1] = s.Pix[si+1]
					dst.Pix[di+2] = s.Pix[si+2]
					dst.Pix[di+3] = 255
				} else if a > 0 {
					dst.Pix[di+0] = uint8((uint32(s.Pix[si+0]) * a) / 255)
					dst.Pix[di+1] = uint8((uint32(s.Pix[si+1]) * a) / 255)
					dst.Pix[di+2] = uint8((uint32(s.Pix[si+2]) * a) / 255)
					dst.Pix[di+3] = uint8(a)
				}
			}
		}
	case *image.YCbCr:
		for y := 0; y < sh; y++ {
			sy := b.Min.Y + y
			dx := (sh - 1 - y) * 4
			for x := 0; x < sw; x++ {
				sx := b.Min.X + x
				yi := s.YOffset(sx, sy)
				ci := s.COffset(sx, sy)
				r, g, bl := color.YCbCrToRGB(s.Y[yi], s.Cb[ci], s.Cr[ci])
				di := x*dst.Stride + dx
				dst.Pix[di+0] = r
				dst.Pix[di+1] = g
				dst.Pix[di+2] = bl
				dst.Pix[di+3] = 255
			}
		}
	default:
		for y := 0; y < sh; y++ {
			for x := 0; x < sw; x++ {
				r, g, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
				dst.SetRGBA(sh-1-y, x, color.RGBA{
					R: uint8(r >> 8),
					G: uint8(g >> 8),
					B: uint8(bl >> 8),
					A: uint8(a >> 8),
				})
			}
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
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		encErr = enc.Encode(outF, dst)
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
