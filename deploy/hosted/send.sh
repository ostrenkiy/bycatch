#!/bin/sh
# Brings the locked copies to a storage at another company (setup.sh installs it as bycatch-send). It
# runs after each copy.sh that went well, as a user of its own: it knows the login and cannot read
# a note, and the server is the other way round. The login can add copies and neither read nor delete
# them (docs/hosted-service.md).
set -eu
umask 077

out=/var/lib/bycatch-send
seen=/run/bycatch-copy
login=${CREDENTIALS_DIRECTORY:?it is started by systemd}/copy-login
copy_to='' copy_region=''
# shellcheck disable=SC1090
. "${BYCATCH_SERVICE_CONF:-$CREDENTIALS_DIRECTORY/service.conf}"

say() { echo "send: $*"; }
fail() {
	say "$*" >&2
	exit 1
}

exec 9>"$out/.lock"
flock -w 600 9 || fail "the one before is still sending"
[ -n "$copy_to" ] && [ -s "$login" ] || fail "no place for copies is set, so they stay on this machine"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 1' INT TERM HUP
# The login goes in through a file and not on the command line, where every process could read it.
printf 'user = "%s"\n' "$(head -n 1 "$login")" >"$work/curl"

find "$out" -maxdepth 1 -type f -name '2*.age' -printf '%f\n' | grep -Ex '[0-9]{8}T[0-9]{6}Z-[0-9a-f]{8}\.age' | sort >"$work/list" || true
while IFS= read -r name; do
	# With it the storage refuses a copy that was damaged on the way.
	md5=$(openssl md5 -binary "$out/$name" | base64)
	to=$(echo "$name" | sed 's,^\(....\)\(..\)\(..\),\1/\2/\3/&,')
	got=$(curl -sS --retry 3 --max-time 600 -K "$work/curl" --aws-sigv4 "aws:amz:$copy_region:s3" \
		-H 'x-amz-content-sha256: UNSIGNED-PAYLOAD' -H "Content-MD5: $md5" \
		-T "$out/$name" -o "$work/answer" -w '%{http_code}' "$copy_to/$to" </dev/null) || got="no answer"
	[ "$got" = 200 ] || fail "a copy was not taken: $got $(grep -o '<Code>[^<]*' "$work/answer" 2>/dev/null | cut -c 7-)"
	say "$to, $(stat -c %s "$out/$name") bytes"
	rm -f "$out/$name"
done <"$work/list"
# For the watcher: everything there was to copy is at the other company.
date +%s >"$seen/last-good.new" && chmod 644 "$seen/last-good.new" && mv "$seen/last-good.new" "$seen/last-good"
