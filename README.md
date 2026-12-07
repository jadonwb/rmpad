# rmpad

Turn a **reMarkable Paper Pro** (or reMarkable 2) into a screenless Linux graphics tablet with a clean on-tablet **Pad Mode** AppLoad app and live **Hyprland window locking**.

- **Zero stray ink on the tablet:** Pad Mode launches from AppLoad, displays a switchable Dots / Grid / Blank canvas, and exclusively grabs the pen input device (`EVIOCGRAB`) while leaving finger touch active for buttons and exit.
- **Native Linux graphics tablet:** The desktop `rmpad` CLI exposes a standard `/dev/uinput` stylus with pressure, tilt, hover, and Marker Plus eraser (`BTN_TOOL_RUBBER`, split across `SYN_REPORT` boundaries so `libinput` tracks pen↔eraser transitions cleanly) — works with any Wayland app ([Sketch](https://github.com/jadonwb/sketch), Krita, Xournal++, GIMP, Inkscape, browsers).
- **Live Hyprland window locking:** `rmpad --window sketch` maps the tablet's coordinate space to a window's visible bounding box (supporting both Hyprland 0.57+ Lua `hl.device` and classic `keyword` configs, plus scrolling layouts — pausing pen input automatically when the locked window is off-screen or on another workspace) and tracks moves/resizes via Hyprland's IPC socket.
- **Live orientation switching:** Toggle `Portrait`, `Landscape (USB top)`, or `Landscape (USB bottom)` right on the tablet; the desktop coordinate transform and aspect-ratio letterboxing update immediately.
- **Two transports:** Encrypted SSH tunnel to `127.0.0.1:2002` by default (zero exposed ports, works over USB and Tailscale) or direct TCP (`--tcp`).
- **Zero third-party Go dependencies.**

## Requirements

- **Tablet:** reMarkable Paper Pro (arm64) or reMarkable 2 (armv7) with [Xovi + AppLoad](https://github.com/asivery/rm-appload) (e.g. via [Vellum](https://vellum.delivery) / reManager).
- **Desktop:** Linux with read/write access to `/dev/uinput` (e.g. member of `input` or a udev rule), `go 1.24+`, and `rcc` (Qt6 resource compiler) when building the tablet UI bundle.

## Build & Install

```bash
# Build & install desktop CLI to ~/.local/bin/rmpad
make install-desktop

# Build & deploy Pad Mode AppLoad bundle to Paper Pro (USB or Tailscale SSH host)
make deploy-rmpp RM_HOST=root@10.11.99.1
```

For reMarkable 2, use `make build-tablet-rm2` and copy `build/appload-rm2/rmpad/` into `/home/root/xovi/exthome/appload/rmpad/`.

## Usage

1. Open **Pad Mode** from AppLoad on your reMarkable.
2. Start `rmpad` on your Linux desktop:

```bash
# Lock tablet input to Sketch (SSH tunnel over USB or Tailscale)
rmpad --host root@10.11.99.1 --window sketch

# Lock to a specific monitor instead of a window
rmpad --host root@10.11.99.1 --monitor DP-1

# Connect directly over TCP (when RMPAD_LISTEN=0.0.0.0:2002 on tablet)
rmpad --tcp 10.11.99.1:2002 --window sketch

# Override tablet orientation or stretch instead of preserving 4:3 aspect ratio
rmpad --host root@10.11.99.1 --window sketch --orientation landscape --stretch

# List open Hyprland windows to find class/title names
rmpad --list-windows
```

Tap **Exit** (with your finger) or swipe down from the top-center edge to leave Pad Mode and immediately restore normal writing in `xochitl`.

## Packaging (Vellum / reManager)

`packaging/vellum/VELBUILD` provides a Vellum package recipe installing into `/home/root/xovi/exthome/appload/rmpad/` with `depends="appload"`, so Pad Mode persists across OS updates cleanly.

## License

MIT
