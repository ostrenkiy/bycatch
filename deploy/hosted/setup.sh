#!/bin/sh
# Makes the machine of the one hosted Bycatch service out of an empty Ubuntu 24.04, as root:
#
#   sh setup.sh service.conf        safe to run again; it changes what differs and keeps the data
#
# service.conf is made from service.conf.example beside this file. No secret goes into it.
# docs/hosted-service.md says what is where, and what only a person can do.
#
# A server of your own needs none of this: docs/shared-inbox.md is for that.
set -eu
umask 022

say() { echo "setup: $*"; }
fail() {
	say "$*" >&2
	exit 1
}

[ "$(id -u)" = 0 ] || fail "run it as root"
[ $# = 1 ] && [ -f "$1" ] || fail "it is: sh setup.sh service.conf"
here=$(cd "$(dirname "$0")" && pwd)

api_name='' app_name='' version='' checksum='' download='' tls='' firewall=yes
# shellcheck disable=SC1090
. "$(readlink -f "$1")"
for need in "$api_name" "$app_name" "$version" "$checksum"; do
	[ -n "$need" ] || fail "api_name, app_name, version and checksum have to be set in $1"
done
echo "$api_name $app_name" | grep -Eqx '[a-z0-9.-]+ [a-z0-9.-]+' || fail "a name of the service is no host name"
[ "$api_name" != "$app_name" ] || fail "programs and people need a name each"
case $(uname -m) in
x86_64) arch=amd64 ;;
aarch64) arch=arm64 ;;
*) fail "there is no download for $(uname -m)" ;;
esac

export DEBIAN_FRONTEND=noninteractive
say "programs"
apt-get update -qq
apt-get install -y -qq curl ca-certificates gnupg >/dev/null
# From the makers of Caddy: the one in Ubuntu is years old, and it is what faces the internet.
if [ ! -s /usr/share/keyrings/caddy-stable-archive-keyring.gpg ]; then
	curl -fsSL https://dl.cloudsmith.io/public/caddy/stable/gpg.key | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
	echo 'deb [signed-by=/usr/share/keyrings/caddy-stable-archive-keyring.gpg] https://dl.cloudsmith.io/public/caddy/stable/deb/debian any-version main' \
		>/etc/apt/sources.list.d/caddy-stable.list
	apt-get update -qq
fi
# sqlite3 makes the copies, age locks them. Security updates of the system install themselves.
apt-get install -y -qq caddy sqlite3 age openssl jq ufw unattended-upgrades util-linux >/dev/null
printf 'APT::Periodic::Update-Package-Lists "1";\nAPT::Periodic::Unattended-Upgrade "1";\n' >/etc/apt/apt.conf.d/20auto-upgrades
printf 'Unattended-Upgrade::Origins-Pattern { "site=dl.cloudsmith.io"; };\nUnattended-Upgrade::Automatic-Reboot "true";\nUnattended-Upgrade::Automatic-Reboot-Time "03:40";\n' >/etc/apt/apt.conf.d/52bycatch-reboot

id bycatch >/dev/null 2>&1 || useradd --system --shell /usr/sbin/nologin --home-dir /nonexistent bycatch
id bycatch-send >/dev/null 2>&1 || useradd --system --shell /usr/sbin/nologin --home-dir /nonexistent bycatch-send
install -d -m 750 -o root -g bycatch /etc/bycatch
install -d -m 700 -o bycatch -g bycatch /var/lib/bycatch /var/lib/bycatch-copy
# What waits to be sent: the server's user puts it there, and the sender takes it away.
install -d -m 2770 -o bycatch-send -g bycatch-send /var/lib/bycatch-send

# Only the first time. Later versions come through bycatch-update, which tries them on a copy.
if [ ! -x /usr/local/bin/bycatch ]; then
	say "bycatch $version"
	work=$(mktemp -d)
	from=${download:-https://github.com/ostrenkiy/homebrew-tap/releases/download/$version/bycatch-$version-linux-$arch.tar.gz}
	curl -fsSL -o "$work/bycatch.tar.gz" "$from"
	echo "$checksum  $work/bycatch.tar.gz" | sha256sum -c --quiet || fail "the download is not the one the checksum is for"
	tar -xzf "$work/bycatch.tar.gz" -C "$work" --no-same-owner
	install -m 755 "$work"/bycatch-*/bycatch /usr/local/bin/bycatch
	rm -rf "$work"
fi

say "the service"
cat >/etc/systemd/system/bycatch.service <<UNIT
[Unit]
Description=Bycatch
After=network.target
StartLimitIntervalSec=0

[Service]
User=bycatch
Group=bycatch
ExecStart=/usr/local/bin/bycatch serve --accounts /etc/bycatch/service.toml --addr 127.0.0.1:7878 --data /var/lib/bycatch
Restart=always
RestartSec=2
StateDirectory=bycatch
StateDirectoryMode=0700
UMask=0077
MemoryMax=75%
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
RestrictNamespaces=yes
LockPersonality=yes
CapabilityBoundingSet=
SystemCallArchitectures=native

[Install]
WantedBy=multi-user.target
UNIT

# Two names, two local ports. The program sees which one a request came to, and need not trust the
# name a caller sends. Caddy says in X-Forwarded-For who called, and passes on no such line of theirs.
# Its own address for changing settings is off: every program here could use it, the server too.
cat >/etc/caddy/Caddyfile.new <<CADDY
{
	admin off
}

$api_name {
	${tls:+tls $tls}
	reverse_proxy 127.0.0.1:7878 {
		header_up Host {upstream_hostport}
	}
}

$app_name {
	${tls:+tls $tls}
	reverse_proxy 127.0.0.1:7879 {
		header_up Host {upstream_hostport}
	}
}
CADDY
caddy validate --adapter caddyfile --config /etc/caddy/Caddyfile.new >/dev/null 2>&1 || fail "the settings of the proxy are not valid"
mv /etc/caddy/Caddyfile.new /etc/caddy/Caddyfile

say "copies and the watcher"
install -m 755 "$here/copy.sh" /usr/local/sbin/bycatch-copy
install -m 755 "$here/send.sh" /usr/local/sbin/bycatch-send
install -m 755 "$here/watch.sh" /usr/local/sbin/bycatch-watch
install -m 755 "$here/approve.sh" /usr/local/sbin/bycatch-approve
install -m 755 "$here/secrets.sh" /usr/local/sbin/bycatch-secrets
cmp -s "$1" /etc/bycatch/service.conf || install -m 644 "$1" /etc/bycatch/service.conf
# The sign-in. What GitHub gave is put in by hand (docs/service.md); the addresses are ours.
if [ ! -e /etc/bycatch/service.toml ]; then
	(umask 077 && printf 'people = "https://%s"\nprograms = "https://%s"\ngithub_id = ""\ngithub_secret = ""\n' "$app_name" "$api_name" >/etc/bycatch/service.toml)
fi
chown root:bycatch /etc/bycatch/service.toml && chmod 640 /etc/bycatch/service.toml
# Secrets are put there by hand. An empty one switches its part off, and the watcher says so.
for secret in copy-login watch-key heartbeat; do
	[ -e "/etc/bycatch/$secret" ] || install -m 600 /dev/null "/etc/bycatch/$secret"
	chown root:root "/etc/bycatch/$secret" && chmod 600 "/etc/bycatch/$secret"
done

cat >/etc/systemd/system/bycatch-copy.service <<'UNIT'
[Unit]
Description=Make a locked copy of every inbox and the accounts
OnSuccess=bycatch-send.service
# Asked for many times in a row it has to work each time.
StartLimitIntervalSec=0

[Service]
Type=oneshot
User=bycatch
Group=bycatch
ExecStart=/usr/local/sbin/bycatch-copy
SupplementaryGroups=bycatch-send
PrivateNetwork=yes
StateDirectory=bycatch bycatch-copy
StateDirectoryMode=0700
UMask=0077
TimeoutStartSec=14min
Nice=10
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ReadWritePaths=/var/lib/bycatch-send
UNIT
cat >/etc/systemd/system/bycatch-send.service <<'UNIT'
[Unit]
Description=Bring the copies of Bycatch to another company
Wants=network-online.target
After=network-online.target
StartLimitIntervalSec=0

[Service]
Type=oneshot
# Not the user of the server: whoever takes over the server must not get the login.
User=bycatch-send
Group=bycatch-send
ExecStart=/usr/local/sbin/bycatch-send
# Read by systemd as root, and shown to this one unit only.
LoadCredential=copy-login:/etc/bycatch/copy-login
LoadCredential=service.conf:/etc/bycatch/service.conf
TimeoutStartSec=14min
UMask=0077
NoNewPrivileges=yes
ProtectSystem=strict
ReadWritePaths=/var/lib/bycatch-send /run/bycatch-copy
InaccessiblePaths=/var/lib/bycatch
ProtectHome=yes
PrivateTmp=yes
CapabilityBoundingSet=
UNIT
cat >/etc/systemd/system/bycatch-copy.timer <<'UNIT'
[Unit]
Description=Copy Bycatch every 15 minutes

[Timer]
OnCalendar=*:0/15
OnBootSec=1min
AccuracySec=10s

[Install]
WantedBy=timers.target
UNIT
# The server asks for a copy by making this file, when a key is taken back or an account deleted: a
# restore must not undo that.
cat >/etc/systemd/system/bycatch-copy.path <<'UNIT'
[Unit]
Description=Copy Bycatch when the server asks for it

[Path]
PathExists=/var/lib/bycatch/.copy-asked

[Install]
WantedBy=paths.target
UNIT
cat >/etc/systemd/system/bycatch-watch.service <<'UNIT'
[Unit]
Description=Check Bycatch and tell the watcher outside
StartLimitIntervalSec=0

[Service]
Type=oneshot
# Of its own and without rights: it needs none, and it talks to the internet.
DynamicUser=yes
ExecStart=/usr/local/sbin/bycatch-watch
LoadCredential=watch-key:/etc/bycatch/watch-key
LoadCredential=heartbeat:/etc/bycatch/heartbeat
LoadCredential=service.conf:/etc/bycatch/service.conf
BindReadOnlyPaths=/run/bycatch-copy
TimeoutStartSec=2min
UNIT
cat >/etc/systemd/system/bycatch-watch.timer <<'UNIT'
[Unit]
Description=Check Bycatch every 5 minutes

[Timer]
OnCalendar=*:2/5
AccuracySec=10s

[Install]
WantedBy=timers.target
UNIT
# When the last good copy was made, for the watcher, which may not look into the data.
printf 'd /run/bycatch-copy 0755 bycatch-send bycatch-send -\n' >/etc/tmpfiles.d/bycatch.conf
systemd-tmpfiles --create /etc/tmpfiles.d/bycatch.conf

if [ "$firewall" = yes ]; then
	say "the firewall: 22, 80 and 443"
	for port in 22 80 443; do ufw allow "$port/tcp" >/dev/null; done
	ufw allow 443/udp >/dev/null
	ufw --force enable >/dev/null
fi
if [ -d /etc/ssh/sshd_config.d ]; then
	printf 'PasswordAuthentication no\nKbdInteractiveAuthentication no\n' >/etc/ssh/sshd_config.d/10-bycatch.conf
	mkdir -p /run/sshd
	sshd -t || fail "the settings of SSH are not valid. Look before you close this connection"
	systemctl try-reload-or-restart ssh
	sshd -T | grep -qx 'passwordauthentication no' || fail "SSH still takes passwords: something else in /etc/ssh says so"
fi
mkdir -p /etc/systemd/journald.conf.d
printf '[Journal]\nSystemMaxUse=500M\nMaxRetentionSec=30day\n' >/etc/systemd/journald.conf.d/bycatch.conf
if [ ! -e /swapfile ] && ! swapon --show | grep -q .; then
	fallocate -l 1G /swapfile && chmod 600 /swapfile && mkswap /swapfile >/dev/null && swapon /swapfile 2>/dev/null &&
		echo '/swapfile none swap sw 0 0' >>/etc/fstab || rm -f /swapfile
fi

systemctl daemon-reload
systemctl enable --quiet bycatch caddy bycatch-copy.timer bycatch-copy.path bycatch-watch.timer
systemctl restart caddy bycatch-copy.timer bycatch-copy.path bycatch-watch.timer
if grep -Eq '^github_(id|secret) = ""' /etc/bycatch/service.toml; then
	say "the service waits for github_id and github_secret in /etc/bycatch/service.toml. Then: systemctl restart bycatch"
	systemctl stop bycatch
else
	systemctl restart bycatch
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		curl -fsS --max-time 2 -o /dev/null http://127.0.0.1:7879/healthz 2>/dev/null && break
		sleep 1
	done
	curl -fsS --max-time 2 -o /dev/null http://127.0.0.1:7878/healthz && curl -fsS --max-time 2 -o /dev/null http://127.0.0.1:7879/healthz ||
		fail "the service does not answer: journalctl -u bycatch"
fi

# The watcher has an account of its own, in nobody's inbox. An older program
# cannot make it: there the key comes from an account page.
if [ ! -s /etc/bycatch/watch-key ]; then
	sh "$here/watch-key.sh" || say "the watcher has no key yet"
fi

# Publishing a version must not be enough to reach everybody's agents.
sh "$here/../server-update.sh" --install --approve >/dev/null || fail "updates could not be set up"
say "done. Still empty: $(find /etc/bycatch -maxdepth 1 -type f -empty -printf '%f ' | sed 's/^$/nothing/')"
