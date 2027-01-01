# Changelog

## 0.6.0

- New: *Back up*. Keeps a whole stick or card as one `.img.gz` in your folder IMG, checked after copying. Nothing is erased. Put it back with *IMG to card*; it says so beforehand when the stick is too small

## 0.5.2

- Erases the last piece of a stick completely, also on sticks with an unusual size. A copy of the old layout could stay there
- Without internet, what you downloaded before stays usable from the list
- Closing twice quickly no longer gives an error
- Windows: a possible crash at the start is gone
- Clearer message when a file is empty

## 0.5.1

- The version is always at the bottom, with whether you have the newest one. *Look for new versions* now also looks for Glyph Stamp itself
- Old versions of ISO and IMG files: after a download it asks whether they can go, with the names and the room it gives. Never by itself, and only files that Glyph Stamp downloaded
- Shows the version of Glyph OS (and the date of Glyph handheld), as it already did for Debian
- Unpacked copies of older versions of Glyph Stamp are cleaned up after a week

## 0.5.0

- Tells you when there is a new version. On Linux one click updates it: the new file is checked with sha256 before it replaces the old one. Nothing happens by itself

## 0.4.5

- The scrollbar matches Glyph, in every colour

## 0.4.4

- GLYPH is back above STAMP on the start screen

## 0.4.3

- The start screen now looks like the one of DBash

## 0.4.2

- Shows clearly when something is on a stick: how much, a bar of used and free, and the names of the files and folders, also on the "Are you sure?" page
- Partitions shows now and after before you erase a stick, and explains GPT and MBR in plain words
- "What goes on it?" folds up to your choice

## 0.4.1

- Partitions explained in three steps: pick your stick, see what is on it now, choose what to do
- Says what is on a stick, such as an ISO or one exFAT piece, instead of "empty or unknown"
- No second title bar in the window of its own; the folder and download buttons only show where you need them

## 0.4.0

- Opens in a window of its own, without tabs and address bar, when Chromium, Chrome, Edge, Brave or Vivaldi is there. Otherwise (for example with only Firefox) in your browser, as before. `--browser` always uses a tab
- Closing the window now really stops the program; it first finishes a stick it is writing

## 0.3.0

- Partitions (Linux): see what is on a stick, SD card or external disk, make, format and delete partitions, and make a new GPT or MBR layout, with a preview of now and after. exFAT, FAT32, NTFS, ext4 and Btrfs. The same drives are left out as before: never your system's drive

## 0.2.0

- Start screen with the Glyph Stamp logo and a few real checks (folder, downloads, library, permission, sticks). Any key or click skips it; the button at the bottom turns it off

## 0.1.0

First test version. Not yet tried on a real stick or on a real Windows pc.

- ISO to USB stick, IMG (also `.img.xz` and `.img.gz`) to SD card, and wiping a stick
- Library with Glyph OS, Glyph handheld and Debian (64-bit and 32-bit pc, 64-bit and 32-bit ARM); add your own GitHub project or link
- Downloads are checked with sha256 and kept in the folders `ISO` and `IMG`, where you can also put your own files
- Reads everything back after writing
- Never offers the drive your system is on, or the stick the program is on
- One `.sh` for Linux and one `.exe` for Windows, nothing to install
- English and Dutch
