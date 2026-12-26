#!/bin/sh
# Puts a copy that copy.sh made onto a machine that setup.sh made, as root:
#
#   sh restore.sh COPY.age KEYFILE
#
# KEYFILE is the secret key of age; take it away from the machine afterwards. What is there now is set
# aside and not deleted.
set -eu
umask 077
say() { echo "restore: $*"; }
fail() {
	say "$*" >&2
	exit 1
}
[ "$(id -u)" = 0 ] || fail "run it as root"
[ $# = 2 ] && [ -f "$1" ] && [ -f "$2" ] || fail "it is: sh restore.sh COPY.age KEYFILE"
! grep -Eq '^github_(id|secret) = ""' /etc/bycatch/service.toml ||
	fail "put github_id and github_secret into /etc/bycatch/service.toml first, or the service does not start. Nothing was changed"
data=/var/lib/bycatch
start=$(date +%s)
work=$(mktemp -d /var/lib/bycatch-restore.XXXXXX)
trap 'rm -rf "$work"' EXIT

age -d -i "$2" -o "$work/copy.tar.gz" "$1" || fail "this key does not open this copy. Nothing was changed"
# Anybody who could add a file to the storage can have made this one: it is locked with a public key.
# So it is unpacked without rights, in a folder of its own, and holds nothing but plain files.
mkdir "$work/in"
chmod 711 "$work"
chown bycatch:bycatch "$work/in"
setpriv --reuid bycatch --regid bycatch --clear-groups --no-new-privs \
	tar -xz -C "$work/in" --no-same-owner --no-same-permissions about sums data <"$work/copy.tar.gz" ||
	fail "the copy cannot be unpacked. Nothing was changed"
rm "$work/copy.tar.gz"
[ -z "$(find "$work/in" ! -type f ! -type d)" ] || fail "there are links or other odd files in the copy. Nothing was changed"
[ -z "$(find "$work/in" -name '*[!A-Za-z0-9._-]*')" ] || fail "a file in the copy has a name that none of ours has. Nothing was changed"
[ -f "$work/in/about" ] && [ -f "$work/in/sums" ] && [ -d "$work/in/data" ] || fail "something is missing in the copy. Nothing was changed"
head -c 500 "$work/in/about" | tr -cd "[:print:]\n"
# An older program cannot open what a newer one wrote.
made=$(sed -n 's/^by bycatch \(v[0-9.]*\).*/\1/p' "$work/in/about")
have=$(/usr/local/bin/bycatch version | awk 'NR == 1 { print $2 }')
[ -z "$made" ] || [ "$(printf '%s\n' "$made" "$have" | sort -V | tail -n 1)" = "$have" ] ||
	fail "$made made this copy, and $have is installed here. Set the machine up with $made first. Nothing was changed"
(cd "$work/in/data" && sha256sum --strict -c --quiet ../sums && [ "$(find . -type f | wc -l)" = "$(wc -l <../sums)" ]) || fail "the copy is not whole. Nothing was changed"
# Every file, before anything is touched.
find "$work/in/data" -name '*.db' -type f >"$work/list"
while IFS= read -r file; do
	[ "$(setpriv --reuid bycatch --regid bycatch --clear-groups sqlite3 -safe "file:$file?mode=ro" 'PRAGMA integrity_check')" = ok ] || fail "${file#"$work/in/data/"} is damaged. Nothing was changed"
done <"$work/list"

# Not to send a half-restored state over good copies, and not to report meanwhile.
systemctl stop bycatch-copy.timer bycatch-copy.path bycatch-watch.timer bycatch-copy bycatch-send bycatch
aside="$data.before-$(date -u +%Y%m%dT%H%M%SZ)"
mv "$data" "$aside"
mv "$work/in/data" "$data"
chown -R bycatch:bycatch "$data"
find "$data" -type d -exec chmod 700 {} +
find "$data" -type f -exec chmod 600 {} +
systemctl start bycatch
for _ in $(seq 30); do
	curl -fsS --max-time 2 -o /dev/null http://127.0.0.1:7878/healthz 2>/dev/null && break
	sleep 1
done
curl -fsS --max-time 2 -o /dev/null http://127.0.0.1:7878/healthz ||
	fail "the data is back, and the service does not answer: journalctl -u bycatch. What was there before is in $aside"
# The key of the watcher on this machine is none of the accounts that came back.
sh "$(dirname "$0")/watch-key.sh" || say "the watcher needs a key: put one into /etc/bycatch/watch-key"
systemctl start bycatch-copy.timer bycatch-copy.path bycatch-watch.timer
say "$(wc -l <"$work/list") files are back, and the service answers, after $(($(date +%s) - start)) seconds"
say "what was there before is in $aside"
