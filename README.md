# Aetheria-Client-W

Windows desktop client for [Aetheria](https://github.com/nxvr443/Aetheria), built with **Wails v2** (Go + WebView2).

## Features

- **Tunnel modes**: Virtual TUN (system-wide, requires Administrator and `wintun.dll`) and local HTTP/SOCKS5 system proxy (`127.0.0.1:8080` / `127.0.0.1:1080`).
- **Share link import**: Supports `aetheria://`, `hy2://`, and `hysteria2://` URIs with `obfs=webrtc`, `sni`, `pinSHA256`, `insecure`, and `ech` parameters.
- **Native per-process bypass**: Selected executables are passed to the core via `tun.route.excludeProcess` and routed directly over the physical default interface on the first TCP/UDP connection, including child processes (e.g. WebView2/Electron workers).
- **Routing v2**: `global`, `rule`, and `direct` modes with opt-in presets (`lan`, `ru_services`, `telegram`, `vk`, `gaming_valve`) and custom rules (`domain`, `domain_suffix`, `domain_keyword`, `cidr`, `ip`, `process`). All IP/CIDR entries are validated with `netip` before generating runtime config.
- **Tray & live telemetry**: System tray toggle, live throughput graph, auto-reconnect, and EN / RU / ZH interface localization.

## Requirements

- Windows 10/11 (x64 or ARM64) with Microsoft Edge WebView2 Runtime.
- Matching `aetheria.exe` core binary placed next to `Aetheria-Desktop.exe`.
- `wintun.dll` placed in the same directory for TUN mode.

## Quick Start

1. Place `Aetheria-Desktop.exe`, `aetheria.exe`, and `wintun.dll` in the same folder.
2. Run `Aetheria-Desktop.exe` (as Administrator for TUN mode).
3. Import an `aetheria://` link from clipboard or paste it in the client, then connect.

## Building from Source

Prerequisites: Go 1.24+, Node.js, and [Wails CLI v2](https://wails.io/).

```powershell
# Expects the Aetheria core repository at ..\aetheria
.\scripts\build.ps1 -Arch amd64
```

Output binaries are written to `build\bin\`.

## Project Layout

- `main.go`, `app.go` — Wails host, core lifecycle, profile import, system tray, proxy control.
- `routing.go` — Routing v2 schema, presets, `netip` validation, runtime YAML generation.
- `frontend/` — Vite + vanilla JS/CSS UI and `en` / `ru` / `zh` locales.
- `scripts/build.ps1` — Windows build script for `amd64` and `arm64`.
- `build/`, `assets/` — Icons, manifest, and Wails packaging metadata.

## License

MIT. See [Aetheria](https://github.com/nxvr443/Aetheria) for upstream core licensing.
