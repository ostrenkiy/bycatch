#!/bin/sh
# Makes a locked copy of every inbox and the accounts, which send.sh then brings to another company
# (setup.sh installs it as bycatch-copy).
#
# It runs every 15 minutes, and at once when the server makes the file .copy-asked. Each copy is
# whole and stands alone. It is locked for a key that is not on this machine. The login of the storage is not
# for this part: it runs as the user of the server, which talks to everybody.
set -eu
umask 077

data=/var/lib/bycatch
state=/var/lib/bycatch-copy
out=/var/lib/bycatch-send
copy_for='' copy_now=''
# shellcheck disable=SC1090
. "${BYCATCH_SERVICE_CONF:-/etc/bycatch/service.conf}"

say() { echo "copy: $*"; }
fail() {
	say "$*" >&2
	exit 1
}

mkdir -p "$state"
exec 9>"$state/lock"
flock -w 600 9 || fail "the copy before is still running"
# First, so that what is asked for while this one runs is asked for again.
# The dot keeps its name apart from every project and space.
if [ -e "$data/.copy-asked" ]; then
	# Remembered until it is done: when this run fails, the next one makes the copy all the same.
	: >"$state/asked"
	rm -f "$data/.copy-asked" || fail "$data/.copy-asked cannot be removed"
fi
[ ! -e "$state/asked" ] || copy_now=yes
[ -n "$copy_for" ] || fail "copy_for is not set, so there are no copies"

rm -rf "$state"/work.*
work=$(mktemp -d "$state/work.XXXXXX")
trap 'rm -rf "$work"' EXIT
trap 'exit 1' INT TERM HUP
mkdir "$work/data"
now=$(date -u +%Y%m%dT%H%M%SZ)

# VACUUM INTO gives one whole file while the server goes on writing. The accounts come last: a space
# without an account in a copy would be nobody's, and an account whose space is still empty is fine.
one() {
	mkdir -p "$work/data/$(dirname "$1")"
	if ! sqlite3 -cmd '.timeout 20000' "file:$data/$1?mode=rw" "VACUUM INTO '$work/data/$1'" 2>"$work/err"; then
		[ -e "$data/$1" ] || return 0 # deleted meanwhile
		fail "$1 could not be copied: $(head -n 1 "$work/err")"
	fi
	[ "$(sqlite3 "file:$work/data/$1?mode=ro" 'PRAGMA integrity_check')" = ok ] || fail "the copy of $1 is damaged"
}
(cd "$data" && find . -name '*.db' -type f ! -path './accounts.db' -printf '%P\n') | sort >"$work/list"
[ ! -f "$data/accounts.db" ] || echo accounts.db >>"$work/list"
while IFS= read -r file; do
	case $file in *[!A-Za-z0-9._/-]*) fail "a file has a name that none of ours has" ;; esac
	one "$file"
done <"$work/list"

(cd "$work/data" && find . -type f -print0 | sort -z | xargs -0 -r sha256sum) >"$work/sums"
what=$(sha256sum <"$work/sums" | cut -d' ' -f1)
last=$(cat "$state/last" 2>/dev/null || echo none 0)
# What did not change is not sent again, but once a day all the same: old copies are deleted after
# 30 days, and the newest must never be among them.
if [ -z "$copy_now" ] && [ "${last% *}" = "$what" ] && [ $(($(date +%s) - ${last#* })) -lt 72000 ]; then
	exit 0
fi

{
	echo "made $now"
	echo "by $(/usr/local/bin/bycatch version 2>/dev/null | head -n 1)"
	echo "files $(wc -l <"$work/sums")"
} >"$work/about"
tar -C "$work" -czf "$work/copy.tar.gz" about sums data
age -r "$copy_for" -o "$work/copy.age" "$work/copy.tar.gz" || fail "the copy could not be locked"

# The name says when, and has a part nobody can guess, so that no copy takes the place of another.
name=$now-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n').age
# Written there and not moved there, so that it belongs to the group of the sender.
rm -f "$out"/.2*.age # left by a run that was cut off
cp "$work/copy.age" "$out/.$name" && chmod 640 "$out/.$name" && mv "$out/.$name" "$out/$name" || {
	rm -f "$out/.$name"
	fail "the copy could not be put where the sender takes it"
}
echo "$what $(date +%s)" >"$state/last"
rm -f "$state/asked"
# While the storage does not answer they wait, and the newest are the ones that count.
find "$out" -maxdepth 1 -name '2*.age' | sort | head -n -20 | while IFS= read -r old; do rm -f "$old"; done
say "$(wc -l <"$work/sums") files, $name"
