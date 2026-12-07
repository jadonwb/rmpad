//go:build linux

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jadonwb/rmpad/internal/protocol"
	"github.com/jadonwb/rmpad/internal/transform"
)

func getenv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

type runOptions struct {
	tabletName  string
	host        string
	tcp         string
	port        int
	window      string
	monitor     string
	region      string
	desktop     bool
	pick        bool
	orientation string
	stretch     bool
	stretchSet  bool
	inset       string
	listWin     bool
	verbose     bool
}

func addRunFlags(fs *flag.FlagSet, opts *runOptions) {
	fs.StringVar(&opts.tabletName, "tablet", "", "Named tablet from ~/.config/rmpad/config.json")
	fs.StringVar(&opts.host, "host", "", "SSH target for tunneling to tablet Pad Mode (e.g. root@10.11.99.1)")
	fs.StringVar(&opts.tcp, "tcp", "", "Connect directly to tablet TCP address instead of SSH tunnel (e.g. 10.11.99.1:2002)")
	fs.IntVar(&opts.port, "port", 0, "Tablet Pad Mode TCP port (used with --host SSH tunnel)")
	fs.StringVar(&opts.window, "window", "", "Hyprland window class, title, or address to lock tablet input to")
	fs.StringVar(&opts.monitor, "monitor", "", "Hyprland monitor name to lock tablet input to")
	fs.StringVar(&opts.region, "region", "", "Fixed screen region to lock tablet input to (X,Y,W,H or \"X,Y WxH\")")
	fs.BoolVar(&opts.desktop, "desktop", false, "Map tablet input to the whole desktop")
	fs.BoolVar(&opts.pick, "pick", false, "Interactively pick a window, monitor, or region")
	fs.StringVar(&opts.orientation, "orientation", "", "Orientation: auto, portrait, landscape, landscape-ccw, portrait-flipped")
	fs.BoolVar(&opts.stretch, "stretch", true, "Stretch tablet area to fill target (set --stretch=false to letterbox tablet aspect ratio)")
	fs.StringVar(&opts.inset, "inset", "", "Optional top,right,bottom,left pixel inset inside locked target")
	fs.BoolVar(&opts.listWin, "list-windows", false, "List open Hyprland windows and exit")
	fs.BoolVar(&opts.verbose, "verbose", false, "Log individual stylus events")
}

func flagWasSet(fs *flag.FlagSet, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

type resolvedConnection struct {
	tabletName  string
	mode        string // "ssh" or "tcp"
	host        string
	tcp         string
	port        int
	orientation string
	stretch     bool
}

func resolveConnection(opts runOptions, requireConfigured bool) (resolvedConnection, error) {
	cfg, err := loadConfig()
	if err != nil {
		return resolvedConnection{}, err
	}

	var res resolvedConnection
	res.port = protocol.DefaultPort
	res.orientation = "auto"
	res.stretch = true

	explicitTransport := opts.host != "" || opts.tcp != ""
	if !explicitTransport || opts.tabletName != "" {
		if t, ok := cfg.resolveTablet(opts.tabletName); ok {
			res.tabletName = t.Name
			res.mode = t.Mode
			res.host = t.Host
			res.tcp = t.TCP
			res.port = t.Port
			res.orientation = t.Orientation
			res.stretch = t.stretchEnabled()
		} else if opts.tabletName != "" {
			return resolvedConnection{}, fmt.Errorf("tablet %q not found in config", opts.tabletName)
		} else if requireConfigured && getenv("RMPAD_HOST", "RM_HOST", "RMPAD_TCP") == "" {
			return resolvedConnection{}, errors.New("no reMarkable configured; add one in settings or pass --host/--tcp")
		}
	}

	if opts.tcp != "" {
		res.mode = "tcp"
		res.tcp = strings.TrimSpace(opts.tcp)
		res.host = ""
	} else if opts.host != "" {
		res.mode = "ssh"
		res.host = strings.TrimSpace(opts.host)
		res.tcp = ""
	} else if res.mode == "" {
		if envTCP := getenv("RMPAD_TCP"); envTCP != "" {
			res.mode = "tcp"
			res.tcp = envTCP
		} else {
			res.mode = "ssh"
			res.host = getenv("RMPAD_HOST", "RM_HOST")
			if res.host == "" {
				res.host = "root@10.11.99.1"
			}
		}
	}

	if opts.port > 0 {
		res.port = opts.port
	}
	if opts.orientation != "" {
		res.orientation = opts.orientation
	}
	if opts.stretchSet {
		res.stretch = opts.stretch
	}
	if res.tabletName == "" {
		if res.mode == "tcp" {
			res.tabletName = res.tcp
		} else {
			res.tabletName = res.host
		}
	}
	if res.mode == "ssh" && res.host == "" {
		return resolvedConnection{}, errors.New("missing SSH host")
	}
	if res.mode == "tcp" && res.tcp == "" {
		return resolvedConnection{}, errors.New("missing TCP address")
	}
	return res, nil
}

func resolveTargetFromOptions(opts runOptions) (TargetSpec, error) {
	if opts.pick {
		return pickTarget()
	}
	if opts.window != "" {
		return TargetSpec{Kind: "window", Value: opts.window, Label: opts.window}, nil
	}
	if opts.region != "" {
		r, err := parseRegion(opts.region)
		if err != nil {
			return TargetSpec{}, err
		}
		return TargetSpec{
			Kind:  "region",
			Value: formatRegionValue(r),
			Label: fmt.Sprintf("Region %dx%d @ %d,%d", r.W, r.H, r.X, r.Y),
		}, nil
	}
	if opts.monitor != "" {
		return TargetSpec{Kind: "monitor", Value: opts.monitor, Label: "Monitor " + opts.monitor}, nil
	}
	if opts.desktop {
		return TargetSpec{Kind: "desktop", Label: "Whole Desktop"}, nil
	}
	return TargetSpec{Kind: "desktop", Label: "Whole Desktop"}, nil
}

func main() {
	log.SetFlags(log.Ltime)

	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		switch os.Args[1] {
		case "start":
			os.Exit(cmdStart(os.Args[2:]))
		case "stop":
			os.Exit(cmdStop())
		case "status":
			os.Exit(cmdStatus(os.Args[2:]))
		case "target":
			os.Exit(cmdTarget(os.Args[2:]))
		case "pick":
			os.Exit(cmdPick(os.Args[2:]))
		case "test":
			os.Exit(cmdTest(os.Args[2:]))
		case "list-windows":
			os.Exit(cmdListWindows(os.Args[2:]))
		case "list-monitors":
			os.Exit(cmdListMonitors(os.Args[2:]))
		case "config":
			os.Exit(cmdConfig(os.Args[2:]))
		case "help":
			printUsage()
			return
		}
	}

	var opts runOptions
	fs := flag.NewFlagSet("rmpad", flag.ExitOnError)
	addRunFlags(fs, &opts)
	_ = fs.Parse(os.Args[1:])
	opts.stretchSet = flagWasSet(fs, "stretch")

	if opts.listWin {
		if err := listHyprWindows(false); err != nil {
			log.Fatal(err)
		}
		return
	}

	connCfg, err := resolveConnection(opts, false)
	if err != nil {
		log.Fatal(err)
	}
	target, err := resolveTargetFromOptions(opts)
	if err != nil {
		if errors.Is(err, errPickCancelled) {
			os.Exit(1)
		}
		log.Fatal(err)
	}
	if err := runForeground(connCfg, target, opts.inset, opts.verbose); err != nil {
		log.Fatal(err)
	}
}

func printUsage() {
	fmt.Println(`rmpad — Use a reMarkable tablet as a Linux graphics tablet

Usage:
  rmpad [flags]                  Run in foreground (Ctrl+C to quit)
  rmpad start [flags]            Start persistent background session (or retarget running session)
  rmpad target [flags]           Switch target on the running session without reconnecting
  rmpad pick [--plain]           Interactively pick a window, monitor, or region
  rmpad stop                     Stop the running background session
  rmpad status [--json]          Print session status (exit 0 running, 3 stopped)
  rmpad test [flags]             Test SSH or TCP connectivity to a tablet
  rmpad list-windows [--json]    List open Hyprland windows
  rmpad list-monitors [--json]   List Hyprland monitors
  rmpad config [path|show]       Show config file path or contents`)
}

func cmdStart(args []string) int {
	var opts runOptions
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	addRunFlags(fs, &opts)
	jsonOut := fs.Bool("json", false, "Print session status as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	opts.stretchSet = flagWasSet(fs, "stretch")

	connCfg, err := resolveConnection(opts, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	target, err := resolveTargetFromOptions(opts)
	if err != nil {
		if !errors.Is(err, errPickCancelled) {
			fmt.Fprintln(os.Stderr, err)
		}
		return 1
	}

	wantTransport := connCfg.host
	if connCfg.mode == "tcp" {
		wantTransport = connCfg.tcp
	}

	// If a daemon is already running on the same tablet/transport, switch target in-place.
	if st, running := queryRunningStatus(); running {
		if st.TabletName == connCfg.tabletName && st.Transport == wantTransport {
			var stretchPtr *bool
			if opts.stretchSet {
				v := opts.stretch
				stretchPtr = &v
			}
			resp, err := sendControlRequest(controlRequest{
				Cmd:     "set_target",
				Target:  &target,
				Stretch: stretchPtr,
			})
			if err == nil && resp.OK && resp.Status != nil {
				printSessionStatus(*resp.Status, *jsonOut)
				return 0
			}
		}
		_ = stopRunningSession()
	}

	// Build deterministic foreground arguments for the detached daemon.
	daemonArgs := []string{"-orientation", connCfg.orientation}
	if connCfg.tabletName != "" {
		daemonArgs = append(daemonArgs, "-tablet", connCfg.tabletName)
	}
	if connCfg.mode == "tcp" {
		daemonArgs = append(daemonArgs, "-tcp", connCfg.tcp)
	} else {
		daemonArgs = append(daemonArgs, "-host", connCfg.host, "-port", strconv.Itoa(connCfg.port))
	}
	daemonArgs = append(daemonArgs, fmt.Sprintf("-stretch=%t", connCfg.stretch))
	if opts.inset != "" {
		daemonArgs = append(daemonArgs, "-inset", opts.inset)
	}
	switch target.Kind {
	case "window":
		daemonArgs = append(daemonArgs, "-window", target.Value)
	case "monitor":
		daemonArgs = append(daemonArgs, "-monitor", target.Value)
	case "region":
		daemonArgs = append(daemonArgs, "-region", target.Value)
	default:
		daemonArgs = append(daemonArgs, "-desktop")
	}

	st, err := startDetachedDaemon(daemonArgs)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	printSessionStatus(st, *jsonOut)
	return 0
}

func cmdTarget(args []string) int {
	var opts runOptions
	fs := flag.NewFlagSet("target", flag.ContinueOnError)
	addRunFlags(fs, &opts)
	jsonOut := fs.Bool("json", false, "Print session status as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	opts.stretchSet = flagWasSet(fs, "stretch")

	if _, running := queryRunningStatus(); !running {
		fmt.Fprintln(os.Stderr, "rmpad is not running")
		return 3
	}

	target, err := resolveTargetFromOptions(opts)
	if err != nil {
		if !errors.Is(err, errPickCancelled) {
			fmt.Fprintln(os.Stderr, err)
		}
		return 1
	}

	var stretchPtr *bool
	if opts.stretchSet {
		v := opts.stretch
		stretchPtr = &v
	}
	resp, err := sendControlRequest(controlRequest{
		Cmd:     "set_target",
		Target:  &target,
		Stretch: stretchPtr,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !resp.OK {
		fmt.Fprintln(os.Stderr, resp.Error)
		return 1
	}
	if resp.Status != nil {
		printSessionStatus(*resp.Status, *jsonOut)
	}
	return 0
}

func cmdPick(args []string) int {
	fs := flag.NewFlagSet("pick", flag.ContinueOnError)
	plain := fs.Bool("plain", false, "Print kind=value instead of JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	target, err := pickTarget()
	if err != nil {
		if !errors.Is(err, errPickCancelled) {
			fmt.Fprintln(os.Stderr, err)
		}
		return 1
	}
	if *plain {
		fmt.Printf("%s=%s\n", target.Kind, target.Value)
		return 0
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(target)
	return 0
}

func cmdStop() int {
	if err := stopRunningSession(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func cmdStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Print status as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	st, running := queryRunningStatus()
	printSessionStatus(st, *jsonOut)
	if !running {
		return 3
	}
	return 0
}

func printSessionStatus(st SessionStatus, asJSON bool) {
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(st)
		return
	}
	if !st.Running {
		fmt.Println("stopped")
		return
	}
	state := "waiting"
	if st.Connected {
		state = "connected"
	}
	fmt.Printf("%s  tablet=%s  target=%s  orientation=%s\n", state, st.TabletName, st.TargetLabel, st.Orientation)
}

func cmdTest(args []string) int {
	var opts runOptions
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	addRunFlags(fs, &opts)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	connCfg, err := resolveConnection(opts, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if connCfg.mode == "tcp" {
		if err := testTCPConnection(connCfg.tcp); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("Connected to %s\n", connCfg.tcp)
		return 0
	}
	if err := testSSHConnection(connCfg.host); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("SSH reachable: %s\n", connCfg.host)
	return 0
}

func cmdListWindows(args []string) int {
	fs := flag.NewFlagSet("list-windows", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := listHyprWindows(*jsonOut); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func cmdListMonitors(args []string) int {
	fs := flag.NewFlagSet("list-monitors", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := listHyprMonitors(*jsonOut); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func cmdConfig(args []string) int {
	path, err := configPath()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	sub := "show"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "path":
		fmt.Println(path)
		return 0
	case "show":
		cfg, err := loadConfigFrom(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(cfg)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown config action %q (use path or show)\n", sub)
		return 2
	}
}

func runForeground(connCfg resolvedConnection, target TargetSpec, insetStr string, verbose bool) error {
	in, err := parseInsets(insetStr)
	if err != nil {
		return err
	}

	overrideOrient := false
	var forcedOrient protocol.Orientation
	if connCfg.orientation != "" && connCfg.orientation != "auto" {
		forcedOrient, err = protocol.ParseOrientation(connCfg.orientation)
		if err != nil {
			return err
		}
		overrideOrient = true
	}

	// Open SSH tunnel once if using SSH transport.
	targetAddr := connCfg.tcp
	transportLabel := connCfg.tcp
	var tun *tunnel
	if connCfg.mode != "tcp" {
		transportLabel = connCfg.host
		log.Printf("opening SSH tunnel to %s (port %d)...", connCfg.host, connCfg.port)
		tun, err = startSSHTunnel(connCfg.host, connCfg.port)
		if err != nil {
			return err
		}
		defer tun.Close()
		targetAddr = tun.addr
	}

	// Create virtual uinput graphics tablet.
	initHandshake := protocol.Handshake{
		MaxX:        11180,
		MaxY:        15340,
		MaxPressure: 4096,
		MaxDistance: 65535,
		TiltMin:     -9000,
		TiltMax:     9000,
	}
	tablet, err := openUInputTablet("reMarkable Pad", initHandshake)
	if err != nil {
		return err
	}
	defer tablet.Close()

	mapper, err := newHyprMapper(target, in, connCfg.stretch, verbose)
	if err != nil {
		return err
	}
	defer mapper.Close()

	geom := transform.Geometry{MaxX: initHandshake.MaxX, MaxY: initHandshake.MaxY}
	activeOrient := protocol.OrientationPortrait
	if overrideOrient {
		activeOrient = forcedOrient
	}

	stopCh := make(chan struct{})
	var stopOnce sync.Once
	var (
		connMu     sync.Mutex
		activeConn net.Conn
	)
	triggerStop := func() {
		stopOnce.Do(func() {
			close(stopCh)
			connMu.Lock()
			c := activeConn
			connMu.Unlock()
			if c != nil {
				_ = c.Close()
			}
		})
	}

	initStatus := SessionStatus{
		Running:     true,
		Waiting:     true,
		TabletName:  connCfg.tabletName,
		Transport:   transportLabel,
		Orientation: activeOrient.String(),
		TargetKind:  target.Kind,
		TargetValue: target.Value,
		TargetLabel: target.Label,
		Visible:     true,
	}

	var ctrl *sessionController
	ctrl, err = newSessionController(
		initStatus,
		func(newTarget TargetSpec, stretch *bool) error {
			if err := mapper.SetTarget(newTarget, stretch); err != nil {
				return err
			}
			ctrl.Update(func(st *SessionStatus) {
				st.TargetKind = newTarget.Kind
				st.TargetValue = newTarget.Value
				if newTarget.Label != "" {
					st.TargetLabel = newTarget.Label
				}
			})
			return nil
		},
		triggerStop,
	)
	if err != nil {
		log.Printf("warning: control socket unavailable: %v", err)
	}
	defer func() {
		if ctrl != nil {
			ctrl.Close("")
		}
	}()

	mapper.SetOnChange(func(label string, mapped rect, visible bool) {
		ctrl.Update(func(st *SessionStatus) {
			if label != "" {
				st.TargetLabel = label
			}
			st.Visible = visible
			if visible && mapped.W > 0 && mapped.H > 0 {
				st.MappedRect = fmt.Sprintf("%dx%d @ %d,%d", mapped.W, mapped.H, mapped.X, mapped.Y)
			}
		})
	})

	mapper.Start(geom.AspectRatio(activeOrient))

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		triggerStop()
	}()

	setActiveConn := func(c net.Conn) {
		connMu.Lock()
		activeConn = c
		connMu.Unlock()
	}

	log.Printf("rmpad ready (target=%s, orientation=%s). Open 'Pad Mode' on your tablet. Press Ctrl+C to quit.", targetAddr, connCfg.orientation)

	waitingLogged := false
	for {
		select {
		case <-stopCh:
			return nil
		default:
		}

		conn, err := net.DialTimeout("tcp", targetAddr, 2*time.Second)
		if err != nil {
			if !waitingLogged {
				log.Printf("waiting for Pad Mode on tablet...")
				waitingLogged = true
				ctrl.Update(func(st *SessionStatus) {
					st.Connected = false
					st.Waiting = true
				})
			}
			select {
			case <-stopCh:
				return nil
			case <-time.After(1 * time.Second):
				continue
			}
		}

		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
		}
		setActiveConn(conn)

		hs, err := protocol.ReadHandshake(conn)
		if err != nil {
			_ = conn.Close()
			setActiveConn(nil)
			if !waitingLogged {
				log.Printf("waiting for Pad Mode on tablet...")
				waitingLogged = true
				ctrl.Update(func(st *SessionStatus) {
					st.Connected = false
					st.Waiting = true
				})
			}
			select {
			case <-stopCh:
				return nil
			case <-time.After(1 * time.Second):
				continue
			}
		}

		waitingLogged = false
		geom = transform.Geometry{MaxX: hs.MaxX, MaxY: hs.MaxY}
		if !overrideOrient {
			activeOrient = hs.Orientation
		}
		log.Printf("connected to tablet (%dx%d, orientation=%s)", geom.MaxX, geom.MaxY, activeOrient)
		ctrl.Update(func(st *SessionStatus) {
			st.Connected = true
			st.Waiting = false
			st.Orientation = activeOrient.String()
		})
		mapper.SetAspect(geom.AspectRatio(activeOrient))

		wasSuppressed := false
		for {
			f, err := protocol.ReadFrame(conn)
			if err != nil {
				tablet.ReleaseAll()
				_ = conn.Close()
				setActiveConn(nil)
				ctrl.Update(func(st *SessionStatus) {
					st.Connected = false
					st.Waiting = true
				})
				if errors.Is(err, io.EOF) || strings.Contains(err.Error(), "closed") {
					select {
					case <-stopCh:
						return nil
					default:
						log.Printf("tablet disconnected; waiting for reconnect...")
					}
				}
				break
			}

			switch f.Kind {
			case protocol.MsgOrientation:
				if !overrideOrient {
					activeOrient = protocol.Orientation(f.Value)
					log.Printf("tablet orientation changed -> %s", activeOrient)
					ctrl.Update(func(st *SessionStatus) {
						st.Orientation = activeOrient.String()
					})
					mapper.SetAspect(geom.AspectRatio(activeOrient))
				}
			case protocol.MsgInputEvent:
				if !mapper.IsTargetVisible() {
					if !wasSuppressed {
						tablet.ReleaseAll()
						wasSuppressed = true
					}
					continue
				}
				wasSuppressed = false
				outType, outCode, outVal := transform.MapEvent(f.Type, f.Code, f.Value, geom, activeOrient)
				_ = tablet.Emit(outType, outCode, outVal)
				if verbose && outType != transform.EvSyn {
					fmt.Printf("ev type=%d code=%d val=%d\n", outType, outCode, outVal)
				}
			}
		}
	}
}
