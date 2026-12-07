package protocol

import (
	"bytes"
	"testing"
)

func TestHandshakeRoundTrip(t *testing.T) {
	want := Handshake{
		MaxX:        11180,
		MaxY:        15340,
		ResX:        2832,
		ResY:        2064,
		MaxPressure: 4096,
		MaxDistance: 65535,
		TiltMin:     -9000,
		TiltMax:     9000,
		Orientation: OrientationLandscapeCW,
	}
	raw := want.Encode()
	got, err := ReadHandshake(bytes.NewReader(raw[:]))
	if err != nil {
		t.Fatalf("ReadHandshake failed: %v", err)
	}
	if got != want {
		t.Fatalf("handshake mismatch: got %+v, want %+v", got, want)
	}
}

func TestFrameRoundTrip(t *testing.T) {
	want := Frame{
		Kind:  MsgInputEvent,
		Type:  3,
		Code:  26,
		Value: -4250,
	}
	raw := EncodeFrame(want)
	got, err := ReadFrame(bytes.NewReader(raw[:]))
	if err != nil {
		t.Fatalf("ReadFrame failed: %v", err)
	}
	if got != want {
		t.Fatalf("frame mismatch: got %+v, want %+v", got, want)
	}
}

func TestParseOrientation(t *testing.T) {
	cases := map[string]Orientation{
		"portrait":         OrientationPortrait,
		"landscape":        OrientationLandscapeCW,
		"landscape-cw":     OrientationLandscapeCW,
		"landscape-ccw":    OrientationLandscapeCCW,
		"portrait-flipped": OrientationPortraitFlipped,
	}
	for in, want := range cases {
		got, err := ParseOrientation(in)
		if err != nil || got != want {
			t.Fatalf("ParseOrientation(%q) = (%v, %v), want (%v, nil)", in, got, err, want)
		}
	}
	if _, err := ParseOrientation("bogus"); err == nil {
		t.Fatal("expected error for invalid orientation")
	}
}
