# Glyph Stamp

Put an ISO on a USB stick, or an IMG on an SD card. For Linux and Windows, with nothing to install.
Part of [Glyph](https://github.com/DRetro83/glyph), but it runs on its own. *Nederlands: zie onderaan.*

> **Test version.** Putting an ISO on a real stick works on Linux. It is not tried yet on a real Windows pc. Use a stick without anything important on it.

![The start screen](docs/start.png)

![Glyph Stamp](docs/screenshot.png)

*Pictures from a test; the real downloads are much bigger.*

## Start it

Download from [Releases](https://github.com/DRetro83/glyph-stamp/releases) and put it in a folder of its own.

| | |
|---|---|
| **Linux** (pc and ARM, 64-bit and 32-bit) | `sh Glyph-Stamp.sh` |
| **Windows** 10 or 11, 64-bit | double-click `Glyph-Stamp.exe` (it is not signed, so Windows may warn) |

It opens in a window of its own if you have Chromium, Chrome, Edge, Brave or Vivaldi, and otherwise in your browser. Everything stays on your own pc. On Linux, `sh Glyph-Stamp.sh --list` only shows which sticks and cards it sees, and `--menu` adds it to your start menu.

## What it does

- **Library:** Glyph OS, Glyph handheld and Debian (GNOME, KDE Plasma, Xfce, netinst), for 64-bit and 32-bit pcs and ARM. It finds the newest version by itself.
- **Your own:** add a GitHub project or a download link, or put files in the folders `ISO` and `IMG` next to the program.
- **Checked:** downloads are compared with the maker's sha256, and the stick is read back after writing. If a link has no checksum, it says so.
- **Back up:** keep a whole stick or card as an `.img.gz`, and put it back later on one of the same size or bigger.
- **Old versions:** after a download it asks whether the older ones can go. Only files it downloaded itself.
- **Wipe:** make a stick empty again, as exFAT, FAT32 or ext4 (ext4 on Linux only).
- **Partitions** (Linux): make, format and delete partitions on a stick, card or external disk, as exFAT, FAT32, NTFS, ext4 or Btrfs, with a GPT or MBR layout. Resizing is not possible; use GParted for that.

It tells you when there is a new Glyph Stamp; on Linux one click updates it. The start screen can be turned off with the button at the bottom of the window.

Windows ISOs don't work: they are not made to be simply copied to a stick. Glyph Stamp says so before anything is erased.

## Which drives it offers

Only USB sticks and SD cards. The drive your system runs from, and the stick Glyph Stamp itself is on, are never in the list. External disks are hidden until you ask for them. The part that writes looks the drive up again right before it starts, and refuses anything that is not on its own list.

On Linux only that part runs as administrator, through `pkexec`. Formatting needs `exfatprogs` (exFAT), `dosfstools` (FAT32), `ntfs-3g` (NTFS) or `btrfs-progs` (Btrfs), and Partitions needs `fdisk`.

## Build and test

Needs Go 1.24 or newer.

```sh
./build.sh            # makes out/Glyph-Stamp.sh and out/Glyph-Stamp.exe
sudo tests/run.sh     # all tests, on loop devices
```

## Nederlands

Glyph Stamp zet een ISO op een USB-stick of een IMG op een SD-kaart. Je hoeft niets te installeren: start `sh Glyph-Stamp.sh` op Linux, of `Glyph-Stamp.exe` op Windows. Het programma zelf is ook in het Nederlands. Meer uitleg staat in [LEESMIJ.txt](LEESMIJ.txt).

## Licence

GPL-3.0, see [LICENSE](LICENSE). It uses [xz](https://github.com/ulikunitz/xz) by Ulrich Kunitz, under its own [licence](src/third/xz/LICENSE).
