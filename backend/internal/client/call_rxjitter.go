package client

// Adapted from MessX Lite v26 (callgo/rxjitter.go, AGPL-3.0):
// Sequence-ordered H.264 RTP frame assembly that drops broken frames and requests an IDR keyframe.

import "time"

const (
	rxMaxWait    = 200 * time.Millisecond
	rxMaxPackets = 600
)

type rxPkt struct {
	seq     uint16
	ts      uint32
	marker  bool
	payload []byte
}

type rxFrame struct {
	ts   uint32
	pkts [][]byte
	key  bool
}

type rxStats struct {
	frames, lostFrames, late, recovered, skipped uint64
}

type videoJitter struct {
	buf      map[uint16]*rxPkt
	started  bool
	next     uint16
	gapSince time.Time
	highest  uint16
	needKey  bool
	st       rxStats
}

func newVideoJitter() *videoJitter {
	return &videoJitter{buf: map[uint16]*rxPkt{}, needKey: true}
}

func seqBefore(a, b uint16) bool { return a != b && b-a < 0x8000 }

func h264PacketIsKey(p []byte) bool {
	if len(p) == 0 {
		return false
	}
	switch p[0] & 0x1f {
	case 5, 7:
		return true
	case 28:
		return len(p) > 1 && p[1]&0x80 != 0 && p[1]&0x1f == 5
	case 24:
		for off := 1; off+3 <= len(p); {
			n := int(p[off])<<8 | int(p[off+1])
			if n == 0 || off+2+n > len(p) {
				break
			}
			if t := p[off+2] & 0x1f; t == 5 || t == 7 {
				return true
			}
			off += 2 + n
		}
	}
	return false
}

func (j *videoJitter) push(p rxPkt, now time.Time) (out []rxFrame, wantKey bool) {
	if !j.started {
		j.started = true
		j.next = p.seq
		j.highest = p.seq
	}
	if seqBefore(p.seq, j.next) {
		j.st.late++
		return nil, j.needKey
	}
	if p.seq-j.next > 3000 {
		j.buf = map[uint16]*rxPkt{}
		j.next = p.seq
		j.needKey = true
		j.gapSince = time.Time{}
		j.highest = p.seq
	}
	if _, dup := j.buf[p.seq]; dup {
		return nil, j.needKey
	}
	if seqBefore(p.seq, j.highest) {
		j.st.recovered++
	} else {
		j.highest = p.seq
	}
	j.buf[p.seq] = &p
	for {
		s := j.next
		complete := false
		for {
			q := j.buf[s]
			if q == nil {
				break
			}
			if q.marker {
				complete = true
				break
			}
			s++
			if s == j.next {
				break
			}
		}
		if complete {
			f := rxFrame{ts: j.buf[j.next].ts}
			for x := j.next; ; x++ {
				q := j.buf[x]
				f.pkts = append(f.pkts, q.payload)
				if h264PacketIsKey(q.payload) {
					f.key = true
				}
				delete(j.buf, x)
				if x == s {
					break
				}
			}
			j.next = s + 1
			j.gapSince = time.Time{}
			j.st.frames++
			if f.key {
				j.needKey = false
			}
			if j.needKey {
				j.st.skipped++
				continue
			}
			out = append(out, f)
			continue
		}
		if len(j.buf) == 0 {
			break
		}
		if j.gapSince.IsZero() {
			j.gapSince = now
		}
		if now.Sub(j.gapSince) < rxMaxWait && len(j.buf) < rxMaxPackets {
			break
		}
		var end uint16
		found := false
		for x := range j.buf {
			if j.buf[x].marker && (!found || seqBefore(x, end)) {
				end, found = x, true
			}
		}
		if !found {
			if len(j.buf) >= rxMaxPackets {
				j.buf = map[uint16]*rxPkt{}
				j.started = false
				j.needKey = true
				j.gapSince = time.Time{}
				j.st.lostFrames++
			}
			break
		}
		for x := range j.buf {
			if !seqBefore(end, x) {
				delete(j.buf, x)
			}
		}
		j.next = end + 1
		j.gapSince = time.Time{}
		j.st.lostFrames++
		j.needKey = true
	}
	return out, j.needKey
}
