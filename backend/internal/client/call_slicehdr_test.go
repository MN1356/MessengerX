package client

import (
	"bytes"
	"testing"
)

func buildTestSliceNAL(nalHeader byte, firstMB, sliceType, ppsID uint, payloadBits []uint) []byte {
	var bw bitWriter
	bw.ue(firstMB)
	bw.ue(sliceType)
	bw.ue(ppsID)
	for _, b := range payloadBits {
		bw.bit(b)
	}
	// RBSP stop one bit + zero alignment
	bw.bit(1)
	for bw.n%8 != 0 {
		bw.bit(0)
	}
	out := []byte{nalHeader}
	return append(out, escapeH264RBSP(bw.b)...)
}

func TestNormalizeH264SliceHeader_IDR7To2(t *testing.T) {
	payload := []uint{1, 0, 1, 1, 0, 0, 1, 0, 1, 1}
	in := buildTestSliceNAL(0x65, 0, 7, 0, payload)
	out := normalizeH264SliceHeader(in)

	rbsp := unescapeH264RBSP(out[1:])
	br := bitReader{b: rbsp}
	mb, ok1 := br.ue()
	st, ok2 := br.ue()
	pps, ok3 := br.ue()
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("failed parsing rewritten header: ok=(%v,%v,%v)", ok1, ok2, ok3)
	}
	if mb != 0 || st != 2 || pps != 0 {
		t.Fatalf("got (mb=%d, st=%d, pps=%d), want (0, 2, 0)", mb, st, pps)
	}
	if br.pos > 8 {
		t.Fatalf("header took %d bits, expected <= 8 bits to fit inside nal[1]", br.pos)
	}
	for i, want := range payload {
		got, ok := br.bit()
		if !ok || got != want {
			t.Fatalf("payload bit %d mismatch: got=%d ok=%v want=%d", i, got, ok, want)
		}
	}
	stopBit, ok := br.bit()
	if !ok || stopBit != 1 {
		t.Fatalf("missing RBSP stop bit: got=%d ok=%v", stopBit, ok)
	}
	// Idempotent
	if again := normalizeH264SliceHeader(out); !bytes.Equal(again, out) {
		t.Fatalf("expected idempotent rewrite: first=%x second=%x", out, again)
	}
}

func TestNormalizeH264SliceHeader_P5To0(t *testing.T) {
	payload := []uint{0, 1, 0, 1, 1}
	in := buildTestSliceNAL(0x61, 0, 5, 0, payload)
	out := normalizeH264SliceHeader(in)

	rbsp := unescapeH264RBSP(out[1:])
	br := bitReader{b: rbsp}
	mb, ok1 := br.ue()
	st, ok2 := br.ue()
	pps, ok3 := br.ue()
	if !ok1 || !ok2 || !ok3 || mb != 0 || st != 0 || pps != 0 {
		t.Fatalf("got (mb=%d, st=%d, pps=%d, ok=%v/%v/%v), want (0, 0, 0)", mb, st, pps, ok1, ok2, ok3)
	}
	for i, want := range payload {
		got, ok := br.bit()
		if !ok || got != want {
			t.Fatalf("payload bit %d mismatch: got=%d ok=%v want=%d", i, got, ok, want)
		}
	}
}

func TestNormalizeH264SliceHeader_PassthroughAndEscaping(t *testing.T) {
	// Non-VCL SPS/PPS and short NALs stay untouched.
	sps := []byte{0x67, 0x42, 0xe0, 0x1f}
	if got := normalizeH264SliceHeader(sps); !bytes.Equal(got, sps) {
		t.Fatalf("SPS modified: %x", got)
	}
	short := []byte{0x65, 0x88}
	if got := normalizeH264SliceHeader(short); !bytes.Equal(got, short) {
		t.Fatalf("short NAL modified: %x", got)
	}
	// Already short slice_type=2 stays untouched.
	alreadyShort := buildTestSliceNAL(0x65, 0, 2, 0, []uint{1, 0, 1})
	if got := normalizeH264SliceHeader(alreadyShort); !bytes.Equal(got, alreadyShort) {
		t.Fatalf("short slice_type modified: got=%x want=%x", got, alreadyShort)
	}
	// Emulation-prevention bytes (0x00 0x00 0x03) round-trip cleanly.
	payload := make([]uint, 24) // 24 zero bits -> triggers 00 00 03 escaping
	in := buildTestSliceNAL(0x65, 0, 7, 0, payload)
	out := normalizeH264SliceHeader(in)
	rbsp := unescapeH264RBSP(out[1:])
	br := bitReader{b: rbsp}
	_, _ = br.ue()
	st, ok := br.ue()
	_, _ = br.ue()
	if !ok || st != 2 {
		t.Fatalf("emulation-prevention round-trip failed: st=%d ok=%v", st, ok)
	}
	for i := 0; i < 24; i++ {
		got, ok := br.bit()
		if !ok || got != 0 {
			t.Fatalf("zero payload bit %d corrupted: got=%d ok=%v", i, got, ok)
		}
	}
	stopBit, ok := br.bit()
	if !ok || stopBit != 1 {
		t.Fatalf("missing RBSP stop bit after zero run: got=%d ok=%v", stopBit, ok)
	}
}
