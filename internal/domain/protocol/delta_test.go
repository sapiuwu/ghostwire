package protocol_test

import (
	"bytes"
	"testing"

	"ghostwire/internal/domain/protocol"
)

func TestEncodeDecodeDeltaRoundtrip(t *testing.T) {
	w, h := 4, 3
	rects := []protocol.DeltaRect{
		{X: 0, Y: 0, W: 4, H: 1},
		{X: 1, Y: 2, W: 2, H: 1},
	}
	band1 := make([]byte, 4*1*4)
	band2 := make([]byte, 2*1*4)
	for i := range band1 {
		band1[i] = byte(i + 1)
	}
	for i := range band2 {
		band2[i] = byte(200 - i)
	}
	payload := protocol.EncodeDelta(rects, [][]byte{band1, band2})

	target := make([]byte, w*h*4)
	if err := protocol.DecodeDelta(payload, target, w, h); err != nil {
		t.Fatalf("DecodeDelta failed: %v", err)
	}
	if !bytes.Equal(target[0:16], band1) {
		t.Errorf("first band mismatch")
	}
	row2 := 2 * w * 4
	if !bytes.Equal(target[row2+4:row2+4+8], band2) {
		t.Errorf("second band mismatch")
	}
}

func TestDecodeDeltaRejectsOutOfBounds(t *testing.T) {
	rects := []protocol.DeltaRect{{X: 3, Y: 0, W: 4, H: 1}}
	payload := protocol.EncodeDelta(rects, [][]byte{make([]byte, 4*4)})
	target := make([]byte, 4*3*4)
	if err := protocol.DecodeDelta(payload, target, 4, 3); err == nil {
		t.Fatal("expected out-of-bounds error")
	}
}

func TestDiffRectsDetectsChangedRow(t *testing.T) {
	w, h := 4, 3
	prev := make([]byte, w*h*4)
	cur := make([]byte, w*h*4)
	cur[w*4] = 255 // change row 1, first byte
	rects, pixels := protocol.DiffRects(cur, prev, w, h)
	if len(rects) != 1 {
		t.Fatalf("expected 1 rect, got %d", len(rects))
	}
	if rects[0].Y != 1 || rects[0].H != 1 {
		t.Errorf("expected row 1, got y=%d h=%d", rects[0].Y, rects[0].H)
	}
	if len(pixels[0]) != w*4 {
		t.Errorf("expected %d bytes, got %d", w*4, len(pixels[0]))
	}
}

func TestDiffRectsFullOnSizeChange(t *testing.T) {
	w, h := 4, 3
	cur := make([]byte, w*h*4)
	rects, _ := protocol.DiffRects(cur, nil, w, h)
	if len(rects) != 1 || rects[0].W != 4 || rects[0].H != 3 {
		t.Fatalf("expected full-frame rect, got %+v", rects)
	}
}
