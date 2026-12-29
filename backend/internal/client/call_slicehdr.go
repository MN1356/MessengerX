package client

// normalizeH264SliceHeader rewrites H.264 VCL slice_type values 5..9 ("all slices")
// to their equivalent short forms 0..4 (e.g. 7 -> 2 for IDR) so first_mb_in_slice,
// slice_type, and pic_parameter_set_id fit inside the unencrypted SFrame prefix bytes.
func normalizeH264SliceHeader(nal []byte) []byte {
	if len(nal) < 3 {
		return nal
	}
	nt := nal[0] & 0x1f
	if nt != 1 && nt != 5 {
		return nal
	}
	rbsp := unescapeH264RBSP(nal[1:])
	br := bitReader{b: rbsp}
	firstMB, ok1 := br.ue()
	sliceType, ok2 := br.ue()
	ppsID, ok3 := br.ue()
	if !ok1 || !ok2 || !ok3 || sliceType < 5 || sliceType > 9 {
		return nal
	}

	var bw bitWriter
	bw.ue(firstMB)
	bw.ue(sliceType - 5)
	bw.ue(ppsID)

	lastOne := -1
	for i := len(rbsp) - 1; i >= 0; i-- {
		if rbsp[i] != 0 {
			for bit := 0; bit < 8; bit++ {
				if (rbsp[i]>>uint(bit))&1 != 0 {
					lastOne = i*8 + (7 - bit)
					break
				}
			}
			break
		}
	}
	endBit := len(rbsp) * 8
	if lastOne >= br.pos {
		endBit = lastOne + 1
	}
	if br.pos < endBit {
		bw.copyBits(rbsp, br.pos, endBit)
	}
	for bw.n%8 != 0 {
		bw.bit(0)
	}

	out := make([]byte, 0, 1+len(bw.b)+len(bw.b)/64)
	out = append(out, nal[0])
	return append(out, escapeH264RBSP(bw.b)...)
}
