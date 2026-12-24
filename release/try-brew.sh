#!/bin/sh
# Installs tq with Homebrew from a tap of its own on this computer, checks it, and takes all of it
# out again. The formula is made keg-only for this, so `tq` in your terminal and in running
# sessions stays the one you have.
#
#   sh release/try-brew.sh
set -eu
[ -f go.mod ] || { echo "run it at the top of the repository" >&2; exit 1; }
tap=tq-test/try
if brew list --formula 2>/dev/null | grep -qx tq || brew tap | grep -qx "$tap"; then
	echo "Homebrew has a tq or the tap $tap already; nothing was changed" >&2
	exit 1
fi
export HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_INSTALL_CLEANUP=1 HOMEBREW_NO_ANALYTICS=1 HOMEBREW_NO_ENV_HINTS=1
out=$(mktemp -d)
clean() {
	brew uninstall --formula "$tap/tq" >/dev/null 2>&1 || true
	brew untap "$tap" >/dev/null 2>&1 || true
	rm -rf "$out"
}
trap clean EXIT

go run ./release -version v0.0.1-brew -out "$out" -from "file://$out"
brew tap-new --no-git "$tap" >/dev/null
dir=$(brew --repository "$tap")
mkdir -p "$dir/Formula"
awk '{ print } /^  license / { print "\n  keg_only \"this is a test\"" }' "$out/tq.rb" >"$dir/Formula/tq.rb"

echo "== style, of the formula as it is"
cp "$out/tq.rb" "$out/style.rb" && brew style "$out/style.rb" || echo "(style has remarks)"
echo "== install"
brew install "$tap/tq"
tq="$(brew --prefix "$tap/tq")/bin/tq"
echo "== the installed program"
"$tq" version
if [ "$(uname -s)" = Darwin ]; then
	xattr -l "$tq"
	! xattr -p com.apple.quarantine "$tq" >/dev/null 2>&1 || { echo "FAILED: it carries the mark of a download" >&2; exit 1; }
	codesign -v "$tq" && echo "the signature the linker gave it is whole"
fi
echo "== the formula's own test"
brew test "$tap/tq"
echo "ok  installed with Homebrew, started, and taken out again"
