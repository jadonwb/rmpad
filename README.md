# rmpad

Turn a **reMarkable Paper Pro** (or reMarkable 2) into a screenless Linux graphics tablet with a native on-tablet **Pad Mode** AppLoad app, a Linux CLI/background daemon, a **Qt Quick desktop app** (`rmpad-gui`), and an **Omarchy bar widget**.

- **Zero stray ink on the tablet:** Pad Mode launches from AppLoad, displays a switchable Dots / Grid / Blank canvas, exclusively grabs the pen input device (`EVIOCGRAB`) while leaving finger touch active for buttons and exit, and listens on `127.0.0.1:2002` (SSH tunnel over Wi-Fi/Tailscale) plus `10.11.99.1:2002` (wired USB Direct TCP, with zero Wi-Fi/LAN ports exposed).
- **Native Linux graphics tablet:** `rmpad` exposes a standard `/dev/uinput` stylus with pressure, tilt, hover, and Marker Plus eraser (`BTN_TOOL_RUBBER`, split across `SYN_REPORT` boundaries so `libinput` tracks pen↔eraser transitions cleanly) — works with [Sketch](https://github.com/jadonwb/sketch), Krita, Xournal++, GIMP, Inkscape, and browsers.
- **Interactive target picking & live Hyprland locking:** Drag a custom screen region, click any monitor, or click any window (`omarchy-capture-region smart` / `slurp`). Clicking a window locks dynamically to that window (tracking moves, resizes, and scrolling layouts via Hyprland IPC, pausing pen input automatically when off-screen).
- **Persistent background session + Desktop UI:** Close the desktop app (`rmpad-gui`) and your Pad Mode connection stays active in the background. Reopen the app — or click the pen icon in the Omarchy bar — to switch targets live or stop the connection.
- **Shared configuration (`~/.config/rmpad/config.json`):** Add and edit reMarkable devices (SSH tunnel or direct TCP, default orientation, aspect ratio) in Settings; the `rmpad` CLI reads the same file.
- **Zero third-party Go dependencies** for the CLI and tablet backend.

## Requirements

- **Tablet:** reMarkable Paper Pro (arm64) or reMarkable 2 (armv7) with [Xovi + AppLoad](https://github.com/asivery/rm-appload) (e.g. via [Vellum](https://vellum.delivery) / reManager).
- **Desktop CLI:** Linux with read/write access to `/dev/uinput`, `go 1.24+`, `slurp` (or `omarchy-capture-region`) for interactive picking, and `rcc` (Qt6 resource compiler) when building the tablet UI bundle.
- **Desktop GUI (`desktop/`):** `cmake`, `qt6-base`, `qt6-declarative`, `qt6-svg`, `qt6-wayland`.

## Build & Install

```bash
# Build & install desktop CLI to ~/.local/bin/rmpad
make install-desktop

# Build & install Qt Quick desktop app (reMarkable Pad) to ~/.local/bin/rmpad-gui
make install-gui

# Link and enable the Omarchy shell bar widget (pen icon + quick target menu)
make install-omarchy-plugin
omarchy plugin enable jadon.rmpad
omarchy bar put jadon.rmpad --section right

# Build & deploy Pad Mode AppLoad bundle to Paper Pro (USB or Tailscale SSH host)
make deploy-rmpp RM_HOST=root@10.11.99.1
```

For reMarkable 2, use `make build-tablet-rm2` and copy `build/appload-rm2/rmpad/` into `/home/root/xovi/exthome/appload/rmpad/`.

## Usage

### Desktop App (`rmpad-gui`) & Bar Widget

1. Open **reMarkable Pad** from your app launcher (`rmpad-gui`) — it floats centered as a compact utility window.
2. On first launch, it opens directly to **Settings** — add your reMarkable's SSH host (e.g. `root@10.11.99.1`) or direct TCP address, optionally test the connection, and click **Save**. Orientation follows your tablet's Pad Mode toggle automatically, and stretch-to-fill is enabled by default.
3. On the **Target** tab, choose **Whole Desktop** (`D`), **Pick Region** (`P`), or select any open window across workspaces (`↑`/`↓` + `Enter`, or click). Selecting a target starts/retargets the background session and closes the window automatically.
4. Open **Pad Mode** from AppLoad on your reMarkable.
5. Reopen the app or click the pen icon (`󰏪`) in the Omarchy bar to switch targets or stop the connection.

| Key | Action |
| --- | --- |
| `1` / `2` | Switch between Target and Settings |
| `D` | Map to whole desktop |
| `P` | Pick region on screen |
| `↑` / `↓` | Select an open window |
| `Enter` | Lock to selected window |
| `S` | Stop active connection |
| `R` | Refresh open windows |
| `?` | Show shortcuts |
| `Esc` / `Q` | Close window (keeps Pad Mode running) |

### CLI (`rmpad`)

```bash
# Start persistent background session using default tablet in ~/.config/rmpad/config.json
rmpad start --pick
rmpad start --desktop
rmpad start --window sketch
rmpad start --region 200,100,1200,800

# Switch target on the running session without dropping the connection
rmpad target --pick
rmpad target --window krita

# Check status or stop
rmpad status --json
rmpad stop

# Run directly in foreground (Ctrl+C to quit)
rmpad --host root@10.11.99.1 --window sketch
rmpad --tcp 10.11.99.1:2002 --monitor DP-1
```

Tap **Exit** (with your finger) or swipe down from the top-center edge to leave Pad Mode on the tablet and restore normal writing in `xochitl`.

## Packaging (Vellum / reManager)

`packaging/vellum/VELBUILD` provides a Vellum package recipe installing into `/home/root/xovi/exthome/appload/rmpad/` with `depends="appload"`, so Pad Mode persists across OS updates cleanly.

## License

MIT
