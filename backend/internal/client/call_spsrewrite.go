package client

// Adapted from MessX Lite v25 (spsrewrite.go, AGPL-3.0):
// Rewrites outgoing H.264 SPS VUI bitstream restrictions to match WebRTC SpsVuiRewriter
// so remote SFrame verification authenticates identical SPS bytes.

func webrtcRewriteSPS(nal []byte) []byte {
	if len(nal) < 4 || nal[0]&0x1f != 7 {
		return nal
	}
	rbsp := unescapeH264RBSP(nal[1:])
	br := bitReader{b: rbsp}
	ok := true
	u := func(n int) uint {
		var v uint
		for i := 0; i < n; i++ {
			b, good := br.bit()
			if !good {
				ok = false
				return 0
			}
			v = v<<1 | b
		}
		return v
	}
	ue := func() uint {
		v, good := br.ue()
		if !good {
			ok = false
		}
		return v
	}
	se := func() { ue() }

	profile := u(8)
	u(16) // constraint flags, level
	ue()  // sps id
	switch profile {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		if ue() == 3 {
			u(1)
		}
		ue()
		ue()
		u(1)
		if u(1) == 1 {
			return nal
		}
	}
	ue() // log2_max_frame_num_minus4
	switch ue() {
	case 0:
		ue()
	case 1:
		u(1)
		se()
		se()
		n := ue()
		if n > 255 {
			return nal
		}
		for i := uint(0); i < n; i++ {
			se()
		}
	}
	maxRef := ue()
	u(1)
	ue()
	ue()
	if u(1) == 0 {
		u(1)
	}
	u(1)
	if u(1) == 1 {
		ue()
		ue()
		ue()
		ue()
	}
	if !ok {
		return nal
	}
	vuiPos := br.pos
	vuiPresent := u(1)
	if !ok {
		return nal
	}

	var bw bitWriter
	bw.copyBits(rbsp, 0, vuiPos)
	bw.bit(1) // vui_parameters_present_flag
	rewritten := false
	addRestriction := func() {
		bw.bit(1)
		bw.ue(2)
		bw.ue(1)
		bw.ue(16)
		bw.ue(16)
		bw.ue(0)
		bw.ue(maxRef)
	}
	if vuiPresent == 0 {
		bw.bit(0)
		bw.bit(0)
		bw.bit(0)
		for i := 0; i < 5; i++ {
			bw.bit(0)
		}
		bw.bit(1)
		addRestriction()
		rewritten = true
	} else {
		start := br.pos
		if u(1) == 1 {
			if u(8) == 255 {
				u(32)
			}
		}
		if u(1) == 1 {
			u(1)
		}
		if u(1) == 1 {
			u(4)
			if u(1) == 1 {
				u(24)
			}
		}
		if u(1) == 1 {
			ue()
			ue()
		}
		if u(1) == 1 {
			u(32)
			u(32)
			u(1)
		}
		hrd := func() {
			n := ue()
			if n > 31 {
				ok = false
				return
			}
			u(8)
			for i := uint(0); i <= n; i++ {
				ue()
				ue()
				u(1)
			}
			u(20)
		}
		nalHRD := u(1)
		if nalHRD == 1 {
			hrd()
		}
		vclHRD := u(1)
		if vclHRD == 1 {
			hrd()
		}
		if nalHRD == 1 || vclHRD == 1 {
			u(1)
		}
		u(1)
		if !ok {
			return nal
		}
		bw.copyBits(rbsp, start, br.pos)
		restriction := u(1)
		bw.bit(1)
		if restriction == 0 {
			addRestriction()
			rewritten = true
		} else {
			s2 := br.pos
			u(1)
			ue()
			ue()
			ue()
			ue()
			if !ok {
				return nal
			}
			bw.copyBits(rbsp, s2, br.pos)
			reorder := ue()
			decBuf := ue()
			if !ok {
				return nal
			}
			bw.ue(0)
			bw.ue(maxRef)
			if reorder != 0 || decBuf > maxRef {
				rewritten = true
			}
		}
	}
	if !ok || !rewritten {
		return nal
	}
	bw.copyBits(rbsp, br.pos, len(rbsp)*8)
	for bw.n%8 != 0 {
		bw.bit(0)
	}
	out := make([]byte, 0, len(nal)+8)
	out = append(out, nal[0])
	return append(out, escapeH264RBSP(bw.b)...)
}
