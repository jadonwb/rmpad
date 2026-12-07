//go:build linux

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigRoundTripAndResolve(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rmpad", "config.json")

	// Missing config returns empty Config without error.
	empty, err := loadConfigFrom(path)
	if err != nil {
		t.Fatalf("loadConfigFrom missing: %v", err)
	}
	if _, ok := empty.resolveTablet(""); ok {
		t.Fatalf("expected no tablet in empty config")
	}

	cfg := Config{
		DefaultTablet: "Paper Pro",
		Tablets: []TabletConfig{
			{Name: "Paper Pro", Mode: "ssh", Host: "root@10.11.99.1"},
			{Name: "Studio rM2", Mode: "tcp", TCP: "10.11.99.2:2002", Orientation: "landscape", Stretch: boolPtr(false)},
		},
	}
	if err := saveConfigTo(path, cfg); err != nil {
		t.Fatalf("saveConfigTo: %v", err)
	}

	loaded, err := loadConfigFrom(path)
	if err != nil {
		t.Fatalf("loadConfigFrom: %v", err)
	}
	if len(loaded.Tablets) != 2 {
		t.Fatalf("got %d tablets, want 2", len(loaded.Tablets))
	}
	def, ok := loaded.resolveTablet("")
	if !ok || def.Name != "Paper Pro" || def.Port != 2002 || def.Orientation != "auto" || !def.stretchEnabled() {
		t.Fatalf("unexpected default tablet: %+v (ok=%v)", def, ok)
	}
	named, ok := loaded.resolveTablet("studio rm2")
	if !ok || named.Mode != "tcp" || named.TCP != "10.11.99.2:2002" || named.stretchEnabled() {
		t.Fatalf("unexpected named tablet: %+v (ok=%v)", named, ok)
	}
	if _, ok := loaded.resolveTablet("missing"); ok {
		t.Fatalf("expected missing tablet lookup to fail")
	}
}

func TestParseRegionFormats(t *testing.T) {
	cases := []struct {
		in   string
		want rect
	}{
		{"100,50 800x600", rect{X: 100, Y: 50, W: 800, H: 600}},
		{"100,50,800,600", rect{X: 100, Y: 50, W: 800, H: 600}},
		{"800x600+100+50", rect{X: 100, Y: 50, W: 800, H: 600}},
		{"-1920,0 1920x1080", rect{X: -1920, Y: 0, W: 1920, H: 1080}},
	}
	for _, tc := range cases {
		got, err := parseRegion(tc.in)
		if err != nil {
			t.Fatalf("parseRegion(%q): %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("parseRegion(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
	if _, err := parseRegion("bad"); err == nil {
		t.Fatalf("expected error for invalid region")
	}
}

func TestResolvePickedGeometry(t *testing.T) {
	mons := []hyprMonitor{
		{
			Name:    "DP-1",
			X:       0,
			Y:       0,
			Width:   1920,
			Height:  1080,
			Scale:   1.0,
			Focused: true,
		},
	}
	mons[0].ActiveWorkspace.ID = 1

	clients := []hyprClient{
		{
			Address: "0xabc123",
			At:      [2]int{200, 100},
			Size:    [2]int{1000, 800},
			Class:   "sketch",
			Title:   "Sketch",
			Mapped:  true,
		},
	}
	clients[0].Workspace.ID = 1

	// Monitor tag from omarchy-capture-region --match-monitor
	got, err := resolvePickedGeometry("monitor:DP-1", mons, clients)
	if err != nil || got.Kind != "monitor" || got.Value != "DP-1" {
		t.Fatalf("monitor pick = %+v, %v", got, err)
	}

	// Single-clicking a window snaps to its rect -> locks dynamically to window address
	got, err = resolvePickedGeometry("200,100 1000x800", mons, clients)
	if err != nil || got.Kind != "window" || got.Value != "0xabc123" {
		t.Fatalf("window pick = %+v, %v", got, err)
	}

	// Dragging an arbitrary region -> locks to fixed region
	got, err = resolvePickedGeometry("50,60 400x300", mons, clients)
	if err != nil || got.Kind != "region" || got.Value != "50,60,400,300" {
		t.Fatalf("region pick = %+v, %v", got, err)
	}
}

func TestSessionControllerRPC(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RMPAD_RUNTIME_DIR", dir)

	var applied TargetSpec
	stoppedCh := make(chan struct{}, 1)
	sc, err := newSessionController(
		SessionStatus{
			TabletName:  "Paper Pro",
			Transport:   "root@10.11.99.1",
			TargetKind:  "desktop",
			TargetLabel: "Whole Desktop",
		},
		func(target TargetSpec, _ *bool) error {
			applied = target
			return nil
		},
		func() {
			select {
			case stoppedCh <- struct{}{}:
			default:
			}
		},
	)
	if err != nil {
		t.Fatalf("newSessionController: %v", err)
	}
	defer sc.Close("")

	st, ok := queryRunningStatus()
	if !ok || !st.Running || st.TabletName != "Paper Pro" {
		t.Fatalf("queryRunningStatus = %+v, ok=%v", st, ok)
	}

	newTarget := TargetSpec{Kind: "region", Value: "10,20,300,400", Label: "Region 300x400 @ 10,20"}
	resp, err := sendControlRequest(controlRequest{Cmd: "set_target", Target: &newTarget})
	if err != nil || !resp.OK {
		t.Fatalf("set_target failed: resp=%+v err=%v", resp, err)
	}
	if applied != newTarget {
		t.Fatalf("applied target = %+v, want %+v", applied, newTarget)
	}

	resp, err = sendControlRequest(controlRequest{Cmd: "stop"})
	if err != nil || !resp.OK {
		t.Fatalf("stop failed: resp=%+v err=%v", resp, err)
	}
	<-stoppedCh
	sc.Close("")

	data, err := os.ReadFile(stateFilePath())
	if err != nil {
		t.Fatalf("read state.json: %v", err)
	}
	var final SessionStatus
	if err := json.Unmarshal(data, &final); err != nil {
		t.Fatalf("unmarshal state.json: %v", err)
	}
	if final.Running {
		t.Fatalf("expected final state.json running=false")
	}
}

func TestDesktopBoundingRectAndTransform(t *testing.T) {
	mons := []hyprMonitor{
		{Name: "DP-1", X: 0, Y: 0, Width: 2560, Height: 1440, Scale: 1.0, Transform: 0},
		{Name: "DP-2", X: 2560, Y: 0, Width: 1920, Height: 1080, Scale: 1.0, Transform: 1},
	}
	r2 := monitorLogicalRect(mons[1])
	if r2.W != 1080 || r2.H != 1920 {
		t.Fatalf("rotated monitor rect = %+v, want 1080x1920", r2)
	}
	all, ok := desktopBoundingRect(mons)
	if !ok || all != (rect{X: 0, Y: 0, W: 3640, H: 1920}) {
		t.Fatalf("desktopBoundingRect = %+v (ok=%v)", all, ok)
	}
}
