# Tater Tube Server for macOS

## Install and open the dashboard

1. On an Apple Silicon Mac with macOS 14 or newer, download the DMG.
   [Latest release](https://github.com/TaterTotterson/tater-tube-server/releases/latest)
2. Drag **Tater Tube Server** into Applications and open it. The app starts
   the bundled server and opens the dashboard.
3. Add your media or games, then pair a player. Use the Mac's LAN address
   when pairing another device. [Add a library and pair a player](../../README.md#add-a-library-and-pair-a-player)

## Menu bar controls

| To do this | Choose |
| --- | --- |
| Reopen the dashboard | **Open Dashboard** |
| Run the server when you sign into your Mac | **Start at Login** |
| See server data on disk | **Open Data Folder** |
| See whether an update is available | **Check for Updates** |

The menu bar also shows the active stream count and gives you controls for
starting, stopping, or restarting the server and viewing logs. Updates are
signed, and the app checks the download's SHA-256 before installing.

Settings, databases, and paired devices stay in the data folder when you
replace or update the app. The default folder is

```text
~/Library/Application Support/Tater Tube Server
```

## Built-in features

- Video conversion includes Apple VideoToolbox, FFmpeg and ffprobe, and
  the zscale and libplacebo filters. MoltenVK supports AI upscaling on
  Apple Silicon. [Video conversion](../../docs/SERVER-GUIDE.md#hardware-transcoding)
- The bundled TaterPak worker packs games and serves the playable files
  to paired devices. [TaterPak guide](../../TATERPAK.md)
- Paired Switch Retro players can browse games and download packages from
  Game Library. [Switch setup](../../docs/GAME-LIBRARY.md#switch)

Use the Docker edition for ROM Share and other SMB game shares.
[SMB game shares in Docker](../../README.md#smb-game-shares-in-docker)

## Local build

Install the Xcode Command Line Tools. From the repository root, run the
following commands with Go 1.26 or newer and Node.js 24. The local build uses
ad-hoc signing by default.

```bash
brew install ffmpeg-full molten-vk go node cmake zstd lz4 flac libogg rom-tools
(cd frontend && npm ci && npm run build)
export TATER_FFMPEG_PATH="$(brew --prefix ffmpeg-full)/bin/ffmpeg"
export TATER_FFPROBE_PATH="$(brew --prefix ffmpeg-full)/bin/ffprobe"
macos/TaterTubeServer/scripts/build_app.sh
```

To package the local app as a DMG, run this after the app build.

```bash
macos/TaterTubeServer/scripts/build_dmg.sh
```

The release workflow sets the signing identity, notarization profile,
version, and build number. [Set up the release runner](RUNNER_SETUP.md)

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
