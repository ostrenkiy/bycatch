#!/bin/sh
# Says yes to one published version (setup.sh installs it as bycatch-approve). For a key in
# /root/.ssh/authorized_keys that can do this and nothing else, and that GitHub does not have:
#
#   restrict,command="/usr/local/sbin/bycatch-approve" ssh-ed25519 AAAA...
#
#   ssh -i KEY root@MACHINE v1.2.3 SHA256
set -u
# What the caller sent is taken apart here and never run.
# shellcheck disable=SC2086
if [ -n "${SSH_ORIGINAL_COMMAND:-}" ]; then
	set -f
	set -- $SSH_ORIGINAL_COMMAND
fi
if [ $# = 0 ]; then
	/usr/local/sbin/bycatch-update
	exit
fi
[ $# = 2 ] && echo "$1" | grep -Eqx 'v[0-9]+\.[0-9]+\.[0-9]+' && echo "$2" | grep -Eqx '[0-9a-f]{64}' || {
	echo "it takes a version and the checksum of its download, such as v1.2.3 and 64 letters and digits" >&2
	exit 2
}
# As a unit of its own: when the connection breaks, the update goes on to its end.
systemd-run --quiet --collect --wait --unit "bycatch-approved-$$" -p PrivateTmp=yes -p TimeoutStartSec=30min \
	/usr/local/sbin/bycatch-update --to "$1" "$2"
code=$?
journalctl --no-pager -o cat -u "bycatch-approved-$$" | grep bycatch-update:
exit "$code"
