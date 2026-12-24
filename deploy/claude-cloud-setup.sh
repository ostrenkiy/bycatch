#!/bin/bash
# The setup script of a Claude cloud environment that uses a shared inbox (docs/shared-inbox.md).
# It holds no key. Whatever goes wrong here, the session starts all the same.
v=vX.Y.Z # the version of tq: https://github.com/ostrenkiy/homebrew-tap/releases

(
  set -e
  cd "$(mktemp -d)"
  curl -fsSL "https://github.com/ostrenkiy/homebrew-tap/releases/download/$v/tq-$v-linux-amd64.tar.gz" | tar -xz
  TQ_INSTALL_DIR=/usr/local/bin sh tq-*/install.sh
) || echo "tq was not installed"

mkdir -p ~/.claude

# Threads of a Claude project do not run the hooks of a repository. Whether they run these, which
# are there before the session starts, is being tried: ~/tq-hooks.log says so.
[ -e ~/.claude/settings.json ] || cat > ~/.claude/settings.json <<'JSON'
{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "timeout": 10,
      "command": "echo start >> ~/tq-hooks.log; tq hook session-start --harness claude-code"}]}],
    "Stop": [{"hooks": [{"type": "command", "timeout": 10,
      "command": "echo stop >> ~/tq-hooks.log; tq hook stop --harness claude-code"}]}]
  }
}
JSON

# This file is read in every cloud session, so it does the job where hooks do not run.
grep -qs 'tq prime' ~/.claude/CLAUDE.md || cat >> ~/.claude/CLAUDE.md <<'TEXT'
In a repository with a file .tq.rules.toml: if no brief of unsorted leftovers is in context, run
`tq prime` when you start. Note what is worth keeping and has no home yet with
`tq add "TITLE" --why "REASON"`. Before you stop, run `tq sort` and sort what you noted.
TEXT
exit 0
