#!/bin/sh
# Checks the service the way a program uses it, and tells a watcher at another company that all is well
# (setup.sh installs it as bycatch-watch, every 5 minutes). The watcher reports when that word does
# not come. So a machine that is gone, a network that is down and a fault in this script are
# reported as well, and not only what is checked here.
set -u
umask 077
api_name='' app_name=''
have=${CREDENTIALS_DIRECTORY:?it is started by systemd}
# shellcheck disable=SC1091
. "$have/service.conf"
ca=${watch_ca:-}

wrong=
bad() {
	echo "watch: $*" >&2
	wrong="$wrong$*; "
}
call() { # NAME PATH [DATA]
	curl -sS --max-time 20 ${ca:+--cacert "$ca"} -K "$RUNTIME/curl" ${3:+--data "$3"} "https://$1$2" 2>&1
}
RUNTIME=$(mktemp -d)
trap 'rm -rf "$RUNTIME"' EXIT
key=$(head -n 1 "$have/watch-key")
printf 'header = "Authorization: Bearer %s"\nheader = "Content-Type: application/json"\n' "$key" >"$RUNTIME/curl"

# A test account saves something and reads it again. It is always the same note, so nothing grows.
if [ -z "$key" ]; then
	bad "there is no key for the test account"
else
	now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
	op() { call "$api_name" "/v1/watch/$1" "{\"meta\":{\"actor\":\"watch\",\"kind\":\"agent\",\"session\":\"watch\"},\"args\":$2}"; }
	id=$(op inbox_add "{\"note\":{\"key\":\"watch\",\"title\":\"The watcher writes here\",\"at\":\"$now\"}}" | jq -r '.. | .id? // empty' 2>/dev/null | head -n 1)
	id=${id#B-}
	if echo "$id" | grep -Eqx '[0-9]+'; then
		op inbox_update "{\"id\":$id,\"change\":{\"done_when\":\"$now\"}}" >/dev/null
		op inbox_get "{\"id\":$id}" | grep -qF "\"$now\"" || bad "a note was saved and is not there"
	else
		bad "no note can be saved"
	fi
fi
[ "$(curl -sS -o /dev/null --max-time 20 ${ca:+--cacert "$ca"} -w '%{http_code}' "https://$app_name/healthz" 2>/dev/null)" = 200 ] ||
	bad "the pages for people do not answer"

for what in programs people; do
	name=$api_name
	[ "$what" = programs ] || name=$app_name
	openssl s_client -connect "$name:443" -servername "$name" </dev/null 2>/dev/null |
		openssl x509 -noout -checkend "${watch_cert:-1209600}" >/dev/null 2>&1 || bad "the certificate of the address for $what ends within two weeks or is missing"
done

last=$(cat /run/bycatch-copy/last-good 2>/dev/null || echo 0)
[ $(($(date +%s) - last)) -lt 2700 ] || bad "the last copy is older than 45 minutes"
used=$(df -P /var/lib | awk 'NR == 2 { sub("%", "", $5); print $5 }')
[ "$used" -lt 80 ] || bad "the disk is $used% full"
used=$(df -Pi /var/lib | awk 'NR == 2 { sub("%", "", $5); print $5 }')
[ "$used" = - ] || [ "$used" -lt 80 ] || bad "the disk has few places for files left"
free=$(awk '/^MemAvailable/ { print int($2 / 1024) }' /proc/meminfo)
[ "$free" -gt 40 ] || bad "only $free MB of memory are left"

beat=$(head -n 1 "$have/heartbeat")
[ -n "$beat" ] || { echo "watch: nobody outside is told" >&2; exit 1; }
printf 'url = "%s%s"\n' "$beat" "${wrong:+/fail}" >"$RUNTIME/beat"
curl -fsS --retry 3 --max-time 30 -o /dev/null -K "$RUNTIME/beat" --data-raw "${wrong:-ok}" || echo "watch: the watcher outside does not answer" >&2
[ -z "$wrong" ]
