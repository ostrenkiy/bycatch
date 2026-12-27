#!/bin/sh
# Runs the tests of the line above the prompt (internal/setup/net/net.test.ts) with Claude
# Code's own test kit. It needs `claude` on the PATH, but no sign-in, no session and no network.
#
#   sh release/try-net.sh
set -eu
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/home" "$work/plugin/tests"
cp -R plugin/. "$work/plugin/"
cp internal/setup/net/*.js "$work/plugin/hooks/"
cp internal/setup/net/*.test.ts "$work/plugin/tests/"
cd "$work/plugin"
env -i PATH="$PATH" HOME="$work/home" claude plugin test
