#!/bin/sh
# All tests. The second part uses loop devices, never a real drive.
set -e
cd "$(dirname "$0")/.."; mkdir -p tests/work
( cd src && go vet . && go test . && GOOS=windows go vet . && go build -tags stamptest -o ../tests/work/glyph-stamp-test . )
sed -n '/^<script>$/,/^<\/script>/p' src/ui.html | sed '1d;$d' > tests/work/ui.js
if command -v node >/dev/null; then node --check tests/work/ui.js; else echo "no node: the page's script is not checked"; fi
python3 tests/e2e.py
