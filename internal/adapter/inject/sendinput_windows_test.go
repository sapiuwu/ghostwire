//go:build windows

package inject

import (
	"testing"
	"unsafe"

	"ghostwire/internal/domain/input"
)

func TestWinInputSizeMatchesInputUnion(t *testing.T) {
	if got := unsafe.Sizeof(winInput{}); got != 40 {
		t.Fatalf("winInput size = %d, want 40", got)
	}
}

func TestMouseInputFitsUnion(t *testing.T) {
	if got := unsafe.Sizeof(mouseInput{}); got > 32 {
		t.Fatalf("mouseInput size = %d, must fit in 32-byte union", got)
	}
}

func TestKeybdInputFitsUnion(t *testing.T) {
	if got := unsafe.Sizeof(keybdInput{}); got > 32 {
		t.Fatalf("keybdInput size = %d, must fit in 32-byte union", got)
	}
}

func TestMouseInputOfSetsTypeAndPayload(t *testing.T) {
	src := mouseInput{Dx: 1234, Dy: 5678, MouseData: 9, DwFlags: mouseEventFMove}
	w := mouseInputOf(src)
	if w.Type != inputMouse {
		t.Fatalf("type = %d, want %d", w.Type, inputMouse)
	}
	got := *(*mouseInput)(unsafe.Pointer(&w.Data[0]))
	if got != src {
		t.Fatalf("payload mismatch: got %+v want %+v", got, src)
	}
}

func TestKeybdInputOfSetsTypeAndPayload(t *testing.T) {
	src := keybdInput{WVk: 0x41, DwFlags: keyEventFKeyUp}
	w := keybdInputOf(src)
	if w.Type != inputKeyboard {
		t.Fatalf("type = %d, want %d", w.Type, inputKeyboard)
	}
	got := *(*keybdInput)(unsafe.Pointer(&w.Data[0]))
	if got != src {
		t.Fatalf("payload mismatch: got %+v want %+v", got, src)
	}
}

func TestButtonFlags(t *testing.T) {
	cases := []struct {
		button input.MouseButton
		down   bool
		want   uint32
	}{
		{input.MouseLeft, true, mouseEventFLeftDown},
		{input.MouseLeft, false, mouseEventFLeftUp},
		{input.MouseRight, true, mouseEventFRightDown},
		{input.MouseRight, false, mouseEventFRightUp},
		{input.MouseMiddle, true, mouseEventFMiddleDown},
		{input.MouseMiddle, false, mouseEventFMiddleUp},
		{input.MouseX1, true, mouseEventFXDown},
		{input.MouseX1, false, mouseEventFXUp},
		{input.MouseX2, true, mouseEventFXDown},
	}
	for _, c := range cases {
		if got := buttonFlags(c.button, c.down); got != c.want {
			t.Errorf("buttonFlags(%d,%v) = %#x, want %#x", c.button, c.down, got, c.want)
		}
	}
}

func TestButtonData(t *testing.T) {
	if got := buttonData(input.MouseX1); got != xbutton1 {
		t.Errorf("X1 data = %d, want %d", got, xbutton1)
	}
	if got := buttonData(input.MouseX2); got != xbutton2 {
		t.Errorf("X2 data = %d, want %d", got, xbutton2)
	}
	if got := buttonData(input.MouseLeft); got != 0 {
		t.Errorf("left data = %d, want 0", got)
	}
}
