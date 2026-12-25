#!/bin/bash
# The setup script of a Claude cloud environment that uses a shared inbox (docs/shared-inbox.md).
# It holds no key. Whatever goes wrong here, the session starts all the same.
# The version of Bycatch and the checksum of its download for Linux (amd64), both from
# https://github.com/ostrenkiy/homebrew-tap/releases
v=v0.5.1
sum=5fef5b76522339be415bf38ddd0c70fdd17f8f10b303084c86decc1bc1c29a68

# Your repositories that may use the inbox, separated by blanks, each with its project, as .bycatch.toml
# names it: github.com/you/site=site-300e. What is cloned from anywhere else gets nothing from it.
# (=PROJECT needs a version after v0.5.1. Without it a repository may use any project that the key opens.)
trust=""

# Joined with &&, so that nothing is installed that is not the download the checksum is for.
# (Bash takes no notice of "set -e" in front of "||".)
cd "$(mktemp -d)" &&
  curl -fsSL -o bycatch.tar.gz "https://github.com/ostrenkiy/homebrew-tap/releases/download/$v/bycatch-$v-linux-amd64.tar.gz" &&
  echo "$sum  bycatch.tar.gz" | sha256sum -c --quiet &&
  tar -xzf bycatch.tar.gz &&
  BYCATCH_INSTALL_DIR=/usr/local/bin sh "bycatch-$v-linux-amd64/install.sh" ||
  echo "bycatch was not installed"

set -f # so that the * of an address stays one
[ -n "$trust" ] || echo "no repository is named in trust, so none may use the inbox"
for address in $trust; do bycatch setup --trust "$address"; done
set +f

mkdir -p ~/.claude

# Threads of a Claude project do not run the hooks of a repository, but they run these. They start
# above their repositories, which --below is for: it looks at those in that folder.
# A session that starts in a repository with hooks of its own gets the brief from those.
[ -e ~/.claude/settings.json ] || cat > ~/.claude/settings.json <<'JSON'
{
  "hooks": {
    "SessionStart": [{"hooks": [{"type": "command", "timeout": 10,
      "command": "grep -qs 'bycatch hook session-start' .claude/settings.json || bycatch hook session-start --harness claude-code --below"}]}],
    "Stop": [{"hooks": [{"type": "command", "timeout": 10,
      "command": "bycatch hook stop --harness claude-code --below"}]}]
  }
}
JSON

# This file is read in every cloud session.
grep -qs 'bycatch prime' ~/.claude/CLAUDE.md || cat >> ~/.claude/CLAUDE.md <<'TEXT'
In a repository with a file .bycatch.rules.toml: if no brief of unsorted leftovers is in context, run
`bycatch prime` when you start. Note what is worth keeping and has no home yet with
`bycatch add "TITLE" --why "REASON"`. Before you stop, run `bycatch sort` and sort what you noted.
TEXT
exit 0
