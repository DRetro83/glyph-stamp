#!/bin/sh
# Makes Glyph-Stamp.sh (Linux: pc 64/32-bit, ARM 64/32-bit) and Glyph-Stamp.exe (Windows 64-bit).
#   ./build.sh [OUTDIR]
set -e
cd "$(dirname "$0")"; OUT=${1:-out}; mkdir -p "$OUT" work; OUT=$(cd "$OUT" && pwd); T=$(cd work && pwd)
V=$(sed -n 's/^var version = "\(.*\)"/\1/p' src/main.go)
cd src
for a in amd64 386 arm64 arm; do
  CGO_ENABLED=0 GOOS=linux GOARCH=$a GOARM=6 go build -trimpath -ldflags "-s -w" -o "$T/$a" .
  gzip -9nf "$T/$a"
done
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o "$OUT/Glyph-Stamp.exe" .
cd ..
( cd "$T" && tar --owner=0 --group=0 --mtime=@0 -cf payload.tar amd64.gz 386.gz arm64.gz arm.gz )
B=$V-$(sha256sum "$T/payload.tar" | cut -c1-10)
{ sed -e "s/@VERSION@/$V/" -e "s/@BUILD@/$B/" head.sh; cat "$T/payload.tar"; } > "$OUT/Glyph-Stamp.sh"
chmod 755 "$OUT/Glyph-Stamp.sh"
ls -l "$OUT"
