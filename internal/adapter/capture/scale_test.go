package capture

import "testing"

func TestComputeTargetSizeNative(t *testing.T) {
	w, h := computeTargetSize(1920, 1080, 0)
	if w != 1920 || h != 1080 {
		t.Fatalf("expected 1920x1080, got %dx%d", w, h)
	}
}

func TestComputeTargetSizeNoDownscaleWhenNarrower(t *testing.T) {
	w, h := computeTargetSize(1280, 720, 1600)
	if w != 1280 || h != 720 {
		t.Fatalf("expected 1280x720, got %dx%d", w, h)
	}
}

func TestComputeTargetSizeDownscaleKeepsAspect(t *testing.T) {
	w, h := computeTargetSize(1920, 1080, 1280)
	if w != 1280 {
		t.Fatalf("expected width 1280, got %d", w)
	}
	expectedH := 720
	if h != expectedH {
		t.Fatalf("expected height %d, got %d", expectedH, h)
	}
}

func TestComputeTargetSizeClampsToOne(t *testing.T) {
	w, h := computeTargetSize(4000, 4, 1)
	if w != 1 {
		t.Fatalf("expected width 1, got %d", w)
	}
	if h < 1 {
		t.Fatalf("expected height >= 1, got %d", h)
	}
}

func TestComputeTargetSizeTallScreen(t *testing.T) {
	w, h := computeTargetSize(1600, 900, 800)
	if w != 800 {
		t.Fatalf("expected width 800, got %d", w)
	}
	if h != 450 {
		t.Fatalf("expected height 450, got %d", h)
	}
}
