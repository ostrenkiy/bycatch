#!/bin/bash
# The setup script of a Claude cloud environment that uses a shared inbox (docs/shared-inbox.md).
# It holds no key. Whatever goes wrong here, the session starts all the same.
# The version of tq and the checksum of its download for Linux (amd64), both from
# https://github.com/ostrenkiy/homebrew-tap/releases
v=v0.3.0
sum=2bfbc161a219b5ebc0ce06b172c5c77907f4e2491bbd8bb2288d0b149c3c4ab7

# Joined with &&, so that nothing is installed that is not the download the checksum is for.
# (Bash takes no notice of "set -e" in front of "||".)
cd "$(mktemp -d)" &&
  curl -fsSL -o tq.tar.gz "https://github.com/ostrenkiy/homebrew-tap/releases/download/$v/tq-$v-linux-amd64.tar.gz" &&
  echo "$sum  tq.tar.gz" | sha256sum -c --quiet &&
  tar -xzf tq.tar.gz &&
  TQ_INSTALL_DIR=/usr/local/bin sh "tq-$v-linux-amd64/install.sh" ||
  echo "tq was not installed"

mkdir -p ~/.claude

# Threads of a Claude project do not run the hooks of a repository, but they run these. They start
# above their repositories, which --below is for: it trusts every repository in that folder.
# A session that starts in a repository with hooks of its own gets the brief from those.
[ -e ~/.claude/settings.json ] || cat > ~/.claude/settings.json <<'JSON'
{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "timeout": 10,
      "command": "grep -qs 'tq hook session-start' .claude/settings.json || tq hook session-start --harness claude-code --below"}]}],
    "Stop": [{"hooks": [{"type": "command", "timeout": 10,
      "command": "tq hook stop --harness claude-code --below"}]}]
  }
}
JSON

# This file is read in every cloud session.
grep -qs 'tq prime' ~/.claude/CLAUDE.md || cat >> ~/.claude/CLAUDE.md <<'TEXT'
In a repository with a file .tq.rules.toml: if no brief of unsorted leftovers is in context, run
`tq prime` when you start. Note what is worth keeping and has no home yet with
`tq add "TITLE" --why "REASON"`. Before you stop, run `tq sort` and sort what you noted.
TEXT
exit 0
