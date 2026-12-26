#!/bin/sh
# Plays Claude Code with the plugin of a release on a computer that has no Bycatch: starts its
# hooks by their path, and the program as an agent does. It works in a directory of its own and
# touches neither your Bycatch nor your plugins. A real session is still worth a look:
#
#   claude --plugin-dir DIRECTORY/bycatch-VERSION-claude-code-plugin.zip
#
#   sh release/try-plugin.sh DIRECTORY-WITH-ARCHIVES VERSION
set -eu
archive=$(cd "$1" && pwd)/bycatch-$2-claude-code-plugin.zip
version=$2
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/home" "$work/data" "$work/project"
export HOME="$work/home" BYCATCH_DATA_DIR="$work/data" TQ_DATA_DIR="$work/data" BYCATCH_SERVER= TQ_SERVER= GIT_CONFIG_NOSYSTEM=1
mkdir "$work/codex"
export CODEX_HOME="$work/codex"
case "$(uname -s)" in MINGW* | MSYS*) export CODEX_HOME="$(cygpath -w "$CODEX_HOME")" ;; esac
unset BYCATCH_PROJECT TQ_PROJECT BYCATCH_SESSION TQ_SESSION 2>/dev/null || true

fail() {
	echo "FAILED: $1" >&2
	[ ! -f "$work/out" ] || cat "$work/out" >&2
	exit 1
}
has() { grep -qF -- "$1" "$work/out" || fail "expected: $1"; }
run() { "$@" >"$work/out" 2>&1 </dev/null || fail "exit $? from: $*"; }

# The folder has a space, as a user's name on Windows can.
mkdir "$work/a folder"
cd "$work/a folder"
case "$(uname -s)" in
Darwin) ditto -x -k "$archive" . ;;
*) unzip -q "$archive" ;;
esac
plugin="$work/a folder/bycatch"
grep -q "\"version\": \"${version#v}\"" "$plugin/.claude-plugin/plugin.json" || fail "the plugin does not carry the version $version"
if command -v claude >/dev/null 2>&1; then
	run claude plugin validate "$plugin" --strict
	echo "ok  Claude Code takes the plugin"
fi

cd "$work/project"
git init -q .
hook() { printf '{"session_id":"s-1","cwd":"%s","hook_event_name":"%s","source":"startup"}' "$(pwd -W 2>/dev/null || pwd)" "$2" | "$plugin/bin/bycatch" hook "$1" --harness claude-code >"$work/out" 2>&1 || fail "hook $1"; }
hook session-start SessionStart
[ ! -s "$work/out" ] || fail "a repository that is not set up gets a message"
echo "ok  says nothing where nobody set it up"

# Claude Code puts bin/ on the PATH of the agent's shell, after everything else.
PATH="$PATH:$plugin/bin"
command -v bycatch | grep -qF "$plugin/" || echo "    (another bycatch is on the PATH, and comes first)"
program="$plugin/bin/bycatch"
run "$program" version
has "bycatch $version "
run "$program" init --only project --loop
BYCATCH_SESSION=s-1 run "$program" add "Fix the login test" --why "Fails 1 in 10." --kind task
hook stop Stop
has "Fix the login test"
hook session-end SessionEnd
hook session-start SessionStart
has "1 unsorted"
echo "ok  notes, is asked at the end of the turn, and shows it to the next session"
