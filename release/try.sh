#!/bin/sh
# Plays a person who got a download and has nothing else: unpacks it, installs it, updates it
# and follows docs/getting-started.md in projects of several kinds. It works in a directory of
# its own and touches neither your Bycatch nor your PATH.
#
#   sh release/try.sh DIRECTORY-WITH-ARCHIVES VERSION
set -eu
downloads=$(cd "$1" && pwd)
version=$2
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

case "$(uname -s)" in
Darwin) name=macos ;;
Linux) case "$(uname -m)" in aarch64 | arm64) name=linux-arm64 ;; *) name=linux-amd64 ;; esac ;;
*) name=windows-amd64 ;;
esac

export HOME="$work/home"
mkdir -p "$HOME/.codex"
# Codex on Windows finds its folder without HOME and USERPROFILE, so the setup would ask the real one.
export CODEX_HOME="$HOME/.codex"
unset BYCATCH_DATA_DIR BYCATCH_PROJECT BYCATCH_SERVER TQ_DATA_DIR TQ_PROJECT TQ_SERVER XDG_DATA_HOME 2>/dev/null || true
export GIT_CONFIG_NOSYSTEM=1
bin="$HOME/.local/bin"

fail() {
	echo "FAILED: $1" >&2
	[ ! -f "$work/out" ] || cat "$work/out" >&2
	exit 1
}
# has TEXT: the last command's output holds it.
has() { grep -qF -- "$1" "$work/out" || fail "expected: $1"; }
# run COMMAND...: it has to succeed; its output is kept for has.
run() { "$@" >"$work/out" 2>&1 </dev/null || fail "exit $? from: $*"; }

cd "$work"
if [ "$name" = windows-amd64 ]; then
	export USERPROFILE="$(cygpath -w "$HOME")"
	export CODEX_HOME="$(cygpath -w "$HOME/.codex")"
	unzip -q "$downloads/bycatch-$version-$name.zip"
	install() {
		run powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$(cygpath -w "$1/install.ps1")" -Dir "$(cygpath -w "$bin")" -NoPath
	}
else
	case "$name" in
	macos) ditto -x -k "$downloads/bycatch-$version-$name.zip" . ;; # what a double click does
	*) tar xzf "$downloads/bycatch-$version-$name.tar.gz" ;;
	esac
	install() { run sh "$1/install.sh"; }
fi
top="bycatch-$version-$name"

# What a browser, a mail program or a chat does to a download on a Mac: every file in it
# carries a mark, and macOS checks a marked program before it lets it start.
if [ "$name" = macos ]; then
	file "$top/bycatch" | sed 's/^/    /'
	xattr -r -w com.apple.quarantine "0083;$(printf %x "$(date +%s)");Safari;" "$top"
	echo "    macOS on the marked program: $(spctl -a -vv -t execute "$top/bycatch" 2>&1 | tr '\n' ' ')"
fi

install "$top"
has "bycatch $version is installed in"
has "Next, once for this computer: bycatch setup"
install "$top"
has "was already installed"
if [ "$name" = macos ]; then
	! xattr -p com.apple.quarantine "$bin/bycatch" >/dev/null 2>&1 || fail "the installed program still carries the mark"
fi
if [ "$name" != windows-amd64 ]; then
	! sh "$top/install.sh" another/install.sh >"$work/out" 2>&1 || fail "two downloads at once were taken"
	has "more than one download"
fi
[ -z "$(find "$bin" -name '*new*' -o -name '*old*')" ] || fail "the installer left files behind"
export PATH="$bin:$PATH"
run bycatch version
has "bycatch $version "
echo "ok  installed, and installed again"

# The one line of the guide, with these archives: it downloads, checks, installs and sets up.
if [ -f "$downloads/install.sh" ]; then
	(
		export HOME="$work/one line"
		unset BYCATCH_INSTALL_DIR XDG_CONFIG_HOME CLAUDE_CONFIG_DIR 2>/dev/null || true
		export CODEX_HOME="$HOME/.codex"
		mkdir -p "$HOME/.claude" "$HOME/.codex"
		printf '{"model": "opus"}\n' >"$HOME/.claude/settings.json"
		cp "$HOME/.claude/settings.json" "$work/settings-before"
		# Without the program of the steps above, and without one that Homebrew or Scoop looks after: the
		# line rightly leaves that alone, and here it is to install its own.
		PATH=$(printf '%s\n' "$PATH" | tr : '\n' | while IFS= read -r dir; do
			[ -e "$dir/bycatch" ] || [ -e "$dir/bycatch.exe" ] || printf '%s:' "$dir"
		done)
		PATH=${PATH%:}
		if [ "$name" = windows-amd64 ]; then
			export USERPROFILE="$(cygpath -w "$HOME")" CODEX_HOME="$(cygpath -w "$HOME/.codex")"
			get() { run powershell.exe -NoProfile -ExecutionPolicy Bypass -Command "Get-Content -Raw '$(cygpath -w "$downloads/install.ps1")' | iex"; }
		else
			get() { sh -s -- --tasks files <"$downloads/install.sh" >"$work/out" 2>&1 || fail "the one-line install"; }
		fi
		# A program that is here on a computer that nobody ever set up is only updated.
		line() { if [ "$name" = windows-amd64 ]; then get; else run sh "$downloads/install.sh"; fi; }
		mkdir -p "$HOME/.local/bin"
		cp "$bin"/bycatch* "$HOME/.local/bin/"
		line
		has "was never set up, so nothing else was changed"
		cmp "$HOME/.claude/settings.json" "$work/settings-before" || fail "an update wrote into the settings"
		# A Codex that is installed is asked about the plugin, and makes files of its own in its folder.
		for ours in hooks.json AGENTS.md rules/bycatch.rules; do
			[ ! -e "$HOME/.codex/$ours" ] || fail "an update wrote .codex/$ours"
		done
		[ -z "$(find "$HOME/.claude" "$HOME/.agents" -type f ! -path "$HOME/.claude/settings.json" 2>/dev/null)" ] || fail "an update wrote files: $(find "$HOME/.claude" "$HOME/.agents" -type f 2>/dev/null)"
		echo "ok  the one line: only the program where nobody set up"
		rm "$HOME"/.local/bin/bycatch*
		get
		has "This computer is set up."
		[ "$(sed -n '/^This computer/,$p' "$work/out" | wc -l)" -le 24 ] || fail "the result is longer than a screen"
		grep -q "hook session-start" "$HOME/.claude/settings.json" || fail "Claude Code has no hook"
		get
		has "nothing had to change"
		line
		has "nothing had to change"
		program=$(ls "$HOME"/.local/bin/bycatch*)
		run "$program" setup --remove
		has "The program is"
		[ ! -e "$program" ] || fail "the program is still there"
		if [ "$name" = windows-amd64 ]; then
			run powershell.exe -NoProfile -Command "[string](Get-Item HKCU:\\Environment).GetValue('Path', '', 'DoNotExpandEnvironmentNames')"
			! grep -qF "$(cygpath -wl "$HOME")" "$work/out" || fail "the PATH of the user still has its folder"
		fi
		cmp "$HOME/.claude/settings.json" "$work/settings-before" || fail "the settings are not what they were"
		# The setup asks a Codex that is installed about its hooks, and Codex then makes files of its own there.
		# In that case only what the setup writes for Codex has to be gone.
		codex=
		if [ -e "$HOME/.codex/installation_id" ]; then
			codex="$HOME/.codex/*"
			for ours in hooks.json AGENTS.md rules/bycatch.rules; do
				[ ! -e "$HOME/.codex/$ours" ] || fail "something was left: .codex/$ours"
			done
		fi
		[ -z "$(find "$HOME" -type f ! -path "$HOME/.claude/settings.json" ! -path "$codex" ! -path "*/PowerShell/*" ! -path "*/Microsoft/*")" ] || fail "something was left: $(find "$HOME" -type f)"
		echo "ok  the one line: installed, set up, and all of it taken out"
	)
fi

# project NAME [REMOTE]: a new repository.
project() {
	mkdir "$work/$1"
	cd "$work/$1"
	git init -q .
	[ -z "${2:-}" ] || git remote add origin "$2"
}
note() { run bycatch add "Fix the login test" --why "Fails 1 in 10." --kind task; }

project own
run bycatch init --tasks files --decisions files
note
run bycatch prime
has "1 unsorted"
run bycatch sort B-1 --send --owner ana --done-when "50 runs pass"
has "docs/tasks/"
run cat docs/tasks/*.md
has "Fix the login test"
run bycatch prime
has "0 unsorted"
echo "ok  a project of one's own, in files"

project linear
run bycatch init --tasks "Linear, team Web" --decisions files
note
run bycatch sort B-1 --send --owner ana --done-when "50 runs pass"
has "Linear, team Web"
run bycatch sort B-1 --placed https://linear.example/WEB-1 --owner ana
run bycatch prime
has "0 unsorted"
echo "ok  tasks in Linear, through the agent"

project gitlab https://gitlab.example.com/ana/site.git
run bycatch init
note
run bycatch sort B-1 --send --owner ana --done-when "50 runs pass"
has "nobody has chosen yet"
run bycatch prime
has "1 unsorted"
echo "ok  nothing chosen yet: the item waits"

cd "$work/own"
hook() { printf '{"session_id":"s-1","cwd":"%s","hook_event_name":"%s","source":"startup"}' "$(pwd -W 2>/dev/null || pwd)" "$2" | bycatch hook "$1" --harness claude-code >"$work/out" 2>&1 || fail "hook $1"; }
BYCATCH_SESSION=s-1 run bycatch add "Use UTC everywhere" --why "Two clocks disagreed." --kind decision
hook session-start SessionStart
has "Use UTC everywhere"
echo "ok  the next session starts with the list"

run bycatch init --remove
rm .bycatch.rules.toml
git status --porcelain >"$work/out"
[ "$(cat "$work/out")" = "?? docs/" ] || fail "bycatch init --remove left more than the entries in docs/"
echo "ok  taken out again"
