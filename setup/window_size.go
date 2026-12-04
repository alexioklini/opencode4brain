//go:build darwin || windows

package main

// windowSize: the window's first size – wide enough for the chat list beside the chat
// (1400 × 900), but at most 92 % of the free screen, never below the smallest size.
func windowSize(screenWidth, screenHeight int) (int, int) {
	w, h := 1400, 900
	if screenWidth > 0 {
		w = min(w, screenWidth*92/100)
	}
	if screenHeight > 0 {
		h = min(h, screenHeight*92/100)
	}
	return max(w, 760), max(h, 560)
}
