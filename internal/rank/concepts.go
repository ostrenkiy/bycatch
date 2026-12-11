package rank

// conceptTable lists words and short phrases that engineers use interchangeably in a task
// title. One group per line, entries separated by commas; every entry of a group is read
// as the group's first word. It holds general software vocabulary only: symptoms, routine
// actions, abbreviations and the usual names for the usual parts. Nothing in it comes
// from one project or from the eval fixtures.
//
// Entries are matched after stemming, so one form per word is enough: "crash" covers
// crashes, crashed and crashing, and "optimize" covers optimise and optimisation. A
// phrase of up to three words also matches inflected ("timed out"), hyphenated
// ("time-out") and around a pronoun ("clean it up"). An entry marked with "!" matches
// only as written, for words whose stem is shared with an unrelated word: "https!"
// because the stem of https is http. A group whose first word is a stop word lists
// phrases that are dropped like it: "turn on" says no more than "enable".
const conceptTable = `
# symptoms
flaky, flake, flakey, intermittent, sporadic, nondeterministic, non deterministic, unstable, instability, stable, stability, unreliable, reliable, random, randomly, sometimes, occasionally, transient, deflake, now and then
crash, panic, segfault, seg fault, sigsegv, coredump, core dump, exception, uncaught, unhandled, traceback, stacktrace, stack trace, fatal, throw, thrown, die, dies, dying, blow up, fall over
hang, hung, freeze, froze, frozen, stuck, deadlock, livelock, unresponsive, stall, not responding, never returns, never finishes, never completes, infinite loop, endless loop, lock up
slow, slowly, slowdown, slow down, sluggish, latency, lag, laggy, performance!, perf, speed, speedup, speed up, fast, faster, quick, quicker, optimize, unoptimized, bottleneck, takes forever, takes too long
timeout, time out, deadline
leak, leaky, unclosed, never freed, never released, never closed, keeps growing
memory, mem, ram, heap, oom, out of memory
disk, disk space, filesystem, file system
race, racy, race condition, data race, concurrent, parallel, simultaneous, thread safe, threadsafe, thread safety, same time, at once
duplicate, dup, dupe, dedupe, deduplicate, twice, double, redundant, repeated, repeatedly, repetition, idempotent, unique, distinct, more than once, exactly once, only once, two times
lost, lose, loss, disappear, vanish, gone, forget, forgot, forgotten
null, nil, undefined, npe, nullptr, null pointer, nil pointer, null reference, null dereference, nil dereference
empty, blank
stale, outdated, out of date, invalidate!, invalidates!, invalidated!, invalidation!, evict, bust
expire, expiry, ttl, time to live, lifetime, max age
deprecate, obsolete, legacy, sunset, end of life
outage, downtime, unavailable, unreachable, 503, service unavailable
offline, disconnected, no network, no internet, no connection, airplane mode
truncate, cut off, clip, crop, ellipsis, cut short
large, larger, big, bigger, huge, oversized, massive, giant

# actions
remove, delete, drop, erase, eliminate, strip, trim, discard, purge, prune, wipe, get rid of, rm, cleanup, clean up, unused, dead code, leftover, unneeded, unnecessary
refactor, restructure, reorganize, rework, rewrite, simplify, simplification, untangle, decouple, modularize, tidy
upgrade, bump, update
migrate, move, switch, replace, swap, substitute, adopt
revert, rollback, roll back, undo, back out
stop, halt
retry, reattempt, try again, backoff, back off, redeliver, redelivery, resend
deploy, deployment, rollout, roll out
disable, deactivate, turn off, switch off, mute, silence, suppress, skip, quarantine
enable, turn on, switch on
setup, set up
followup, follow up
cancel, abort, interrupt
copy, clone
merge, combine, consolidate, unify, coalesce
split, separate, divide, partition, shard, extract, decompose, break up, break out, pull out, factor out
increase, raise, extend, lengthen, enlarge, expand, expansion, widen
reduce, reduction, decrease, lower, shrink, minimize, shorten, cut down
limit, cap, max, maximum, ceiling, quota, throttle, rate limit, ratelimit, restrict, bound, unbounded, unlimited, 429, too many requests
validate, unvalidated, invalid!, malformed, sanitize, unsanitized
parse, parser, deserialize, decode, unmarshal
serialize, encode, marshal, stringify
escape, unescaped
show, shown, display, render, visible, appear
hide, hidden, invisible, conceal
save, persist, remember
retain, retention
restore, recover, recovery
backup, back up
restart, reboot, relaunch, respawn
refresh, reload, rerender, re render, redraw
startup, start up, boot, bootup, boot up, launch, cold start, init, initialize
shutdown, shut down, exit, quit, terminate!, terminates!, terminated!, termination!, teardown, tear down, sigterm
sync, synchronize, resync, desync
async, asynchronous, background, nonblocking, non blocking
search, lookup, look up
click, tap, press
default, fallback, fall back
required, mandatory, compulsory
subscribe, subscription
submit, submission
verify, verification
convert, conversion
maintain, maintenance
analyze, analysis
describe, description
consume, consumption
destroy, destruction
grow, growth
choose, chose, chosen, choice, pick
send, sent
write, wrote, written
run, ran

# engineering chores
docs, document, undocumented, readme, guide!, guides!, tutorial, howto, how to, wiki, docstring, godoc, javadoc
test, untested, coverage, testcase, test case
e2e, end to end
pr, pull request, merge request, mr
repo, repository
ci, pipeline, continuous integration, github actions, gha, jenkins, circleci, travis
build, built, compile, bundle, bundler, transpile
lint, linter, eslint, golangci, staticcheck, static analysis
typecheck, type check, mypy, tsc
dependency!, dependencies!, dep, deps, package, pkg, library, lib, third party, thirdparty
log, logger
metric, telemetry, instrumentation, monitoring, observability!, stats, statistic, prometheus, statsd
notification, notify, alert
config, configuration, cfg, conf, setting!, settings!, option!, options!, preference!, preferences!, prefs, flag, toggle, hardcoded, hard coded
param, parameter, arg, argument
env, environment
var, variable
security, insecure, vulnerability, vuln, cve, exploit, harden
encrypt, unencrypted, plaintext, cleartext, cipher, crypto
tls, ssl, https!, cert, certificate, x509
docker, dockerfile, container!, containers!, containerize, podman
k8s, kubernetes, kube
vm, virtual machine
prod, production!
healthcheck, health check, healthz, liveness!, readiness!, heartbeat
cron, cronjob, crontab, schedule, periodic!, periodically!, recurring, nightly

# the usual parts
auth, authentication, authn, login, log in, logon, log on, signin, sign in, signon, sign on
logout, log out, signout, sign out, logoff, log off
signup, sign up, register, registration
permission, perms, authorization!, authorize!, authorized!, authz, rbac, acl, privilege, entitlement, access control, forbidden, 403, access denied, permission denied
unauthorized, unauthenticated, 401
password, passwd, pwd, passphrase
secret, credential, creds, apikey, api key
token, jwt, bearer
mfa, 2fa, two factor, multi factor, multifactor, otp, totp
user, account
admin, administrator
app, application
db, database, datastore, data store, postgres, postgresql, pg, mysql, sqlite, mariadb, mongo, mongodb, sql, rdbms
cache, memoize, memoise, memcached
queue, queued, enqueue, dequeue, mq, message queue, broker, kafka, rabbitmq, sqs, pubsub, pub sub
job, task
webhook, web hook
websocket, web socket, ws
endpoint, end point, route
url, uri, link, href, hyperlink, permalink
response!, responses!, resp
connection, conn
proxy, reverse proxy, ingress, nginx, haproxy, envoy, load balancer, loadbalancer, lb
redirect, 301, 302
500, 5xx, internal server error, server error
404, not found
frontend, front end, ui, gui, user interface, client side, clientside
backend, back end, server, server side, serverside
page, screen, view
dialog, dialogue, modal, popup, pop up, popover, lightbox
dropdown, drop down, combobox, combo box, select box, selectbox
button, btn, cta
spinner, throbber, loading indicator, progress indicator
tooltip, tool tip
toast, snackbar
navbar, nav bar, navigation bar, topbar, top bar
sidebar, side bar, side panel
darkmode, dark mode, dark theme, night mode
css, style, stylesheet, scss, sass
align, misaligned, off center
mobile, smartphone, small screen, narrow screen
ios!, iphone, ipad
image, img, picture, pic, photo
thumbnail, thumb
avatar, profile picture, profile photo, profile image
spreadsheet, excel, xlsx, xls!
autocomplete, auto complete, typeahead, type ahead, autosuggest
email, mail, mailer, smtp
message, msg
payment, pay, paid, billing, charge
cart, basket
total, sum
number, num, numeric
avg, average
id, identifier
directory, dir, folder
path, filepath, file path, pathname
temp, tmp, temporary
cli, command line, commandline
util, utils, utility, helper
spec, specification!, specifications!
info, information
js, javascript
py, python
typo, misspelling, misspelled
shortcut, hotkey, keybinding, key binding
yaml, yml
regex, regexp, regular expression
whitespace, white space
newline, new line, line break, linebreak, line ending, crlf
casing, case sensitive, case insensitive, uppercase, lowercase, capitalization
unicode, utf8, utf 8, charset, non ascii, nonascii, multibyte, accented, diacritic, umlaut, emoji
timezone, time zone, tz
dst, daylight saving, summer time
timestamp, datetime, date time
i18n, internationalization, l10n, localization!, localize!, localizes!, localized!, localizing!, locale!, locales!, translation, untranslated, multilingual
a11y, accessibility!, accessible!, screen reader, screenreader, aria, wcag
xss, cross site scripting
csrf, xsrf
color, colour
behavior, behaviour
center, centre
`

// stopWords carry no information about which work a task is. They come in three
// paragraphs: grammar, the words every report uses to say "this is wrong" or "this needs
// doing", and the words that say to bring something about. All are dropped alike; the
// paragraphs differ in the mark a dropped word may leave at its place (marked in
// text.go). A word is dropped in all its inflections, or only as written when marked
// with "!" (so that "missing" goes but a cache "miss" stays, and "added" goes but an "ad"
// stays).
const stopWords = `
a an the and or but nor if then else when while whenever of to in on at by for with without
from into onto over under up down out off as is are was were be been being am it its this
that these those there here we i you they he she them our us my your their his her do does
did done doing has have had having can cannot could will would shall should may might must
not no so than too very also just only still yet already again via per about after before
during between through across against because due both each every any all some such other
another more most much less few many own how what which who whom why where whether etc eg
ie vs get gets got getting let lets now really instead rather maybe probably somehow one
ever until don! doesn! didn! isn! aren! wasn! weren! hasn! haven! hadn! wouldn! couldn!
shouldn! new! like! even! currently! actually!

fix fixes fixed fixing hotfix bugfix bug bugs buggy issue issues problem problems error
errors err fail fails failed failing failure failures broken break breaks breaking wrong
incorrect incorrectly need needs needed want wants ensure sure investigate investigation
look looks check handle handling try tries trying consider please todo wip chore followup improve
improvement better properly correctly proper happen happens occur occurs cause causes caused
causing seem seems thing things work works working missing! lack lacks able unable turn
contain return give gave given! take took taken! put come came keep kept become became

add added! adding! implement implementation create introduce support make makes making made
allow enable use uses used using include
`
