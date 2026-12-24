#!/usr/bin/env sh
set -eu
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
CXX_BIN=${CXX:-c++}
TMP_BIN=$(mktemp "${TMPDIR:-/tmp}/domus-panel-tests.XXXXXX")
trap 'rm -f "$TMP_BIN"' EXIT HUP INT TERM
"$CXX_BIN" -std=c++11 -Wall -Wextra -Werror -pedantic -I"$ROOT/include" "$ROOT/test/native/test_network_policy.cpp" -o "$TMP_BIN"
"$TMP_BIN"
