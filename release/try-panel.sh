#!/bin/sh
# Runs the tests of the panel beside the chat (internal/setup/panel/net.test.ts) with Claude
# Code's own test kit. It needs `claude` on the PATH, but no sign-in, no session and no network.
#
#   sh release/try-panel.sh
set -eu
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/home" "$work/plugin/tests"
cp -R plugin/. "$work/plugin/"
cp internal/setup/panel/register.js "$work/plugin/hooks/"
cp internal/setup/panel/*.test.ts "$work/plugin/tests/"
cd "$work/plugin"
env -i PATH="$PATH" HOME="$work/home" claude plugin test
