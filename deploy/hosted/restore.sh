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
data=/var/lib/bycatch
start=$(date +%s)
work=$(mktemp -d /var/lib/bycatch-restore.XXXXXX)
trap 'rm -rf "$work"' EXIT

age -d -i "$2" -o "$work/copy.tar.gz" "$1" || fail "this key does not open this copy. Nothing was changed"
tar -xzf "$work/copy.tar.gz" -C "$work" --no-same-owner || fail "the copy cannot be unpacked. Nothing was changed"
rm "$work/copy.tar.gz"
cat "$work/about"
# An older program cannot open what a newer one wrote.
made=$(sed -n 's/^by bycatch \(v[0-9.]*\).*/\1/p' "$work/about")
have=$(/usr/local/bin/bycatch version | awk 'NR == 1 { print $2 }')
[ -z "$made" ] || [ "$(printf '%s\n' "$made" "$have" | sort -V | tail -n 1)" = "$have" ] ||
	fail "$made made this copy, and $have is installed here. Set the machine up with $made first. Nothing was changed"
(cd "$work/data" && sha256sum -c --quiet ../sums) || fail "the copy is not whole. Nothing was changed"
# Every file, before anything is touched.
find "$work/data" -name '*.db' -type f >"$work/list"
while IFS= read -r file; do
	[ "$(sqlite3 "file:$file?mode=ro" 'PRAGMA integrity_check')" = ok ] || fail "${file#"$work/data/"} is damaged. Nothing was changed"
done <"$work/list"

# Not to send a half-restored state over good copies, and not to report meanwhile.
systemctl stop bycatch-copy.timer bycatch-copy.path bycatch-watch.timer bycatch-copy bycatch
aside="$data.before-$(date -u +%Y%m%dT%H%M%SZ)"
mv "$data" "$aside"
mv "$work/data" "$data"
chown -R bycatch:bycatch "$data"
find "$data" -type d -exec chmod 700 {} +
find "$data" -type f -exec chmod 600 {} +
systemctl start bycatch
for _ in $(seq 30); do
	curl -fsS --max-time 2 -o /dev/null http://127.0.0.1:7878/healthz 2>/dev/null && break
	sleep 1
done
curl -fsS --max-time 2 -o /dev/null http://127.0.0.1:7878/healthz ||
	fail "the service does not answer. What was there before is in $aside"
systemctl start bycatch-copy.timer bycatch-copy.path bycatch-watch.timer
say "$(wc -l <"$work/list") files are back, and the service answers, after $(($(date +%s) - start)) seconds"
say "what was there before is in $aside"
