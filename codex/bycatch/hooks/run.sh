#!/bin/sh
# Runs a hook of Bycatch with the program that is installed on this computer. An app that was not
# started from a terminal does not know every folder of a shell, so it looks in the usual ones too.
# It never fails: a hook of ours stops no session.
for program in "$(command -v bycatch 2>/dev/null)" "$HOME/.local/bin/bycatch" \
	/opt/homebrew/bin/bycatch /usr/local/bin/bycatch /home/linuxbrew/.linuxbrew/bin/bycatch; do
	if [ -n "$program" ] && [ -x "$program" ]; then
		"$program" hook "$1" --harness codex
		exit 0
	fi
done

# No program yet. The start of a session says so, once a day.
[ "$1" = session-start ] || exit 0
said=${PLUGIN_DATA:-}/said-no-program
[ -n "${PLUGIN_DATA:-}" ] && [ -n "$(find "$said" -mtime -1 2>/dev/null)" ] && exit 0
cat "$(dirname "$0")/no-program.txt"
[ -n "${PLUGIN_DATA:-}" ] && mkdir -p "$PLUGIN_DATA" 2>/dev/null && : >"$said" 2>/dev/null
exit 0
