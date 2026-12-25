#!/bin/sh
# Installs or updates Bycatch on macOS and Linux, from the folder this file is in:
#
#   sh install.sh
#
# It copies one file, bycatch, to ~/.local/bin (or to BYCATCH_INSTALL_DIR) and changes nothing
# else. Running a newer copy of it updates Bycatch. `bycatch setup --remove` takes Bycatch off this
# computer, that file included.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
dir=${BYCATCH_INSTALL_DIR:-$HOME/.local/bin}

fail() {
	echo "bycatch was not installed: $1" >&2
	exit 1
}

# "sh bycatch-*/install.sh" with two downloads side by side would start the first of them, which
# is the older one.
[ $# -eq 0 ] || fail "there is more than one download here. Name one: sh FOLDER/install.sh"
[ -f "$here/bycatch" ] || fail "there is no bycatch beside install.sh. Unpack the whole download and run it from there."

case "$(uname -s)-$(uname -m)" in
Darwin-*) need=macos ;;
Linux-aarch64 | Linux-arm64) need=linux-arm64 ;;
Linux-x86_64 | Linux-amd64) need=linux-amd64 ;;
Linux-*) fail "there is no download for a Linux computer of the type $(uname -m) yet." ;;
*) fail "this download is for macOS and Linux. On Windows use the one for Windows." ;;
esac
have=$(cat "$here/system.txt" 2>/dev/null || true)
[ "$have" = "$need" ] || fail "this is the download for $have, and this computer needs the one for $need."

mkdir -p "$dir" || fail "$dir cannot be made."
old=
[ ! -x "$dir/bycatch" ] || old=$("$dir/bycatch" version 2>/dev/null | awk '{print $2}') || old=

# The new program is tried under another name first, so that a copy that does not start
# never takes the place of one that does.
new="$dir/.bycatch-new-$$"
trap 'rm -f "$new"' EXIT
cp "$here/bycatch" "$new" || fail "$dir cannot be written to."
chmod 755 "$new"
if [ "$need" = macos ] && xattr -p com.apple.quarantine "$new" >/dev/null 2>&1; then
	# The mark a browser or a chat puts on a download. Bycatch is not signed with Apple yet,
	# so macOS would refuse to start it.
	xattr -d com.apple.quarantine "$new"
	echo "macOS had marked bycatch as downloaded; that mark was taken off the installed copy."
fi
now=$("$new" version | awk '{print $2}') || now=
[ -n "$now" ] || fail "the new program does not start here."
mv -f "$new" "$dir/bycatch"

if [ -z "$old" ]; then
	echo "bycatch $now is installed in $dir."
elif [ "$old" = "$now" ]; then
	echo "bycatch $now was already installed in $dir; it was put there again."
else
	echo "bycatch is updated from $old to $now in $dir."
fi

found=$(command -v bycatch 2>/dev/null || true)
# The one-line install (get.sh.tmpl) goes on with `bycatch setup`, which sees to the PATH.
part=${BYCATCH_INSTALL_PART:-}
if [ -z "$found" ] && [ -z "$part" ]; then
	case "${SHELL:-}" in
	*/zsh) profile="$HOME/.zshrc" ;;
	*/bash) if [ "$need" = macos ]; then profile="$HOME/.bash_profile"; else profile="$HOME/.bashrc"; fi ;;
	*) profile="$HOME/.profile" ;;
	esac
	echo
	echo "One step is left: your terminal does not look in $dir yet. Run this line,"
	echo "then open a new terminal and restart Claude Code or Codex:"
	echo
	echo "  echo 'export PATH=\"$dir:\$PATH\"' >> \"$profile\""
elif [ -n "$found" ] && [ "$found" != "$dir/bycatch" ]; then
	echo
	echo "Careful: typing bycatch starts another program, $found."
	echo "Remove that one, or put $dir before it in your PATH."
fi
command -v git >/dev/null 2>&1 || {
	echo
	echo "bycatch works in Git repositories, and git was not found on this computer."
}
[ -z "$part" ] || exit 0
echo
echo "Next, once for this computer: bycatch setup"
