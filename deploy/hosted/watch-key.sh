#!/bin/sh
# Gives the watcher a new key, of an account that no person has, as root (setup.sh and restore.sh run it).
# The key is in no output and on no command line.
set -eu
umask 077
new=$(mktemp /etc/bycatch/.watch-key.XXXXXX)
trap 'rm -f "$new"' EXIT
cd /
# As the user of the server: files that root makes in the data lock it out.
runuser -u bycatch -- /usr/local/bin/bycatch serve --watcher-key --data /var/lib/bycatch >"$new" 2>/dev/null &&
	grep -Eqx 'bycatch_[A-Za-z0-9_-]{43}' "$new" || exit 1
mv "$new" /etc/bycatch/watch-key
