//go:build linux

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type rect struct {
	X int
	Y int
	W int
	H int
}

type insets struct {
	Top    int
	Right  int
	Bottom int
	Left   int
}

func parseInsets(s string) (insets, error) {
	if strings.TrimSpace(s) == "" {
		return insets{}, nil
	}
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return insets{}, fmt.Errorf("inset must be top,right,bottom,left (got %q)", s)
	}
	vals := make([]int, 4)
	for i, p := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || v < 0 {
			return insets{}, fmt.Errorf("invalid inset value %q", p)
		}
		vals[i] = v
	}
	return insets{Top: vals[0], Right: vals[1], Bottom: vals[2], Left: vals[3]}, nil
}

func applyInsets(r rect, in insets) rect {
	w := r.W - in.Left - in.Right
	h := r.H - in.Top - in.Bottom
	if w < 16 {
		w = r.W
		in.Left = 0
	}
	if h < 16 {
		h = r.H
		in.Top = 0
	}
	return rect{X: r.X + in.Left, Y: r.Y + in.Top, W: w, H: h}
}

func intersectRect(a, b rect) rect {
	x0 := max(a.X, b.X)
	y0 := max(a.Y, b.Y)
	x1 := min(a.X+a.W, b.X+b.W)
	y1 := min(a.Y+a.H, b.Y+b.H)
	if x1 <= x0 || y1 <= y0 {
		return rect{}
	}
	return rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// fitAspect fits a tablet of aspect ratio (width/height) centered inside bounds,
// unless stretch is true in which case bounds is returned unchanged.
func fitAspect(bounds rect, aspect float64, stretch bool) rect {
	if stretch || aspect <= 0 || bounds.W <= 0 || bounds.H <= 0 {
		return bounds
	}
	boxAspect := float64(bounds.W) / float64(bounds.H)
	if boxAspect > aspect {
		// Box is wider than tablet: fit height, center horizontally
		w := int(math.Round(float64(bounds.H) * aspect))
		return rect{
			X: bounds.X + (bounds.W-w)/2,
			Y: bounds.Y,
			W: w,
			H: bounds.H,
		}
	}
	// Box is taller than tablet: fit width, center vertically
	h := int(math.Round(float64(bounds.W) / aspect))
	return rect{
		X: bounds.X,
		Y: bounds.Y + (bounds.H-h)/2,
		W: bounds.W,
		H: h,
	}
}

type hyprClient struct {
	Address      string `json:"address"`
	At           [2]int `json:"at"`
	Size         [2]int `json:"size"`
	Class        string `json:"class"`
	InitialClass string `json:"initialClass"`
	Title        string `json:"title"`
	Mapped       bool   `json:"mapped"`
	Hidden       bool   `json:"hidden"`
	Workspace    struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"workspace"`
}

type hyprMonitor struct {
	Name            string  `json:"name"`
	X               int     `json:"x"`
	Y               int     `json:"y"`
	Width           int     `json:"width"`
	Height          int     `json:"height"`
	Scale           float64 `json:"scale"`
	Transform       int     `json:"transform"`
	Focused         bool    `json:"focused"`
	ActiveWorkspace struct {
		ID int `json:"id"`
	} `json:"activeWorkspace"`
}

type hyprDevices struct {
	Tablets []struct {
		Name string `json:"name"`
	} `json:"tablets"`
}

func hyprlandAvailable() bool {
	return os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != ""
}

func queryHyprClients() ([]hyprClient, error) {
	out, err := exec.Command("hyprctl", "clients", "-j").Output()
	if err != nil {
		return nil, fmt.Errorf("hyprctl clients -j: %w", err)
	}
	var clients []hyprClient
	if err := json.Unmarshal(out, &clients); err != nil {
		return nil, err
	}
	return clients, nil
}

type windowSummary struct {
	Address   string `json:"address"`
	Class     string `json:"class"`
	Title     string `json:"title"`
	Label     string `json:"label"`
	Workspace int    `json:"workspace"`
	X         int    `json:"x"`
	Y         int    `json:"y"`
	W         int    `json:"w"`
	H         int    `json:"h"`
}

type monitorSummary struct {
	Name    string `json:"name"`
	Focused bool   `json:"focused"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	W       int    `json:"w"`
	H       int    `json:"h"`
}

func listHyprWindows(asJSON bool) error {
	clients, err := queryHyprClients()
	if err != nil {
		return err
	}
	if asJSON {
		out := make([]windowSummary, 0, len(clients))
		for _, c := range clients {
			if !c.Mapped || c.Hidden || c.Size[0] <= 0 || c.Size[1] <= 0 {
				continue
			}
			out = append(out, windowSummary{
				Address:   c.Address,
				Class:     c.Class,
				Title:     c.Title,
				Label:     windowDisplayLabel(c),
				Workspace: c.Workspace.ID,
				X:         c.At[0],
				Y:         c.At[1],
				W:         c.Size[0],
				H:         c.Size[1],
			})
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	for _, c := range clients {
		if !c.Mapped {
			continue
		}
		fmt.Printf("%-14s  ws=%-3d  %4dx%-4d @ %4d,%-4d  class=%-18s  title=%q\n",
			c.Address, c.Workspace.ID, c.Size[0], c.Size[1], c.At[0], c.At[1], c.Class, c.Title)
	}
	return nil
}

func listHyprMonitors(asJSON bool) error {
	mons, err := queryHyprMonitors()
	if err != nil {
		return err
	}
	if asJSON {
		out := make([]monitorSummary, 0, len(mons))
		for _, m := range mons {
			r := monitorLogicalRect(m)
			out = append(out, monitorSummary{
				Name:    m.Name,
				Focused: m.Focused,
				X:       r.X,
				Y:       r.Y,
				W:       r.W,
				H:       r.H,
			})
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	for _, m := range mons {
		r := monitorLogicalRect(m)
		star := " "
		if m.Focused {
			star = "*"
		}
		fmt.Printf("%s %-12s  %4dx%-4d @ %4d,%-4d\n", star, m.Name, r.W, r.H, r.X, r.Y)
	}
	return nil
}

type hyprMapper struct {
	deviceName string
	inset      insets
	verbose    bool
	onChange   func(label string, mapped rect, visible bool)

	mu            sync.Mutex
	target        TargetSpec
	regionRect    rect
	stretch       bool
	aspect        float64
	lastApplied   rect
	hasApplied    bool
	targetVisible atomic.Bool
	syncSeq       atomic.Uint64
	stopCh        chan struct{}
	stopOnce      sync.Once
}

func newHyprMapper(target TargetSpec, in insets, stretch, verbose bool) (*hyprMapper, error) {
	if target.Kind == "" {
		target.Kind = "desktop"
	}
	var rr rect
	if target.Kind == "region" {
		var err error
		rr, err = parseRegion(target.Value)
		if err != nil {
			return nil, err
		}
	}
	if !hyprlandAvailable() {
		return nil, nil
	}
	m := &hyprMapper{
		target:     target,
		regionRect: rr,
		inset:      in,
		stretch:    stretch,
		verbose:    verbose,
		stopCh:     make(chan struct{}),
	}
	// Non-window targets are always visible; window mode starts false until verified visible.
	m.targetVisible.Store(target.Kind != "window")
	return m, nil
}

func (m *hyprMapper) SetOnChange(fn func(label string, mapped rect, visible bool)) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

func (m *hyprMapper) SetTarget(target TargetSpec, stretch *bool) error {
	if target.Kind == "" {
		target.Kind = "desktop"
	}
	var rr rect
	if target.Kind == "region" {
		var err error
		rr, err = parseRegion(target.Value)
		if err != nil {
			return err
		}
	}
	if m == nil {
		return nil
	}
	m.mu.Lock()
	m.target = target
	m.regionRect = rr
	if stretch != nil {
		m.stretch = *stretch
	}
	m.hasApplied = false
	m.mu.Unlock()
	m.targetVisible.Store(target.Kind != "window")
	m.Sync()
	return nil
}

// IsTargetVisible reports whether the locked window is currently on an active
// workspace and visible on screen (always true in monitor mode).
func (m *hyprMapper) IsTargetVisible() bool {
	if m == nil {
		return true
	}
	return m.targetVisible.Load()
}

func (m *hyprMapper) Start(initialAspect float64) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.aspect = initialAspect
	m.mu.Unlock()

	// Wait briefly for Hyprland/libinput to register the new uinput tablet.
	m.deviceName = discoverHyprTabletName("remarkable", 1500*time.Millisecond)
	if m.deviceName == "" {
		m.deviceName = "remarkable-pad"
	}
	log.Printf("hyprland tablet device: %s", m.deviceName)

	m.Sync()
	go m.watchEvents()
}

func (m *hyprMapper) SetAspect(aspect float64) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.aspect = aspect
	m.mu.Unlock()
	m.Sync()
}

func (m *hyprMapper) Sync() {
	if m == nil {
		return
	}
	m.mu.Lock()
	aspect := m.aspect
	target := m.target
	stretch := m.stretch
	cb := m.onChange
	m.mu.Unlock()

	bounds, label, ok := m.resolveTargetBounds(target)
	if !ok {
		if target.Kind == "window" && m.targetVisible.Swap(false) {
			log.Printf("locked window %q not currently visible on screen; pausing pen input", target.Value)
			if cb != nil {
				cb(target.Label, rect{}, false)
			}
		}
		return
	}
	wasHidden := target.Kind == "window" && !m.targetVisible.Swap(true)
	if wasHidden {
		log.Printf("locked window visible: %s", label)
	}
	mapped := fitAspect(applyInsets(bounds, m.inset), aspect, stretch)

	m.mu.Lock()
	same := m.hasApplied && m.lastApplied == mapped
	if !same {
		m.lastApplied = mapped
		m.hasApplied = true
	}
	m.mu.Unlock()

	if !same {
		if err := m.applyHyprRegion(mapped); err != nil {
			log.Printf("hyprctl region update failed: %v", err)
			return
		}
		log.Printf("mapped pad -> %s (%dx%d @ %d,%d)", label, mapped.W, mapped.H, mapped.X, mapped.Y)
	}
	if (!same || wasHidden) && cb != nil {
		cb(label, mapped, true)
	}
}

func (m *hyprMapper) applyHyprRegion(r rect) error {
	// Hyprland 0.57+ Lua config uses `hyprctl eval 'hl.device(...)'`
	lua := fmt.Sprintf(
		"hl.device({ name = %q, output = \"\", absolute_region_position = true, region_position = { %d, %d }, region_size = { %d, %d } })",
		m.deviceName, r.X, r.Y, r.W, r.H,
	)
	out, err := exec.Command("hyprctl", "eval", lua).CombinedOutput()
	outStr := strings.TrimSpace(string(out))
	if err == nil && strings.HasPrefix(outStr, "ok") {
		return nil
	}

	// Fallback for classic Hyprland (< 0.57) using `hyprctl --batch keyword ...`
	batch := fmt.Sprintf(
		"keyword device[%s]:absolute_region_position true ; keyword device[%s]:region_position %d %d ; keyword device[%s]:region_size %d %d",
		m.deviceName, m.deviceName, r.X, r.Y, m.deviceName, r.W, r.H,
	)
	out2, err2 := exec.Command("hyprctl", "--batch", batch).CombinedOutput()
	out2Str := strings.TrimSpace(string(out2))
	if err2 == nil && strings.HasPrefix(out2Str, "ok") {
		return nil
	}
	return fmt.Errorf("eval=%q (%v), keyword=%q (%v)", outStr, err, out2Str, err2)
}

func (m *hyprMapper) Close() {
	if m == nil {
		return
	}
	m.stopOnce.Do(func() {
		close(m.stopCh)
		if m.deviceName != "" && m.hasApplied {
			// Classic Hyprland fallback reset (on Lua Hyprland the per-device entry
			// applies only to this virtual tablet which is destroyed on exit).
			batch := fmt.Sprintf(
				"keyword device[%s]:region_position 0 0 ; keyword device[%s]:region_size 0 0",
				m.deviceName, m.deviceName,
			)
			_ = exec.Command("hyprctl", "--batch", batch).Run()
		}
	})
}

func (m *hyprMapper) scheduleSync() {
	seq := m.syncSeq.Add(1)
	go func() {
		// Re-sync after short, medium, and settled delays so Hyprland scrolling
		// and tiling animations have finished moving the target window.
		for _, delay := range []time.Duration{50 * time.Millisecond, 180 * time.Millisecond, 250 * time.Millisecond} {
			select {
			case <-m.stopCh:
				return
			case <-time.After(delay):
			}
			if m.syncSeq.Load() != seq {
				return
			}
			m.Sync()
		}
	}()
}

func (m *hyprMapper) watchEvents() {
	sig := os.Getenv("HYPRLAND_INSTANCE_SIGNATURE")
	xdg := os.Getenv("XDG_RUNTIME_DIR")
	sockPath := filepath.Join(xdg, "hypr", sig, ".socket2.sock")
	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		return
	}
	go func() {
		<-m.stopCh
		_ = conn.Close()
	}()

	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		line := scanner.Text()
		event, _, _ := strings.Cut(line, ">>")
		switch event {
		case "activewindow", "activewindowv2",
			"movewindow", "movewindowv2", "openwindow", "closewindow",
			"windowtitle", "windowtitlev2", "fullscreen", "changefloatingmode",
			"workspace", "workspacev2", "focusedmon", "monitoradded", "monitorremoved":
			m.scheduleSync()
		}
	}
}

func discoverHyprTabletName(substr string, timeout time.Duration) string {
	deadline := time.Now().Add(timeout)
	needle := strings.ToLower(substr)
	for time.Now().Before(deadline) {
		out, err := exec.Command("hyprctl", "devices", "-j").Output()
		if err == nil {
			var devs hyprDevices
			if json.Unmarshal(out, &devs) == nil {
				for _, tab := range devs.Tablets {
					if strings.Contains(strings.ToLower(tab.Name), needle) {
						return tab.Name
					}
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return ""
}

func monitorLogicalRect(mon hyprMonitor) rect {
	scale := mon.Scale
	if scale <= 0 {
		scale = 1.0
	}
	w := int(math.Round(float64(mon.Width) / scale))
	h := int(math.Round(float64(mon.Height) / scale))
	if mon.Transform == 1 || mon.Transform == 3 || mon.Transform == 5 || mon.Transform == 7 {
		w, h = h, w
	}
	return rect{
		X: mon.X,
		Y: mon.Y,
		W: w,
		H: h,
	}
}

func desktopBoundingRect(mons []hyprMonitor) (rect, bool) {
	if len(mons) == 0 {
		return rect{}, false
	}
	first := monitorLogicalRect(mons[0])
	minX, minY := first.X, first.Y
	maxX, maxY := first.X+first.W, first.Y+first.H
	for _, mon := range mons[1:] {
		r := monitorLogicalRect(mon)
		if r.X < minX {
			minX = r.X
		}
		if r.Y < minY {
			minY = r.Y
		}
		if r.X+r.W > maxX {
			maxX = r.X + r.W
		}
		if r.Y+r.H > maxY {
			maxY = r.Y + r.H
		}
	}
	return rect{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}, true
}

func queryHyprMonitors() ([]hyprMonitor, error) {
	out, err := exec.Command("hyprctl", "monitors", "-j").Output()
	if err != nil {
		return nil, err
	}
	var mons []hyprMonitor
	if err := json.Unmarshal(out, &mons); err != nil {
		return nil, err
	}
	return mons, nil
}

func (m *hyprMapper) resolveTargetBounds(target TargetSpec) (rect, string, bool) {
	if target.Kind == "region" {
		m.mu.Lock()
		r := m.regionRect
		m.mu.Unlock()
		if r.W <= 0 || r.H <= 0 {
			return rect{}, "", false
		}
		label := target.Label
		if label == "" {
			label = fmt.Sprintf("Region %dx%d @ %d,%d", r.W, r.H, r.X, r.Y)
		}
		return r, label, true
	}

	mons, err := queryHyprMonitors()
	if err != nil {
		return rect{}, "", false
	}

	if target.Kind == "window" && target.Value != "" {
		clients, err := queryHyprClients()
		if err != nil {
			return rect{}, "", false
		}

		// Map active workspace ID -> visible monitor logical rect
		activeWSRect := make(map[int]rect, len(mons))
		for _, mon := range mons {
			activeWSRect[mon.ActiveWorkspace.ID] = monitorLogicalRect(mon)
		}

		q := strings.ToLower(target.Value)
		var best *hyprClient
		var bestVis rect
		for i := range clients {
			c := &clients[i]
			if !c.Mapped || c.Hidden || c.Size[0] <= 0 || c.Size[1] <= 0 {
				continue
			}
			matches := strings.ToLower(c.Address) == q ||
				strings.Contains(strings.ToLower(c.Class), q) ||
				strings.Contains(strings.ToLower(c.InitialClass), q) ||
				strings.Contains(strings.ToLower(c.Title), q)
			if !matches {
				continue
			}
			monRect, onActiveWS := activeWSRect[c.Workspace.ID]
			if !onActiveWS {
				continue
			}
			winRect := rect{X: c.At[0], Y: c.At[1], W: c.Size[0], H: c.Size[1]}
			vis := intersectRect(winRect, monRect)
			// Require meaningful on-screen visibility (skip windows scrolled off-screen)
			if vis.W < 64 || vis.H < 64 {
				continue
			}
			if best == nil || vis.W*vis.H > bestVis.W*bestVis.H {
				best = c
				bestVis = vis
			}
		}
		if best == nil {
			return rect{}, "", false
		}
		return bestVis, windowDisplayLabel(*best), true
	}

	if target.Kind == "desktop" {
		r, ok := desktopBoundingRect(mons)
		if !ok {
			return rect{}, "", false
		}
		if len(mons) == 1 {
			return r, "Whole Desktop (" + mons[0].Name + ")", true
		}
		return r, "Whole Desktop", true
	}

	// Monitor mapping (named or focused monitor)
	var mon *hyprMonitor
	for i := range mons {
		if target.Value != "" {
			if strings.EqualFold(mons[i].Name, target.Value) {
				mon = &mons[i]
				break
			}
		} else if mons[i].Focused {
			mon = &mons[i]
			break
		}
	}
	if mon == nil && len(mons) > 0 {
		mon = &mons[0]
	}
	if mon == nil {
		return rect{}, "", false
	}
	return monitorLogicalRect(*mon), "Monitor " + mon.Name, true
}
