#!/bin/sh
# All tests. The second part uses loop devices, never a real drive.
set -e
cd "$(dirname "$0")/.."; mkdir -p tests/work
( cd src && go vet . && go test . && GOOS=windows go vet . && go build -tags stamptest -o ../tests/work/glyph-stamp-test . )
python3 tests/e2e.py
