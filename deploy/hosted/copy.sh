#!/bin/sh
# Copies every inbox and the accounts to another company (setup.sh installs it as bycatch-copy).
#
# It runs every 15 minutes, and at once when the server makes the file copy-asked. Each copy is
# whole and stands alone. It is locked for a key that is not on this machine, and the login here can add copies
# but not take one away (docs/hosted-service.md), so whoever gets into the machine gets no older
# copy open and none deleted.
set -eu
umask 077

data=/var/lib/bycatch
state=/var/lib/bycatch-copy
seen=/run/bycatch-copy
login=${CREDENTIALS_DIRECTORY:-/etc/bycatch}/copy-login
copy_to='' copy_region='' copy_for='' copy_now=''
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
if [ -e "$data/copy-asked" ]; then
	rm -f "$data/copy-asked" || fail "$data/copy-asked cannot be removed"
	copy_now=yes
fi
[ -n "$copy_to" ] && [ -n "$copy_for" ] && [ -s "$login" ] || fail "no place for copies is set, so there are none"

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
good() { date +%s >"$seen/last-good.new" && chmod 644 "$seen/last-good.new" && mv "$seen/last-good.new" "$seen/last-good"; }
# What did not change is not sent again, but once a day all the same: old copies are deleted after
# 30 days, and the newest must never be among them.
if [ -z "$copy_now" ] && [ "${last% *}" = "$what" ] && [ $(($(date +%s) - ${last#* })) -lt 72000 ]; then
	good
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
name="$(date -u +%Y/%m/%d)/$now-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n').age"
# With it the storage refuses a copy that was damaged on the way.
md5=$(openssl md5 -binary "$work/copy.age" | base64)
# The login goes in through a file and not on the command line, where every process could read it.
printf 'user = "%s"\n' "$(head -n 1 "$login")" >"$work/curl"
got=$(curl -sS --retry 3 --max-time 600 -K "$work/curl" --aws-sigv4 "aws:amz:$copy_region:s3" \
	-H 'x-amz-content-sha256: UNSIGNED-PAYLOAD' -H "Content-MD5: $md5" \
	-T "$work/copy.age" -D "$work/head" -o "$work/answer" -w '%{http_code}' "$copy_to/$name") || got="no answer"
[ "$got" = 200 ] || fail "the copy was not taken: $got $(grep -o '<Code>[^<]*' "$work/answer" 2>/dev/null | cut -c 7-)"
echo "$what $(date +%s)" >"$state/last"
good
say "$(wc -l <"$work/sums") files, $(stat -c %s "$work/copy.age") bytes, $name"
