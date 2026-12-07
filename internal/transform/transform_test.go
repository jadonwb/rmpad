package transform

import (
	"math"
	"testing"

	"github.com/jadonwb/rmpad/internal/protocol"
)

func TestPortraitMatchesCalibratedPaperProCorners(t *testing.T) {
	g := Geometry{MaxX: 11180, MaxY: 15340}

	// Top-left tap (0, 0) -> (0, 0)
	_, cX, vX := MapEvent(EvAbs, AbsX, 0, g, protocol.OrientationPortrait)
	_, cY, vY := MapEvent(EvAbs, AbsY, 0, g, protocol.OrientationPortrait)
	if cX != AbsX || cY != AbsY || vX != 0 || vY != 0 {
		t.Fatalf("portrait top-left = (%d:%d, %d:%d), want (0:0, 1:0)", cX, vX, cY, vY)
	}

	// Bottom-right tap (MaxX, MaxY) -> (NormalizedMax, NormalizedMax)
	_, cX, vX = MapEvent(EvAbs, AbsX, g.MaxX, g, protocol.OrientationPortrait)
	_, cY, vY = MapEvent(EvAbs, AbsY, g.MaxY, g, protocol.OrientationPortrait)
	if cX != AbsX || cY != AbsY || vX != NormalizedMax || vY != NormalizedMax {
		t.Fatalf("portrait bottom-right = (%d:%d, %d:%d), want (0:%d, 1:%d)", cX, vX, cY, vY, NormalizedMax, NormalizedMax)
	}
}

func TestLandscapeCWRotationCorners(t *testing.T) {
	g := Geometry{MaxX: 11180, MaxY: 15340}

	// Portrait bottom-left (0, MaxY) becomes Landscape CW top-left (0, 0)
	_, c1, v1 := MapEvent(EvAbs, AbsX, 0, g, protocol.OrientationLandscapeCW)
	_, c2, v2 := MapEvent(EvAbs, AbsY, g.MaxY, g, protocol.OrientationLandscapeCW)
	if c1 != AbsY || v1 != 0 || c2 != AbsX || v2 != 0 {
		t.Fatalf("landscape CW top-left = (%d:%d, %d:%d), want (Y:0, X:0)", c1, v1, c2, v2)
	}

	// Portrait top-right (MaxX, 0) becomes Landscape CW bottom-right (Max, Max)
	_, c1, v1 = MapEvent(EvAbs, AbsX, g.MaxX, g, protocol.OrientationLandscapeCW)
	_, c2, v2 = MapEvent(EvAbs, AbsY, 0, g, protocol.OrientationLandscapeCW)
	if c1 != AbsY || v1 != NormalizedMax || c2 != AbsX || v2 != NormalizedMax {
		t.Fatalf("landscape CW bottom-right = (%d:%d, %d:%d), want (Y:%d, X:%d)", c1, v1, c2, v2, NormalizedMax, NormalizedMax)
	}
}

func TestLandscapeCCWRotationCorners(t *testing.T) {
	g := Geometry{MaxX: 11180, MaxY: 15340}

	// Portrait top-right (MaxX, 0) becomes Landscape CCW top-left (0, 0)
	_, c1, v1 := MapEvent(EvAbs, AbsX, g.MaxX, g, protocol.OrientationLandscapeCCW)
	_, c2, v2 := MapEvent(EvAbs, AbsY, 0, g, protocol.OrientationLandscapeCCW)
	if c1 != AbsY || v1 != 0 || c2 != AbsX || v2 != 0 {
		t.Fatalf("landscape CCW top-left = (%d:%d, %d:%d), want (Y:0, X:0)", c1, v1, c2, v2)
	}
}

func TestAspectRatio(t *testing.T) {
	g := Geometry{MaxX: 11180, MaxY: 15340}
	pRatio := g.AspectRatio(protocol.OrientationPortrait)
	lRatio := g.AspectRatio(protocol.OrientationLandscapeCW)
	if math.Abs(pRatio-(11180.0/15340.0)) > 1e-6 {
		t.Fatalf("portrait ratio = %f", pRatio)
	}
	if math.Abs(lRatio-(15340.0/11180.0)) > 1e-6 {
		t.Fatalf("landscape ratio = %f", lRatio)
	}
}
