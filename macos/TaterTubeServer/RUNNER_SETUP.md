# macOS Release Runner

Use a dedicated Apple Silicon Mac mini and a separate runner installation for
the server. The **Build macOS App** job selects a self-hosted runner with the
`macOS` and `tater-tube-server` labels.

## 1. Prepare the Mac

Install Xcode and open it once to accept its license, then install the build
dependencies:

```bash
xcode-select --install
brew install ffmpeg-full molten-vk go cmake zstd lz4 flac libogg
```

The runner needs:

- macOS 14 or newer.
- Xcode/Swift and the Xcode Command Line Tools.
- Go 1.26 or newer.
- CMake and static Zstandard, LZ4, FLAC and Ogg libraries for TaterPak.
  Check the build log for deployment target warnings and test the oldest
  supported macOS version before publishing.
- Homebrew `ffmpeg-full`, ffprobe, and `molten-vk`. The release build requires
  VideoToolbox, zscale, and libplacebo support and bundles MoltenVK so FSRCNNX
  works without Homebrew on the installed Mac.
- The **Developer ID Application** certificate and private key in the runner
  user's login keychain.

## 2. Register the GitHub runner

In the repository, open **Settings → Actions → Runners → New self-hosted
runner**, choose **macOS ARM64**, and follow GitHub's download steps. Install
the runner in its own folder and keep the default work directory `_work`.
The release workflow checks for that directory before preparing the
workspace.

```bash
./config.sh \
  --url https://github.com/TaterTotterson/tater-tube-server \
  --token TOKEN_FROM_GITHUB \
  --name tater-tube-server-mac-mini \
  --labels tater-tube-server \
  --work _work

./svc.sh install
./svc.sh start
./svc.sh status
```

GitHub automatically adds the `self-hosted`, `macOS`, and architecture labels.
Confirm that the runner also shows `tater-tube-server` and is **Idle** in the
repository's runner list.

## 3. Configure signing and notarization

Run this as the macOS user that runs the GitHub runner service. Confirm your
Developer ID Application certificate appears in the output.

```bash
security find-identity -v -p codesigning
```

Store notarization credentials in that user's keychain.

```bash
xcrun notarytool store-credentials tater-notary \
  --apple-id APPLE_ID \
  --team-id 8BHV7Y2D9D \
  --password APP_SPECIFIC_PASSWORD
```

Set the following repository Actions variables.

| Variable | Recommended value |
| --- | --- |
| `TATER_CODESIGN_IDENTITY` | `Developer ID Application: Tater Totterson AI LLC (8BHV7Y2D9D)` |
| `TATER_NOTARIZE` | `1` |
| `TATER_NOTARY_PROFILE` | `tater-notary` |

The service runs as the configured macOS user. Keep that user's login keychain
available to the runner so `codesign` and `notarytool` can access the identity
and stored profile.

## 4. Verify the release

Check that the GitHub Release contains these files after the workflow succeeds.

- `Tater-Tube-Server-vX.Y.Z.dmg` for installation.
- `Tater-Tube-Server-vX.Y.Z.zip` for in-app updates.
- `update-manifest.json` containing the version, build, URL, and SHA-256.

The workflow uploads all three files to the existing GitHub Release and updates
the manifest on `main` when the tag points at the current `main` commit.
