package capture

import "math"

func computeTargetSize(screenW, screenH, maxWidth int) (int, int) {
	if maxWidth <= 0 || screenW <= maxWidth {
		return screenW, screenH
	}
	w := int(math.Max(1, float64(maxWidth)))
	h := int(math.Max(1, math.Round(float64(screenH)*float64(w)/float64(screenW))))
	return w, h
}
