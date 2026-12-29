package client

// Adapted from MessX Lite v24 (gfd.go & slicehdr.go, AGPL-3.0):
// RTP generic-frame-descriptor-00 extension and H.264 RBSP bit helpers.

const gfdURI = "http://www.webrtc.org/experiments/rtp-hdrext/generic-frame-descriptor-00"

// GFDIncoming offers generic-frame-descriptor-00 on SFU calls (incoming) so the SFU can route SFrame key/delta frames.
var GFDIncoming = true

func gfdBytes(first, last, key bool, frameID uint16, w, h int) []byte {
	b0 := byte(0x30)
	if first {
		b0 |= 0x80
	}
	if last {
		b0 |= 0x40
	}
	if !first {
		return []byte{b0}
	}
	out := []byte{0, 0x01, byte(frameID), byte(frameID >> 8)}
	if key {
		if w > 0 && h > 0 && w < 65536 && h < 65536 {
			out = append(out, byte(w>>8), byte(w), byte(h>>8), byte(h))
		}
	} else {
		b0 |= 0x08
		out = append(out, 1<<2)
	}
	out[0] = b0
	return out
}

func h264SPSResolution(sps []byte) (int, int) {
	if len(sps) < 5 || sps[0]&0x1f != 7 {
		return 0, 0
	}
	rbsp := unescapeH264RBSP(sps[1:])
	br := bitReader{b: rbsp}
	u := func(n int) (uint, bool) {
		var v uint
		for i := 0; i < n; i++ {
			b, ok := br.bit()
			if !ok {
				return 0, false
			}
			v = v<<1 | b
		}
		return v, true
	}
	profile, ok := u(8)
	if !ok {
		return 0, 0
	}
	if _, ok = u(16); !ok {
		return 0, 0
	}
	if _, ok = br.ue(); !ok {
		return 0, 0
	}
	chroma := uint(1)
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		if chroma, ok = br.ue(); !ok {
			return 0, 0
		}
		if chroma == 3 {
			if _, ok = u(1); !ok {
				return 0, 0
			}
		}
		if _, ok = br.ue(); !ok {
			return 0, 0
		}
		if _, ok = br.ue(); !ok {
			return 0, 0
		}
		if _, ok = u(1); !ok {
			return 0, 0
		}
		scaling, ok2 := u(1)
		if !ok2 || scaling == 1 {
			return 0, 0
		}
	}
	if _, ok = br.ue(); !ok {
		return 0, 0
	}
	pocType, ok := br.ue()
	if !ok {
		return 0, 0
	}
	switch pocType {
	case 0:
		if _, ok = br.ue(); !ok {
			return 0, 0
		}
	case 1:
		return 0, 0
	}
	if _, ok = br.ue(); !ok {
		return 0, 0
	}
	if _, ok = u(1); !ok {
		return 0, 0
	}
	wm, ok := br.ue()
	if !ok {
		return 0, 0
	}
	hm, ok := br.ue()
	if !ok {
		return 0, 0
	}
	frameMbsOnly, ok := u(1)
	if !ok {
		return 0, 0
	}
	if frameMbsOnly == 0 {
		if _, ok = u(1); !ok {
			return 0, 0
		}
	}
	if _, ok = u(1); !ok {
		return 0, 0
	}
	w := int(wm+1) * 16
	h := int(hm+1) * 16 * int(2-frameMbsOnly)
	crop, ok := u(1)
	if !ok {
		return 0, 0
	}
	if crop == 1 {
		var c [4]uint
		for i := range c {
			if c[i], ok = br.ue(); !ok {
				return 0, 0
			}
		}
		cx, cy := 1, int(2-frameMbsOnly)
		if chroma == 1 {
			cx, cy = 2, 2*int(2-frameMbsOnly)
		} else if chroma == 2 {
			cx = 2
		}
		w -= cx * int(c[0]+c[1])
		h -= cy * int(c[2]+c[3])
	}
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	return w, h
}

type bitReader struct {
	b   []byte
	pos int
}

func (r *bitReader) bit() (uint, bool) {
	if r.pos >= len(r.b)*8 {
		return 0, false
	}
	v := uint(r.b[r.pos/8]>>(7-uint(r.pos%8))) & 1
	r.pos++
	return v, true
}

func (r *bitReader) ue() (uint, bool) {
	zeros := 0
	for {
		b, ok := r.bit()
		if !ok || zeros > 31 {
			return 0, false
		}
		if b == 1 {
			break
		}
		zeros++
	}
	v := uint(0)
	for i := 0; i < zeros; i++ {
		b, ok := r.bit()
		if !ok {
			return 0, false
		}
		v = v<<1 | b
	}
	return (1 << uint(zeros)) - 1 + v, true
}

type bitWriter struct {
	b []byte
	n int
}

func (w *bitWriter) bit(v uint) {
	if w.n%8 == 0 {
		w.b = append(w.b, 0)
	}
	if v&1 == 1 {
		w.b[len(w.b)-1] |= 1 << (7 - uint(w.n%8))
	}
	w.n++
}

func (w *bitWriter) ue(v uint) {
	x := v + 1
	bits := 0
	for t := x; t > 0; t >>= 1 {
		bits++
	}
	for i := 0; i < bits-1; i++ {
		w.bit(0)
	}
	for i := bits - 1; i >= 0; i-- {
		w.bit(x >> uint(i))
	}
}

func (w *bitWriter) copyBits(src []byte, from, to int) {
	if from >= to {
		return
	}
	needBytes := (w.n + (to - from) + 7) / 8
	if cap(w.b) < needBytes {
		nb := make([]byte, len(w.b), needBytes)
		copy(nb, w.b)
		w.b = nb
	}
	for from < to && w.n%8 != 0 {
		w.bit(uint(src[from/8] >> (7 - uint(from%8))))
		from++
	}
	shift := uint(from % 8)
	if shift == 0 {
		nBytes := (to - from) / 8
		if nBytes > 0 {
			w.b = append(w.b, src[from/8:from/8+nBytes]...)
			w.n += nBytes * 8
			from += nBytes * 8
		}
	} else {
		for from+8 <= to {
			idx := from / 8
			b := (src[idx] << shift) | (src[idx+1] >> (8 - shift))
			w.b = append(w.b, b)
			w.n += 8
			from += 8
		}
	}
	for from < to {
		w.bit(uint(src[from/8] >> (7 - uint(from%8))))
		from++
	}
}

// escapeH264RBSP inserts emulation-prevention bytes (0x00 0x00 0x03).
func escapeH264RBSP(in []byte) []byte {
	out := make([]byte, 0, len(in)+len(in)/64+4)
	zeros := 0
	for _, c := range in {
		if zeros >= 2 && c <= 3 {
			out = append(out, 3)
			zeros = 0
		}
		out = append(out, c)
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}
