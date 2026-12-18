package protocol

import (
	"encoding/binary"

	"ghostwire/internal/domain"
)

type DeltaRect struct {
	X uint16
	Y uint16
	W uint16
	H uint16
}

// EncodeDelta builds a delta payload: u32 rectCount, then rects, then pixel data.
func EncodeDelta(rects []DeltaRect, pixels [][]byte) []byte {
	headerLen := 4 + len(rects)*8
	total := headerLen
	for _, p := range pixels {
		total += len(p)
	}
	buf := make([]byte, total)
	binary.BigEndian.PutUint32(buf[0:4], uint32(len(rects)))
	off := 4
	for _, r := range rects {
		binary.BigEndian.PutUint16(buf[off:off+2], r.X)
		binary.BigEndian.PutUint16(buf[off+2:off+4], r.Y)
		binary.BigEndian.PutUint16(buf[off+4:off+6], r.W)
		binary.BigEndian.PutUint16(buf[off+6:off+8], r.H)
		off += 8
	}
	for _, p := range pixels {
		copy(buf[off:], p)
		off += len(p)
	}
	return buf
}

// DecodeDelta parses a delta payload and patches them into target (BGRA, width*height*4).
func DecodeDelta(data []byte, target []byte, width, height int) error {
	if len(data) < 4 {
		return domain.NewError(domain.ErrProtocol, "truncated delta header")
	}
	count := int(binary.BigEndian.Uint32(data[0:4]))
	if count < 0 || count > 4096 {
		return domain.NewError(domain.ErrProtocol, "invalid delta rect count")
	}
	rects := make([]DeltaRect, count)
	off := 4
	stride := width * 4
	for i := 0; i < count; i++ {
		if off+8 > len(data) {
			return domain.NewError(domain.ErrProtocol, "truncated delta rect")
		}
		rects[i] = DeltaRect{
			X: binary.BigEndian.Uint16(data[off : off+2]),
			Y: binary.BigEndian.Uint16(data[off+2 : off+4]),
			W: binary.BigEndian.Uint16(data[off+4 : off+6]),
			H: binary.BigEndian.Uint16(data[off+6 : off+8]),
		}
		off += 8
	}
	for i := 0; i < count; i++ {
		x := int(rects[i].X)
		y := int(rects[i].Y)
		w := int(rects[i].W)
		h := int(rects[i].H)
		if x < 0 || y < 0 || w < 0 || h < 0 || x+w > width || y+h > height {
			return domain.NewError(domain.ErrProtocol, "delta rect out of bounds")
		}
		need := w * h * 4
		if off+need > len(data) {
			return domain.NewError(domain.ErrProtocol, "truncated delta pixels")
		}
		for row := 0; row < h; row++ {
			src := off + row*w*4
			dst := (y+row)*stride + x*4
			copy(target[dst:dst+w*4], data[src:src+w*4])
		}
		off += need
	}
	return nil
}

// DiffRects compares current and previous BGRA buffers and returns the changed
// rectangles (coalesced into row bands when they line up, otherwise per-row).
func DiffRects(current, previous []byte, width, height int) ([]DeltaRect, [][]byte) {
	if previous == nil || len(previous) != len(current) {
		rect := DeltaRect{X: 0, Y: 0, W: uint16(width), H: uint16(height)}
		return []DeltaRect{rect}, [][]byte{current}
	}
	stride := width * 4
	var rects []DeltaRect
	var pixels [][]byte

	y := 0
	for y < height {
		rowChanged := false
		base := y * stride
		for x := 0; x < stride; x++ {
			if current[base+x] != previous[base+x] {
				rowChanged = true
				break
			}
		}
		if !rowChanged {
			y++
			continue
		}
		start := y
		for y < height {
			base := y * stride
			changed := false
			for x := 0; x < stride; x++ {
				if current[base+x] != previous[base+x] {
					changed = true
					break
				}
			}
			if !changed {
				break
			}
			y++
		}
		h := y - start
		band := make([]byte, h*stride)
		copy(band, current[start*stride:(start+h)*stride])
		rects = append(rects, DeltaRect{X: 0, Y: uint16(start), W: uint16(width), H: uint16(h)})
		pixels = append(pixels, band)
	}
	return rects, pixels
}
