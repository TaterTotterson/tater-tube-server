#!/usr/bin/env bash
# Run during packaging. The server never installs or updates tools at runtime.
set -euo pipefail
dest="$1"
case "$2" in
  linux-amd64)
    tool=yt-dlp_linux
    tool_sha=babeaad74de6d6457ea026b3934fff8de57e0d65a353d93895957af07c427046
    platform=x86_64-unknown-linux-gnu
    deno_sha=96d071a7efe3104f3aab665ea4cfd7be8268a9b0e1ecdb4648b0108da91dd909 ;;
  linux-arm64)
    tool=yt-dlp_linux_aarch64
    tool_sha=08f4e51c5b8ed97db1a9ee4b0a30d4865472223f8ebb8684dc343f726e2cac31
    platform=aarch64-unknown-linux-gnu
    deno_sha=038787cef2029b4c8260abfea17bbfd7b7af2d62e023d4d629d0006848c36df1 ;;
  macos-arm64|macos-x86_64)
    tool=yt-dlp_macos
    tool_sha=4cc85940e10e5d7f8705d1461dba87fda6d9f703fc3ea3de978349c4492c1417
    if [ "$2" = macos-arm64 ]; then
      platform=aarch64-apple-darwin
      deno_sha=09a92f9c78ae8f6215631156dd5585f038aa81f9e20d185d6f8a7dcfe925e17f
    else
      platform=x86_64-apple-darwin
      deno_sha=a9b39ef1fb1839eb3a5c37573f3967ce43be4ea0cc0592cacec7a924b2f9e6cb
    fi ;;
  *) echo "Unsupported Public Access target $2" >&2; exit 1 ;;
esac
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
fetch() {
    curl -fsSL --retry 3 --connect-timeout 15 --max-time 240 "$1" -o "$work/$2"
    if command -v sha256sum >/dev/null; then
        (cd "$work" && echo "$3  $2" | sha256sum -c -)
    else
        (cd "$work" && echo "$3  $2" | shasum -a 256 -c -)
    fi
}
fetch "https://github.com/yt-dlp/yt-dlp/releases/download/2026.12.06/$tool" yt-dlp "$tool_sha"
fetch "https://github.com/denoland/deno/releases/download/v2.9.9/deno-$platform.zip" deno.zip "$deno_sha"
unzip -q "$work/deno.zip" -d "$work"
mkdir -p "$dest"
install -m 755 "$work/yt-dlp" "$work/deno" "$dest/"
fetch "https://raw.githubusercontent.com/yt-dlp/yt-dlp/2026.12.06/LICENSE" yt-dlp-LICENSE 7e12e5df4bae12cb21581ba157ced20e1986a0508dd10d0e8a4ab9a4cf94e85c
fetch "https://raw.githubusercontent.com/denoland/deno/v2.9.9/LICENSE.md" deno-LICENSE f62497fffecc0852960c8d3e6934b9db86d16396e9b604072e923892cae3a588
install -m 644 "$work/yt-dlp-LICENSE" "$work/deno-LICENSE" "$dest/"
