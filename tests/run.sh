#!/bin/sh
# Tests RedBack: its parts by themselves, then servers in temporary folders with simulated players.
# Needs Python 3 and Go. Ports 19139 to 19152 must be free. With -v it lists every check.
set -eu
cd "$(dirname "$0")/.."
blood test --release
blood build --release -o redback
(cd tools && go vet ./bot && go build -o ../build/bot ./bot)
python3 tests/play.py "$@"
echo "All tests passed."
