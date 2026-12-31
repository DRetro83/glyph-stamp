#!/bin/sh
# Glyph Stamp @VERSION@ - ISO to USB stick, IMG to SD card. Part of Glyph. Runs on its own:
# nothing to install. Keep it in one folder with ISO and IMG, on your pc or on a stick.
#
#   sh Glyph-Stamp.sh             start it
#   sh Glyph-Stamp.sh --browser   in a normal browser tab instead of a window of its own
#   sh Glyph-Stamp.sh --list      only show the sticks and cards it would offer
#   sh Glyph-Stamp.sh --menu      add it to your start menu
#   sh Glyph-Stamp.sh --remove    remove the menu entry and the unpacked copy
#
# The program itself (one file per kind of processor) is behind the last line of this script.
set -eu
BUILD="@BUILD@"
SELF=$(readlink -f "$0")
DIR=$(dirname "$SELF")
CACHE="${XDG_CACHE_HOME:-${HOME:?}/.cache}/glyph-stamp"
ENTRY="${XDG_DATA_HOME:-${HOME:?}/.local/share}/applications/glyph-stamp.desktop"
say() {
  if [ -t 1 ]; then echo "$1"
  elif command -v notify-send >/dev/null 2>&1; then notify-send "Glyph Stamp" "$1"
  else echo "$1"; fi
}
case "${1:-}" in
  --remove)
    rm -f "$ENTRY"
    for d in "${CACHE:?}"/*; do # only what this script unpacked itself
      if [ -f "$d/glyph-stamp" ]; then rm -f "$d/glyph-stamp"; rmdir "$d" 2>/dev/null || true; fi
    done
    rm -rf "${CACHE:?}/window" # the profile of its own window
    say "Glyph Stamp: menu entry removed. Your ISO and IMG folders are still there."; exit 0 ;;
  --menu)
    case "$SELF" in *[\"\\\`\$%]*) say "Move Glyph Stamp to a folder with a simpler name first."; exit 1 ;; esac
    mkdir -p "$(dirname "$ENTRY")"
    printf '[Desktop Entry]\nType=Application\nName=Glyph Stamp\nComment=Put an ISO on a USB stick or an IMG on an SD card\nComment[nl]=Zet een ISO op een USB-stick of een IMG op een SD-kaart\nExec=sh "%s"\nIcon=drive-removable-media-usb\nCategories=System;Utility;\nStartupWMClass=glyph-stamp\n' "$SELF" > "$ENTRY"
    say "Glyph Stamp is in your start menu."; exit 0 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) A=amd64 ;;
  i?86) A=386 ;;
  aarch64|arm64) A=arm64 ;;
  armv6*|armv7*|armv8*|armhf) A=arm ;;
  *) say "Glyph Stamp does not run on this processor: $(uname -m)"; exit 1 ;;
esac
# unpack once; some places don't allow starting programs, so try another one then
for C in "$CACHE" "/tmp/glyph-stamp-$(id -u)"; do
  if [ "$C" != "$CACHE" ]; then # /tmp is shared: only use a folder that is really ours
    mkdir -m 700 "$C" 2>/dev/null || true
    if [ -L "$C" ] || [ ! -O "$C" ]; then continue; fi
  fi
  BIN="$C/$BUILD/glyph-stamp"
  if [ ! -x "$BIN" ]; then
    mkdir -p "$C/$BUILD" 2>/dev/null || continue
    N=$(awk '/^__PAYLOAD__$/{print NR+1; exit}' "$SELF")
    tail -n +"$N" "$SELF" | tar -xOf - "$A.gz" | gzip -dc > "$BIN.new" || continue
    chmod 755 "$BIN.new"; mv "$BIN.new" "$BIN"
    # unpacked copies of older versions, not used for a week or more
    for d in "$C"/*; do
      if [ "$d" != "$C/$BUILD" ] && [ ! -L "$d" ] && [ -n "$(find "$d/glyph-stamp" -maxdepth 0 -type f -mtime +7 2>/dev/null)" ]; then
        rm -f "$d/glyph-stamp"; rmdir "$d" 2>/dev/null || true
      fi
    done
  fi
  if "$BIN" --version >/dev/null 2>&1; then exec "$BIN" --home "$DIR" --self "$SELF" "$@"; fi
done
say "Glyph Stamp could not be unpacked."
exit 1
__PAYLOAD__
