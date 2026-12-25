#!/bin/sh
# Installs Bycatch with Homebrew from a tap of its own on this computer, checks it, and takes all of it
# out again. The formula is made keg-only for this, so `bycatch` in your terminal and in running
# sessions stays the one you have. What stays behind: the Ruby gems that `brew style` and
# `brew test` fetch for themselves the first time.
#
#   sh release/try-brew.sh
set -eu
[ -f go.mod ] || { echo "run it at the top of the repository" >&2; exit 1; }
tap=bycatch-test/try
if brew list --formula 2>/dev/null | grep -qx bycatch || brew tap | grep -qx "$tap"; then
	echo "Homebrew has a bycatch or the tap $tap already; nothing was changed" >&2
	exit 1
fi
export HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_INSTALL_CLEANUP=1 HOMEBREW_NO_ANALYTICS=1 HOMEBREW_NO_ENV_HINTS=1
out=$(mktemp -d)
# Without this the commands for developers switch a developer mode on, for good.
export HOMEBREW_DEVELOPER=1 HOMEBREW_CACHE="$out/cache"
clean() {
	brew uninstall --formula "$tap/bycatch" >/dev/null 2>&1 || true
	brew untap "$tap" >/dev/null 2>&1 || true
	rm -rf "$out"
}
trap clean EXIT

go run ./release -version v0.0.1-brew -out "$out" -from "file://$out"
brew tap-new --no-git "$tap" >/dev/null
dir=$(brew --repository "$tap")
mkdir -p "$dir/Formula"
cp "$out/bycatch.rb" "$dir/Formula/bycatch.rb"
echo "== style"
brew style "$tap/bycatch"
awk '{ print } /^  license / { print "\n  keg_only \"this is a test\"" }' "$out/bycatch.rb" >"$dir/Formula/bycatch.rb"
echo "== install"
brew install "$tap/bycatch"
bycatch="$(brew --prefix "$tap/bycatch")/bin/bycatch"
echo "== the installed program"
"$bycatch" version
if [ "$(uname -s)" = Darwin ]; then
	xattr -l "$bycatch"
	! xattr -p com.apple.quarantine "$bycatch" >/dev/null 2>&1 || { echo "FAILED: it carries the mark of a download" >&2; exit 1; }
	# Apple silicon starts nothing without a signature, if only the one the Go linker gives.
	# The Intel half has none and needs none.
	codesign -v --arch arm64 "$bycatch"
	echo "the signature of the half for Apple silicon is whole"
fi
echo "== the formula's own test"
brew test "$tap/bycatch"
echo "ok  installed with Homebrew, started, and taken out again"
