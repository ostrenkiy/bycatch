#!/bin/sh
# Keeps a Bycatch inbox server up to date by itself (docs/shared-inbox.md). As root, on the server:
#
#   sh server-update.sh --install [--report-to PROJECT]   switch it on: looks every hour
#   sh server-update.sh --install --push                  the same, but a release says when
#   sh server-update.sh --install --approve               a new version waits for somebody's yes;
#                                                         it stays so until --install --no-approve
#   bycatch-update --to VERSION SHA256                    that yes, for exactly this download
#   systemctl start bycatch-update                        look for a new version now
#   bycatch-update --again                                try a version again that failed
#   systemctl disable --now bycatch-update.timer bycatch-update.path   switch it off
#
# The server fetches; nobody gets access to it for this. A new version is checked against its
# published checksum and tried on a copy of the inbox, with nobody connected, before it gets
# near the real one. When it fails there or afterwards, the program and what the old one cannot
# read go back. Nothing that came in meanwhile is deleted: it is set aside, and reported.
# shellcheck disable=SC2015
set -u
umask 077

# These fit the server of the guide. A line in the file $conf changes one: name=value.
service=bycatch                   # the systemd service
user=bycatch                      # whom it runs as
program=/usr/local/bin/bycatch
data=/var/lib/bycatch             # what serve got as --data
url=http://127.0.0.1:7878         # where it listens
state=/var/lib/bycatch-update     # copies, and what this script remembers
copies=3                          # so many are kept
patience=30                       # seconds that the service has for its first answer
settle=10                         # seconds that a new version has to stay up
report_to=                        # a project whose inbox gets a note when an update fails
approve=                          # yes: whoever can publish cannot reach this server with that alone
self=/usr/local/sbin/bycatch-update
units=/etc/systemd/system
key_file=/etc/bycatch/update-key  # what a release needs to say that there is a new version
protocols='=https'
published=https://raw.githubusercontent.com/ostrenkiy/homebrew-tap/main/Formula/bycatch.rb

conf=${BYCATCH_UPDATE_CONF:-/etc/bycatch/update.conf}
# shellcheck disable=SC1090
[ ! -f "$conf" ] || . "$conf"

dropin=$units/$service.service.d/bycatch-update.conf

say() { echo "bycatch-update: $*"; }
fail() {
	say "$*" >&2
	exit 1
}

# as_user [NAME=VALUE...] COMMAND...: without root's rights and without its environment. With
# $instead set the command takes the place of the shell, so that in the background $! is the
# command, and ending it does not leave it to run on without the shell.
as_user() {
	set -- env -i PATH="$PATH" HOME=/nonexistent "$@"
	if [ "$(id -u)" = 0 ]; then
		set -- setpriv --reuid "$user" --regid "$(id -g "$user")" --init-groups --no-new-privs -- "$@"
	fi
	${instead:+exec} "$@"
}

version_of() { as_user "$1" version 2>/dev/null | awk 'NR == 1 { print $2 }'; }

# projects DIR: the projects in a data directory, one in each line. Whatever else the server may
# have put there, such as a link to another place, is none.
projects() {
	find "$1" -mindepth 1 -maxdepth 1 -type d -printf '%f\n' | grep -Ex '[a-z0-9][a-z0-9._-]{0,63}' | sort
}

# phase WORD: what is going on, for the next run if this one is cut off.
phase() {
	if [ -z "$1" ]; then
		rm -f "$state/phase"
	else
		echo "$1 $copy" >"$state/phase.new" && mv "$state/phase.new" "$state/phase"
	fi
}

# ask OPERATION PROJECT ARGS: one request to the server on trial; true when it was answered.
ask() {
	curl -fsS --noproxy '*' --max-time 60 -o /dev/null -H "@$work/header" -H 'Content-Type: application/json' \
		--data "{\"meta\":{\"actor\":\"bycatch-update\",\"kind\":\"agent\",\"session\":\"bycatch-update\"},\"args\":$3}" \
		"$trial_url/v1/$2/$1" 2>>"$work/trial.err"
}

# can_use PROGRAM: starts it on a throwaway copy of the inbox, on a port of its own that nobody
# knows, and has it read and write every project. $unreadable gets those it cannot. False when
# there is one, or when it does not start; then $unreadable is "*".
can_use() {
	unreadable='*'
	rm -rf "$work/data"
	# Of the user, as the real one is.
	cp -a "$data" "$work/data" || return 1
	# Where people sign in there is no key that opens everything, so the program looks by itself.
	if [ -f "$work/data/accounts.db" ]; then
		as_user "$1" serve --try --data "$work/data" >"$work/trial.out" 2>"$work/trial.err" 9>&- && unreadable=
		rm -rf "$work/data"
		[ -z "$unreadable" ]
		return
	fi
	secret=$(od -An -N32 -tx1 /dev/urandom | tr -d ' \n')
	echo "Authorization: Bearer $secret" >"$work/header"
	echo "$secret" >"$work/key" && chown "$user" "$work/key"
	: >"$work/trial.out"
	instead=yes as_user "$1" serve --inbox --addr 127.0.0.1:0 --token-file "$work/key" --data "$work/data" \
		>"$work/trial.out" 2>"$work/trial.err" 9>&- &
	trial=$!
	trial_url=
	for _ in $(seq 60); do
		trial_url=$(sed -n 's/^listening on //p' "$work/trial.out")
		[ -z "$trial_url" ] && kill -0 "$trial" 2>/dev/null || break
		sleep 0.5
	done
	if [ -n "$trial_url" ]; then
		unreadable=
		note="{\"note\":{\"title\":\"A try\",\"at\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\"}}"
		# A project of its own as well, for a server that has none yet.
		ask inbox_add bycatch-update-trial "$note" || unreadable='*'
		for name in $(projects "$work/data"); do
			dir=$work/data/$name
			[ ! -f "$dir/buffer.db" ] || { ask inbox_list "$name" '{}' && ask inbox_add "$name" "$note"; } ||
				unreadable="$unreadable $name"
			# The tasks of the tracker; the second is their name from when Bycatch was called tq.
			[ ! -f "$dir/bycatch.db" ] && [ ! -f "$dir/tq.db" ] || ask ready "$name" '{}' || unreadable="$unreadable $name"
		done
	fi
	kill "$trial" 2>/dev/null
	wait "$trial" 2>/dev/null
	trial=
	rm -rf "$work/data"
	[ -z "$unreadable" ]
}

answers() { curl -fsS --noproxy '*' --max-time 5 -o /dev/null "$url/healthz" 2>/dev/null; }
main_pid() { systemctl show -p MainPID --value "$service"; }

# stays_up: the real service answers, and is still the same process a while later.
stays_up() {
	for _ in $(seq "$patience"); do
		answers && break
		sleep 1
	done
	answers || return 1
	was=$(main_pid)
	sleep "$settle"
	answers && [ "$was" = "$(main_pid)" ]
}

put_program() {
	cp "$1" "$program.new" && chmod 755 "$program.new" && mv "$program.new" "$program"
}

# report TITLE WHY: into the journal, and once into the inbox of $report_to.
report() {
	say "$1. $2" >&2
	# With accounts every inbox is somebody's, and none is for whoever runs the server.
	[ ! -f "$data/accounts.db" ] || return 0
	[ -n "$report_to" ] && [ "$(cat "$state/reported" 2>/dev/null)" != "$1" ] || return 0
	# A folder outside every repository, with the project named by the variable: that is the word of
	# whoever runs the server. A repository would have to be let into the inbox first.
	mkdir -p "$work/note"
	printf '[kinds.task]\nis = "work someone should do"\nhome = "buffer"\n' >"$work/note/.bycatch.rules.toml"
	chmod -R a+rX "$work/note"
	if (cd "$work/note" && as_user BYCATCH_DATA_DIR="$data" BYCATCH_PROJECT="$report_to" "$program" add "$1" --why "$2" --kind task) >"$work/note.out" 2>&1; then
		echo "$1" >"$state/reported"
	else
		say "no note could be made in $report_to: $(head -n 3 "$work/note.out")" >&2
	fi
}

# put_back PROJECT: from the copy into the inbox. The folder of the inbox belongs to $user, who
# could have put a link into it. So everything that changes it runs with the rights of $user,
# and root only reads there.
put_back() {
	as_user rm -rf "$data/.back" && as_user mkdir "$data/.back" &&
		tar -C "$copy/data" -cf - "./$1" | as_user tar -C "$data/.back" -xpf - &&
		diff -rq --no-dereference "$copy/data/$1" "$data/.back/$1" >&2 &&
		as_user rm -rf "${data:?}/$1" && as_user mv -T "$data/.back/$1" "$data/$1" && as_user rmdir "$data/.back" ||
		fail "$1 cannot be put back from $copy: the disk may be full"
}

# remember_now: writes down which keys and accounts there are, before the accounts are taken out, for
# put_back_accounts. The file stays until everything is back. So a run that was cut off is known, and what
# it wrote down counts, whatever the service has made of the empty folder since. If the accounts are still
# or again there, which shows in somebody whom both know, what they say now counts.
remember_now() {
	: >"$copy/now.new"
	if [ -f "$data/accounts.db" ] && [ ! -L "$data/accounts.db" ]; then
		as_user sqlite3 "file:$data/accounts.db?mode=rw" \
			"SELECT 'key ' || id FROM keys; SELECT 'person ' || id FROM accounts WHERE closing_at IS NULL; SELECT 'whole'" \
			>"$copy/now.new" 2>/dev/null || : >"$copy/now.new"
	fi
	if [ -e "$copy/now" ] && ! { [ "$(tail -n 1 "$copy/now.new")" = whole ] &&
		grep '^person ' "$copy/now.new" | grep -qFx -f - "$copy/now"; }; then
		rm -f "$copy/now.new"
		return 0
	fi
	mv "$copy/now.new" "$copy/now" || fail "$copy/now cannot be written"
}

# ids KIND: those that remember_now wrote down, as a list for SQL.
ids() { sed -n "s/^$1 \([0-9A-Za-z_-]*\)\$/'\1'/p" "$copy/now" | paste -sd, -; }

# put_back_accounts: accounts.db of the copy, with what SQLite had not written into it yet. A key that was
# taken back meanwhile and an account that was deleted stay so, and every browser signs in again.
put_back_accounts() {
	set -- ./accounts.db
	[ ! -f "$copy/data/accounts.db-wal" ] || set -- "$@" ./accounts.db-wal
	for file; do
		[ -f "$copy/data/$file" ] && [ ! -L "$copy/data/$file" ] || fail "$copy/data/$file is no file"
	done
	back="$data/.back/accounts.db"
	as_user rm -rf "$data/.back" && as_user mkdir "$data/.back" &&
		tar -C "$copy/data" -cf - "$@" | as_user tar -C "$data/.back" -xpf - &&
		cmp "$copy/data/accounts.db" "$back" >&2 ||
		fail "the accounts cannot be put back. They are in $copy"
	# An empty or a strange list must not take everybody's account away: somebody has to be in both.
	people=$(ids person)
	if [ "$(tail -n 1 "$copy/now")" = whole ] && [ -n "$people" ] &&
		[ "$(as_user sqlite3 "$back" "SELECT count(*) > 0 FROM accounts WHERE id IN ($people)")" = 1 ]; then
		keys="DELETE FROM keys WHERE id NOT IN ($(ids key));"
		# The server ends a deletion that was begun when it starts, and the notes go as well.
		gone="UPDATE accounts SET closing_at = unixepoch() WHERE closing_at IS NULL AND id NOT IN ($people);"
	elif [ "$(as_user sqlite3 "$back" 'SELECT count(*) FROM accounts')" = 0 ]; then
		keys='' gone=''
	else
		say "Look at once: it could not be read which keys and accounts there were. So every key was taken back, and all have to connect their computers again. An account that was deleted since the update began is there again" >&2
		keys='DELETE FROM keys;' gone=''
	fi
	echo "BEGIN; DELETE FROM browsers; DELETE FROM codes; $keys $gone COMMIT;" >"$work/sql"
	as_user sqlite3 -bail "$back" <"$work/sql" >&2 ||
		fail "the accounts of the copy cannot be changed, so the service stays stopped. They are in $copy"
	# What SQLite left beside it goes along, and the file itself comes last.
	for file in accounts.db-wal accounts.db; do
		[ ! -f "$data/.back/$file" ] || as_user mv "$data/.back/$file" "$data/$file" || fail "the accounts cannot be put back. They are in $copy"
	done
	as_user rm -rf "$data/.back"
	as_user touch "$data/.copy-asked" # the copies outside have to know it too
	rm -f "$copy/now"
}

# go_back WHY: the old program again, and from the copy only those projects it cannot read any
# more. What stood in their place is set aside, because notes may have come in since the copy.
go_back() {
	failed=$(version_of "$copy/new")
	old=$(version_of "$copy/bycatch")
	aside=
	systemctl stop "$service" 9>&- || fail "$service does not stop. Nothing was put back; the copy is in $copy"
	put_program "$copy/bycatch" || fail "the old program cannot be put back. It is $copy/bycatch"
	can_use "$program"
	# Accounts and spaces belong together, so they go back together. accounts.db goes first and comes
	# last. Where it is missing, or $copy/now is there, an earlier run was cut off in between.
	if [ -f "$copy/data/accounts.db" ] && { [ -n "$unreadable" ] || [ ! -f "$data/accounts.db" ] || [ -e "$copy/now" ]; }; then
		aside=$copy-$(date -u +%H%M%S).set-aside
		mkdir -p "$aside" && cp -a "$data/." "$aside/" || fail "the data cannot be set aside: the disk may be full"
		remember_now
		as_user rm -f "$data/accounts.db" "$data/accounts.db-wal" "$data/accounts.db-shm" &&
			as_user find "$data" -mindepth 1 -delete || fail "the data cannot be taken out"
		for name in $(projects "$copy/data"); do put_back "$name"; done
		put_back_accounts
		unreadable=
	fi
	for name in $(projects "$data"); do
		case " $unreadable " in
		*' * '* | *" $name "*) ;;
		*) continue ;;
		esac
		# Of this run alone: one that was cut off may have set something aside already.
		aside=${aside:-$copy-$(date -u +%H%M%S).set-aside}
		mkdir -p "$aside" && cp -a "$data/$name" "$aside/$name" ||
			fail "$name cannot be set aside: the disk may be full"
		if [ -d "$copy/data/$name" ]; then
			put_back "$name"
		else
			as_user rm -rf "${data:?}/$name" || fail "$name cannot be taken out"
		fi
	done
	# One that an earlier run had taken out before it was cut off.
	for name in $(projects "$copy/data"); do
		[ -d "$data/$name" ] || put_back "$name"
	done
	[ -z "$failed" ] || echo "$failed" >"$state/skip"
	systemctl start "$service" 9>&-
	why="$1 The server runs $old again and skips $failed; the next version is tried by itself."
	[ -z "$aside" ] || why="$why Look for notes that came in after the copy: $old could not read what $failed had written, so the copy from before the update was put back. What was there is on the server in $copy-*.set-aside."
	if stays_up; then
		phase ''
		report "The Bycatch server took back the update to $failed" "$why"
	else
		report "The Bycatch server does not run after it took back the update to $failed" "$why"
	fi
}

finish() {
	phase ''
	rm -f "$state/skip" "$state/reported"
	say "updated from $(version_of "$copy/bycatch") to $(version_of "$program"); the copy from before is in $copy"
	# This script goes along with the program, or a mistake in it would stay for good.
	if [ -f "$copy/server-update.sh" ] && [ -f "$self" ] && sh -n "$copy/server-update.sh"; then
		cp "$copy/server-update.sh" "$self.new" && chmod 755 "$self.new" && mv "$self.new" "$self"
	fi
	# The names begin with the time, so the oldest come first. What was set aside stays.
	find "$state/copies" -mindepth 1 -maxdepth 1 -type d ! -name '*.set-aside' | sort | head -n "-$copies" |
		while read -r old; do rm -rf "$old"; done
}

# An update that was cut off, by a restart of the machine for example.
recover() {
	read -r was copy <"$state/phase"
	say "the last update was cut off; looking after it"
	if [ "$was" = switching ]; then
		systemctl start "$service" 9>&-
		if [ "$(version_of "$program")" = "$(version_of "$copy/new")" ] && stays_up; then
			finish
		else
			go_back "The update was cut off, and the new version did not run afterwards."
		fi
	else
		# The real inbox and the program were not touched yet.
		rm -rf "$copy"
		systemctl start "$service" 9>&-
		phase ''
	fi
}

clean_up() {
	code=$?
	trap - EXIT
	[ -z "$trial" ] || kill "$trial" 2>/dev/null
	# However this ends, the server is not left standing still.
	# Only without its accounts: it would begin with none.
	[ ! -f "$state/phase" ] || [ -e "$copy/now" ] || systemctl start "$service" 9>&-
	rm -rf "$work"
	exit "$code"
}

# let_a_release_push: makes the key for POST /update and has the server take it.
let_a_release_push() {
	if [ ! -s "$key_file" ]; then
		od -An -N32 -tx1 /dev/urandom | tr -d ' \n' >"$key_file.new" && mv "$key_file.new" "$key_file" || fail "no key could be made"
	fi
	chown "root:$(id -g "$user")" "$key_file" && chmod 640 "$key_file" || fail "$user cannot read $key_file"
	mkdir -p "$(dirname "$dropin")"
	# A variable and no flag: a Bycatch that does not know it starts all the same.
	printf '[Service]\nEnvironment=BYCATCH_SERVE_UPDATE_KEY_FILE=%s\n' "$key_file" >"$dropin"
	chmod 755 "$(dirname "$dropin")" && chmod 644 "$dropin"
	systemctl daemon-reload && systemctl restart "$service" && systemctl enable --now bycatch-update.path ||
		fail "the server could not be told about the key"
	for _ in $(seq "$patience"); do
		answers && break
		sleep 1
	done
	echo "Authorization: Bearer $(cat "$key_file")" |
		curl -fsS --noproxy '*' --max-time 10 -o /dev/null -H @- "$url/update" 2>/dev/null ||
		fail "$(version_of "$program") does not take a push yet. Install a newer bycatch by hand once"
	say "on. A release says when, by POST /update with the key in $key_file. That key can do nothing else"
}

install_it() {
	push=''
	while [ $# -gt 0 ]; do
		case $1 in
		--report-to) [ $# -gt 1 ] || fail "--report-to needs the name of a project"
			echo "$2" | grep -Eqx '[a-z0-9][a-z0-9._-]{0,63}' || fail "$2 is no name of a project. It is in the project's .bycatch.toml"
			report_to=$2
			shift ;;
		--push) push=yes ;;
		--approve) approve=yes ;;
		--no-approve) approve='' ;;
		*) fail "unknown: $1" ;;
		esac
		shift
	done
	[ -z "$push" ] || [ -z "$approve" ] || fail "a new version waits for a yes here, and --push would install it. To give that up, add --no-approve before --push"
	[ "$(id -u)" = 0 ] || fail "run it as root"
	for need in curl setpriv flock awk systemctl; do
		command -v "$need" >/dev/null || fail "$need is not on this machine"
	done
	[ -x "$program" ] || fail "there is no $program"
	systemctl cat "$service" >/dev/null 2>&1 || fail "there is no service $service. Set the server up first"
	[ "$(readlink -f "$0")" = "$self" ] || { cp "$0" "$self.new" && chmod 755 "$self.new" && mv "$self.new" "$self"; } || exit 1
	mkdir -p "$(dirname "$conf")"
	{
		grep -v -e '^report_to=' -e '^approve=' "$conf" 2>/dev/null
		echo "report_to=$report_to"
		echo "approve=$approve"
	} >"$conf.new" && mv "$conf.new" "$conf" || fail "$conf cannot be written"
	quiet=$push$approve # nothing is looked for every hour
	cat >"$units/bycatch-update.service" <<-UNIT
		[Unit]
		Description=Update the bycatch inbox server
		After=network-online.target $service.service
		Wants=network-online.target

		[Service]
		Type=oneshot
		ExecStart=$self
		TimeoutStartSec=30min
		ProtectHome=yes
		PrivateTmp=yes
	UNIT
	cat >"$units/bycatch-update.timer" <<-UNIT
		[Unit]
		Description=Look for a new version of the bycatch inbox server

		[Timer]
		OnBootSec=2min
		${quiet:+#}OnCalendar=hourly
		${quiet:+#}RandomizedDelaySec=15min

		[Install]
		WantedBy=timers.target
	UNIT
	# The server only changes a file. It has no right to install anything, and this unit has.
	cat >"$units/bycatch-update.path" <<-UNIT
		[Unit]
		Description=Update the bycatch inbox server when a release asks for it

		[Path]
		PathModified=$data/update-asked

		[Install]
		WantedBy=paths.target
	UNIT
	chmod 644 "$units/bycatch-update.service" "$units/bycatch-update.timer" "$units/bycatch-update.path"
	systemctl daemon-reload && systemctl enable --now bycatch-update.timer && systemctl restart bycatch-update.timer ||
		fail "the timer was not switched on"
	if [ -n "$push" ]; then
		let_a_release_push
	else
		systemctl disable --now bycatch-update.path 2>/dev/null
		rm -f "$dropin"
		systemctl daemon-reload
		if [ -n "$approve" ]; then
			say "on. Nothing is installed before somebody says so: bycatch-update --to VERSION SHA256"
		else
			say "on. It looks for a new version every hour"
		fi
	fi
	say "journalctl -u bycatch-update shows what it did"
	[ -n "$report_to" ] || say "a failed update shows only there. To get a note in an inbox: bycatch-update --install --report-to PROJECT"
	exit 0
}

approved=
case ${1-} in
--install) shift; install_it "$@" ;;
--again) rm -f "$state/skip" ;;
--to)
	[ $# = 3 ] && echo "$2" | grep -Eqx 'v[0-9]+\.[0-9]+\.[0-9]+' && echo "$3" | grep -Eqx '[0-9a-f]{64}' ||
		fail "it is: bycatch-update --to VERSION SHA256, such as --to v1.2.3 and the checksum of the download for this machine"
	approved="$2 $3" ;;
'') ;;
*) fail "unknown: $1. The top of this file says how it is used" ;;
esac

mkdir -p "$state/copies" || exit 1
chmod 711 "$state" # the program on trial runs as $user, below this folder
exec 9>"$state/lock"
flock -n 9 || fail "an update is running already"
trial='' copy=''
# Left by a run that was killed; no other runs now.
rm -rf "$state"/work.*
work=$(mktemp -d "$state/work.XXXXXX") || exit 1
chmod 711 "$work"
trap clean_up EXIT
trap 'exit 1' INT TERM HUP

[ ! -f "$state/phase" ] || recover

[ -x "$program" ] || fail "there is no $program"
[ -d "$data" ] || fail "there is no $data"
have=$(version_of "$program")
case $(uname -m) in
x86_64) arch=amd64 ;;
aarch64) arch=arm64 ;;
*) fail "there is no download for $(uname -m)" ;;
esac

# The entry that Homebrew installs from: the version, and for each download its address and
# its checksum. So a server and a computer never see different versions.
curl -fsSL --proto "$protocols" --retry 3 --max-time 60 -o "$work/published" "$published" ||
	fail "the published version could not be read. It is tried again"
# shellcheck disable=SC2046
set -- $(awk -v name="-linux-$arch.tar.gz\"" '
	$1 == "version" { v = $2 }
	$1 == "url" { mine = index($2, name); if (mine) u = $2 }
	$1 == "sha256" && mine { s = $2 }
	END { gsub(/"/, "", v); gsub(/"/, "", u); gsub(/"/, "", s); print v, u, s }' "$work/published")
[ $# = 3 ] && echo "$1" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+' && echo "$3" | grep -Eqx '[0-9a-f]{64}' ||
	fail "$published does not name a version, a download and a checksum"
new=v$1 from=$2 sum=$3

[ -z "$approved" ] || [ "$approved" = "$new $sum" ] ||
	fail "$approved is not the published one, which is $new $sum. Nothing was changed"
[ "$new" != "$have" ] || { say "$have is the newest"; exit 0; }
if ! echo "$have" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+'; then
	report "The Bycatch server cannot update itself" "It runs \"$have\", which is no published version, so nothing says whether $new is newer. Install a published one by hand once."
	exit 1
fi
[ "$(printf '%s\n' "$new" "$have" | sort -V | tail -n 1)" = "$new" ] || { say "$have is newer than the published $new"; exit 0; }
[ "$(cat "$state/skip" 2>/dev/null)" != "$new" ] || { say "$new failed here before. Try it again with: bycatch-update --again"; exit 0; }
[ -z "$approve" ] || [ -n "$approved" ] || {
	say "$new is published and waits. To install it: bycatch-update --to $new $sum"
	exit 0
}
[ ! -f "$data/accounts.db" ] || command -v sqlite3 >/dev/null || fail "sqlite3 is not on this machine. Going back would need it for the accounts"
systemctl is-active --quiet "$service" || fail "$service does not run, so an update could not be judged. Start it first"

curl -fsSL --proto "$protocols" --retry 3 --max-time 600 -o "$work/bycatch.tar.gz" "$from" ||
	fail "$new could not be downloaded. It is tried again"
if ! echo "$sum  $work/bycatch.tar.gz" | sha256sum -c --status; then
	report "The Bycatch server refused the download of $new" "It does not have the published checksum, so nothing of it was used. It is tried again every hour."
	exit 1
fi

# Room for the copy, the throwaway copy that is tried on, and the programs.
need=$(($(du -sk "$data" | cut -f1) * 2 + 100000))
[ "$(df -Pk "$state" | awk 'NR == 2 { print $4 }')" -gt "$need" ] || {
	report "The Bycatch server has no room to update itself" "$new needs $((need / 1000)) MB free on the disk with $state."
	exit 1
}

copy="$state/copies/$(date -u +%Y%m%dT%H%M%SZ)-$have"
phase copying
mkdir "$copy" || exit 1
top="bycatch-$new-linux-$arch"
tar -xzf "$work/bycatch.tar.gz" -C "$work" --no-same-owner "$top/bycatch" || fail "$new has no program in it"
tar -xzf "$work/bycatch.tar.gz" -C "$work" --no-same-owner "$top/server-update.sh" 2>/dev/null &&
	cp "$work/$top/server-update.sh" "$copy/server-update.sh"
mv "$work/$top/bycatch" "$copy/new" && cp "$program" "$copy/bycatch" || fail "the copy could not be made"
# The user has to start both, and not to look around.
chmod 711 "$state/copies" "$copy" && chmod 755 "$copy/new" "$copy/bycatch"

# From here on nobody can change the inbox: a note that is made now waits on its computer.
say "updating from $have to $new"
systemctl stop "$service" 9>&- || fail "$service does not stop"
cp -a "$data" "$copy/data" || fail "the copy could not be made"
if [ "$(version_of "$copy/new")" != "$new" ] || ! can_use "$copy/new"; then
	said=$(tail -n 3 "$work/trial.err" 2>/dev/null | cut -c 1-300)
	systemctl start "$service" 9>&-
	echo "$new" >"$state/skip"
	rm -rf "$copy"
	phase ''
	report "The Bycatch server did not take the update to $new" "It failed on a copy of the inbox${unreadable:+ (projects: $unreadable)}, so $have went on and nothing was changed. $new is skipped; the next version is tried by itself. It said: ${said:-nothing}"
	exit 1
fi
phase switching
put_program "$copy/new" && systemctl start "$service" 9>&-
if stays_up; then
	finish
else
	go_back "The new version read a copy of the inbox, but did not stay up as the service."
	exit 1
fi
