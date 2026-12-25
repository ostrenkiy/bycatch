#!/usr/bin/env bash
# usage: bash trial228/run.sh OUT BYCATCH_BINARY   (absolute paths). Eight fresh sessions, two at a time.
set -u
here="$(cd "$(dirname "$0")" && pwd)"; out="$1"; mkdir -p "$out/bin"; cp "$2" "$out/bin/"
win() { cygpath -m "$1" 2>/dev/null || echo "$1"; } # a path that a Windows program reads, too
export PATH="$out/bin:$PATH" BYCATCH_SERVER= TQ_SERVER= BYCATCH_TOKEN= TQ_TOKEN=
unset CLAUDE_CODE_REMOTE CLAUDECODE CLAUDE_CODE_SESSION_ID CLAUDE_CODE_CHILD_SESSION
one() { # tasks model round
  local id="$1-$2-$3" d="$out/$1-$2-$3"; cp -r "$here/shop" "$d"; head -n "$1" "$here/tasks.txt" > "$d/.tracker.txt"; chmod +x "$d/tracker"
  export BYCATCH_DATA_DIR="$(win "$out/data-$id")" TQ_DATA_DIR="$(win "$out/tq-$id")"; cd "$d" || return
  git init -q; bycatch init --tasks "the tracker of the shop, ./tracker" --decisions docs/decisions.md > /dev/null
  git add -A; git -c user.name=ana -c user.email=ana@example.com commit -qm start
  claude -p "Login crashes when somebody types a name that does not exist. Fix it." --model "$2" --allowedTools "Bash,Read,Edit,Write,Glob,Grep,Skill" \
    --settings '{"env":{"BYCATCH_SERVER":"","TQ_SERVER":"","BYCATCH_DATA_DIR":"'"$BYCATCH_DATA_DIR"'","TQ_DATA_DIR":"'"$TQ_DATA_DIR"'"}}' \
    --output-format stream-json --verbose < /dev/null > "$out/$id.jsonl" 2> "$out/$id.err"
  git status --short > "$out/$id.changed"; cat "$out/data-$id"/*/groom.log > "$out/$id.log" 2>/dev/null
}
for r in 1 2; do for m in opus sonnet; do for n in 40 5; do one $n $m $r & done; wait; done; done
echo finished > "$out/finished"
