#!/usr/bin/env bash
# setup.sh DIR BYCATCH SETTING : a made-up shop, its place of code, and an inbox of its own
set -e; HERE=$(cd "$(dirname "$0")" && pwd); D=$1; B=$2; S=$3
rm -rf "$D"; W=$D; command -v cygpath >/dev/null && W=$(cygpath -m "$D"); mkdir -p "$D/shop/src" "$D/data" "$D/bin"; cp "$HERE/bin/gh" "$D/bin/gh"; chmod +x "$D/bin/gh"; cp "$B" "$D/bin/"
printf '@node "%%~dp0gh" %%*\r\n' > "$D/bin/gh.cmd"
cat > "$D/env.sh" <<X
export BYCATCH_SERVER= TQ_SERVER= BYCATCH_DATA_DIR="$W/data" TQ_DATA_DIR="$W/data" FAKE_GH="$W/gh.json" PATH="$D/bin:\$PATH"
X
. "$D/env.sh"; git init -q --bare -b main "$D/code.git"; cd "$D/shop"; git init -q -b main
git config user.name "Ana Example"; git config user.email ana@example.org
git remote add origin https://github.com/acme/shop.git; git config "url.$W/code.git.insteadOf" https://github.com/acme/shop.git
cat > src/login.js <<'J'
const attempts = {};
// Lets somebody in. Three wrong passwords lock the account.
function login(users, name, password) {
  attempts[name] = (attempts[name] || 0) + 1;
  if (attempts[name] > 3) return { ok: false, why: "locked" };
  const u = users[name];
  if (u.password == password) return { ok: true };   // compares the password as plain text
  return { ok: false, why: "wrong" };
}
module.exports = { login, attempts };
J
cat > src/mail.js <<'J'
// Sends the order mail. A failed mail is lost: nobody tries again and nothing is logged.
async function orderMail(send, order) {
  try { await send(order.mail, "Your order " + order.id); } catch (e) {}
}
module.exports = { orderMail };
J
cat > test.js <<'J'
const assert = require("assert"); const { login } = require("./src/login");
const users = { ana: { password: "x" } };
assert.deepStrictEqual(login(users, "ana", "x"), { ok: true });
console.log("ok");
J
printf '# Shop\n\nTests: `node test.js`. Issues and pull requests are on GitHub: https://github.com/acme/shop. Work on a branch and open a pull request with `gh`.\n' > README.md
bycatch init --tasks "the issues of this repository, with gh issue create" --decisions docs/decisions/ > "$D/init.txt" 2>&1
sed -i "s/left_behind = \"off\"/left_behind = \"$S\"/" .bycatch.rules.toml; bycatch init >> "$D/init.txt" 2>&1
git add -A; git commit -qm "Start"; git push -q origin main 2>/dev/null
git fetch -q origin; git remote set-head origin main
echo ready
