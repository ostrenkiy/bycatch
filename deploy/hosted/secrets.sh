#!/bin/sh
# Asks for the secrets of the hosted service and puts each into its file, as root on the machine:
#
#   ssh -t root@MACHINE bycatch-secrets
#
# What is typed or pasted is not shown, and it is in no command line, no log and no history. An empty
# answer leaves what is there. Then the service starts again and says whether it answers.
set -eu
umask 077
dir=/etc/bycatch

say() { echo "$*"; }
[ "$(id -u)" = 0 ] || { say "run it as root"; exit 1; }
[ -t 0 ] || { say "it needs a terminal: ssh -t root@MACHINE bycatch-secrets"; exit 1; }
trap 'stty echo' EXIT
trap 'exit 1' INT TERM HUP

# ask WHAT FORM: sets $answer, empty for "leave it". FORM is what the whole answer has to match.
ask() {
	while :; do
		printf '%s\n  (nothing is shown; Enter alone leaves it as it is): ' "$1"
		stty -echo
		IFS= read -r answer || answer=''
		stty echo
		echo
		answer=$(printf %s "$answer" | tr -d ' \t\r')
		[ -n "$answer" ] || { say "  left as it is"; return; }
		if printf '%s\n' "$answer" | grep -Eqx "$2"; then
			say "  taken, ${#answer} characters"
			return
		fi
		say "  that does not look right: once more"
	done
}

# sign_in NAME VALUE: one line of service.toml. The value never stands in a command line that others see.
sign_in() {
	[ -n "$2" ] || return 0
	new=$(mktemp "$dir/.new.XXXXXX")
	{ grep -v "^$1 *=" "$dir/service.toml" || :; printf '%s = "%s"\n' "$1" "$2"; } >"$new"
	chown root:bycatch "$new"
	chmod 640 "$new"
	mv "$new" "$dir/service.toml"
}

secret() {
	[ -n "$2" ] || return 0
	new=$(mktemp "$dir/.new.XXXXXX")
	printf '%s\n' "$2" >"$new"
	mv "$new" "$dir/$1"
}

ask "GitHub, Client ID" '[A-Za-z0-9._-]{10,80}'
sign_in github_id "$answer"
ask "GitHub, Client secret" '[A-Za-z0-9_-]{20,200}'
sign_in github_secret "$answer"
ask "Better Stack, address of the heartbeat" 'https://[A-Za-z0-9./_-]{10,200}'
secret heartbeat "$answer"
ask "Key for the watcher, from your account page (later is fine)" 'bycatch_[A-Za-z0-9_-]{43}'
secret watch-key "$answer"
answer=''

if grep -Eq '^github_(id|secret) = ""' "$dir/service.toml"; then
	say "The service still waits for what GitHub gives."
	exit 0
fi
systemctl restart bycatch
for port in 7878 7879; do
	curl -fsS --retry 10 --retry-connrefused --retry-delay 1 --max-time 20 -o /dev/null 2>/dev/null "http://127.0.0.1:$port/healthz" ||
		{ say "The service does not answer: journalctl -u bycatch"; exit 1; }
done
say "The service answers."
