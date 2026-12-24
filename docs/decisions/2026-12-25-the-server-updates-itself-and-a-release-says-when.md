# The server updates itself, and a release says when

2026-12-25 · Owner: ostrenkiy

ostrenkiy decided on 2026-12-24 that the inbox server installs new versions without a login, that it copies the
inbox and goes back when a version fails, and that a release pushes the update to their server. Others get
the same update with a timer (issue 102).

Chosen by Claude while building it, not yet confirmed:

- **The push is a request to tq's own https address, and no login over SSH.** GitHub's machines have changing
  addresses, so SSH would have to be open to everybody. A key for `/update` can only ask.
- **The server program only changes a file.** It runs without rights to install anything, and systemd starts
  the update, which has them.
- **The version and the checksum come from the Homebrew entry,** not from GitHub's list of releases. It is what
  computers install from, and it counts test versions too. The checksum guards against a broken or swapped
  download, not against somebody who can publish.
- **A new version is tried on a copy first.** Every failure found there costs nothing, because the real inbox
  was not touched and nobody was connected.
- **Going back keeps what the old version can read,** project by project. Only where it cannot, the copy goes
  back, and the newer file is set aside and reported. Notes in it are not moved over by themselves.
- **The timer looks every hour,** not every day. It costs one small request, and computers that update soon after
  a release meet an older server for a shorter time.
- **It is a shell script beside tq and no command in it.** A tq that does not start could not take itself back.
- **The script replaces itself** with the one of the version it installed. Otherwise a mistake in it would stay
  until somebody logs in.
