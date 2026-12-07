//go:build linux

package main

import "testing"

func TestFitAspectLandscapeInWideWindow(t *testing.T) {
	// 1600x1000 window, 4:3 tablet (15340/11180 ≈ 1.372) -> fit height=1000, width=1372, centered X
	win := rect{X: 100, Y: 50, W: 1600, H: 1000}
	got := fitAspect(win, 15340.0/11180.0, false)
	if got.H != 1000 || got.Y != 50 {
		t.Fatalf("expected full height 1000 @ y=50, got %+v", got)
	}
	if got.W < 1370 || got.W > 1374 {
		t.Fatalf("expected width ~1372, got %+v", got)
	}
	if got.X != 100+(1600-got.W)/2 {
		t.Fatalf("expected centered X, got %+v", got)
	}
}

func TestFitAspectPortraitInWideWindow(t *testing.T) {
	// 1600x1000 window, portrait tablet (11180/15340 ≈ 0.729) -> fit height=1000, width=729, centered X
	win := rect{X: 0, Y: 0, W: 1600, H: 1000}
	got := fitAspect(win, 11180.0/15340.0, false)
	if got.H != 1000 || got.W < 727 || got.W > 731 {
		t.Fatalf("unexpected portrait fit: %+v", got)
	}
}

func TestFitAspectStretch(t *testing.T) {
	win := rect{X: 20, Y: 30, W: 1200, H: 800}
	got := fitAspect(win, 0.73, true)
	if got != win {
		t.Fatalf("stretch should return original rect, got %+v", got)
	}
}

func TestParseAndApplyInsets(t *testing.T) {
	in, err := parseInsets("90,0,30,0")
	if err != nil {
		t.Fatalf("parseInsets failed: %v", err)
	}
	got := applyInsets(rect{X: 10, Y: 20, W: 1000, H: 700}, in)
	want := rect{X: 10, Y: 110, W: 1000, H: 580}
	if got != want {
		t.Fatalf("applyInsets = %+v, want %+v", got, want)
	}
}

func TestIntersectRectScrollingLayout(t *testing.T) {
	mon := rect{X: 0, Y: 0, W: 1600, H: 900}
	// Window scrolled off-screen to the right (only 2px sliver visible)
	offscreen := rect{X: 1598, Y: 39, W: 1564, H: 848}
	got := intersectRect(offscreen, mon)
	if got.W != 2 {
		t.Fatalf("expected 2px sliver, got %+v", got)
	}
	// Window scrolled into view
	onscreen := rect{X: 18, Y: 39, W: 1564, H: 848}
	got2 := intersectRect(onscreen, mon)
	if got2 != onscreen {
		t.Fatalf("expected full onscreen rect, got %+v", got2)
	}
}
