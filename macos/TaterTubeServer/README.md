# Tater Tube Server for macOS

The native macOS app installs Tater Tube Server without Docker or Terminal. It
runs as a menu bar app, starts the bundled server, opens the dashboard, and
keeps server data separate from the app so updates do not replace it.

## What the App Includes

- The Tater Tube Server backend and web dashboard.
- [Tater Foil](../../docs/GAME-LIBRARY.md#switch) under **Game library → Switch** for
  serving Switch packages and compatible retro ROMs over the web port.
- The [TaterPak worker](../../TATERPAK.md) for packing games and serving
  original files to paired players. The four external codecs are linked into
  the worker. The user does not need a separate TaterPak installation.
- A private FFmpeg and ffprobe runtime with Apple VideoToolbox, zscale, and
  libplacebo support, plus a bundled MoltenVK driver for FSRCNNX AI upscaling
  on Apple Silicon.
- A native template-style menu bar icon with a compact active-stream count.
- State-aware start, stop, restart, dashboard, data-folder, and log controls.
- An optional **Start at Login** setting.
- Signed ZIP updates with SHA-256 verification and in-app installation.

Server data lives in:

```text
~/Library/Application Support/Tater Tube Server
```

The app supports macOS 14 or newer. Release builds use the architecture of the
self-hosted Mac runner; the recommended release runner is an Apple Silicon Mac.

## Local Build

Install the Xcode Command Line Tools and run these commands from the repository
root. Use Go 1.26 or newer. Rebuild the frontend before packaging dashboard changes.

```bash
brew install ffmpeg-full molten-vk go node cmake zstd lz4 flac libogg rom-tools
(cd frontend && npm ci && npm run build)
export TATER_FFMPEG_PATH="$(brew --prefix ffmpeg-full)/bin/ffmpeg"
export TATER_FFPROBE_PATH="$(brew --prefix ffmpeg-full)/bin/ffprobe"
macos/TaterTubeServer/scripts/build_app.sh
```

The local build uses ad-hoc signing by default. To build a local DMG:

```bash
macos/TaterTubeServer/scripts/build_dmg.sh
```

Release builds set `TATER_CODESIGN_IDENTITY`, `TATER_NOTARIZE=1`, and
`TATER_NOTARY_PROFILE`. The tag version and GitHub Actions run number are
injected through `TATER_TUBE_VERSION` and `TATER_TUBE_BUILD`.

See [RUNNER_SETUP.md](./RUNNER_SETUP.md) for the dedicated Mac mini runner.

## Test a local build

For an isolated dashboard, use an empty data directory and a free port.
Launch the app executable directly so it inherits the test environment.

```bash
testdir="$(mktemp -d -t tater-test)"
printf 'server:\n  port: 18080\n  host: 127.0.0.1\n' > "$testdir/config.yaml"
TATER_TUBE_SERVER_LOOPBACK_ONLY=1 TATER_TUBE_SERVER_DATA_DIR="$testdir" \
  "macos/TaterTubeServer/build/Tater Tube Server.app/Contents/MacOS/TaterTubeServer"
```

Visit [the test dashboard](http://127.0.0.1:18080/config/taterpak) and
check **Settings → Background jobs → TaterPak** for **Worker ready**.
Use a disposable ROM folder configured in **Game library**.
Loopback mode binds the HTTP listener to this Mac and skips companion display
discovery. Quit the test app from its menu bar icon. A normal Finder launch
uses the standard data directory and network settings.
