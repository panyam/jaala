#!/usr/bin/env bash
# Installs Soufflé 2.5, the version CI's souffle job runs, for ./selfcheck.sh's differential (#23):
# Homebrew's bottle on macOS, the release .deb (CI's souffle group runs this script) on Debian or Ubuntu
# x86_64. It is never a Go dependency.
set -euo pipefail

DEB=x86_64-ubuntu-2404-souffle-2.5-Linux.deb
SHA512=6b86e554f6aa5abf8a8b55d8312ae37c0957c5bd6c9edeea89246db9406f645ec5e600b84fe6636b1c163da556f0da6c3d2dad46c1083413f2fcf4f95b9ac62c

if command -v souffle >/dev/null 2>&1; then
    echo "souffle already on PATH: $(souffle --version 2>&1 | grep -i version | head -1)"
elif [ "$(uname -s)" = Darwin ]; then
    brew install souffle
elif command -v apt-get >/dev/null 2>&1 && [ "$(uname -m)" = x86_64 ]; then
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    # gh downloads with the user's token, which got through when GitHub timed out anonymous
    # downloads (2026-11-09); curl with retries is the fallback.
    gh release download 2.5 -R souffle-lang/souffle -p "$DEB" -D "$tmp" 2>/dev/null ||
        curl -fsSL --retry 5 --retry-all-errors -o "$tmp/$DEB" "https://github.com/souffle-lang/souffle/releases/download/2.5/$DEB"
    echo "$SHA512  $tmp/$DEB" | sha512sum -c -
    sudo apt-get update -qq
    sudo apt-get install -y -qq "$tmp/$DEB"
else
    echo "no packaged Soufflé for $(uname -s)/$(uname -m): build 2.5 from source (souffle-lang.github.io/build)"
    exit 1
fi
