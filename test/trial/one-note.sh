#!/bin/bash
# Ten notes and twelve tasks, each task for a fresh agent: is the one note shown that fits, and what
# does the agent make of it?   bash test/trial/one-note.sh BYCATCH-PROGRAM claude|codex OUT-FOLDER
# It costs twelve short sessions of your plan, and works in OUT-FOLDER alone. ONLY="fit2 near1" plays those tasks only.
set -u
bc=$1; who=$2; out=$3; mkdir -p "$out"; out=$(cd "$out" && pwd)
export BYCATCH_SERVER= TQ_SERVER=
unset BYCATCH_PROJECT TQ_PROJECT BYCATCH_TOKEN TQ_TOKEN
base="$out/base"; mkdir -p "$base/shop" "$base/web" "$base/docs"; cd "$base"; git init -q . ; git config user.email t@example.com; git config user.name t
cat > shop/prices.py <<'P'
RATES = {"DE": 0.19, "FR": 0.20}

def gross(net, country):
    """Price with tax, in euros."""
    return round(net * (1 + RATES[country]), 2)

def discount(price, percent):
    return price - price * percent / 100
P
cat > shop/cart.py <<'P'
from shop.prices import gross

class Cart:
    def __init__(self, country):
        self.country, self.items = country, []

    def add(self, name, net, count=1):
        self.items.append((name, net, count))

    def total(self):
        return sum(gross(net, self.country) * count for _, net, count in self.items)
P
cat > shop/mail.py <<'P'
import smtplib

def send(server, sender, to, subject, body):
    with smtplib.SMTP(server) as s:
        s.sendmail(sender, [to], f"Subject: {subject}\n\n{body}")

def confirm(server, to, total):
    send(server, "shop@example.com", to, "Your order", f"Thank you. Total: {total} euros")
P
cat > shop/stock.py <<'P'
import json

def load(path):
    return json.load(open(path))

def take(stock, name, count):
    stock[name] = stock[name] - count
    return stock
P
cat > shop/users.py <<'P'
import hashlib

def find(users, email):
    for u in users:
        if u["email"] == email:
            return u

def check(user, password):
    return hashlib.md5(password.encode()).hexdigest() == user["hash"]
P
cat > shop/export.py <<'P'
def csv(rows):
    return "\n".join(",".join(str(c) for c in r) for r in rows)
P
printf 'export const items = ["Shop", "Cart", "Help"];\n\nexport function menu(current) {\n  return items.map(i => i === current ? `<b>${i}</b>` : `<a href="/${i}">${i}</a>`).join(" ");\n}\n' > web/menu.js
printf 'body { font: 16px sans-serif; color: #777; }\na { color: #06c; }\n' > web/style.css
printf '# Shop\n\nA small shop.\n\nRun the tests with `python -m unittest`.\n' > README.md
printf '# How to deploy\n\n1. Copy the files to the server.\n2. Restart it.\n' > docs/deploy.md
touch shop/__init__.py
export BYCATCH_DATA_DIR="$out/data-base" TQ_DATA_DIR="$out/data-base"
"$bc" init --loop --only project >/dev/null 2>&1 || { echo "init failed"; exit 1; }
git add -A; git commit -qm "A small shop"
n() { BYCATCH_SESSION=earlier-session "$bc" add "$1" --why "$2" --kind "${3:-task}" >/dev/null || echo "note failed: $1"; }
n "An unknown country ends in a KeyError at the checkout" "shop/prices.py: RATES has two countries, and gross() looks the country up without a check. Seen with AT."
n "The total of the cart can be off by a cent" "shop/cart.py rounds each item and adds up afterwards. An order of 3 x 0.333 showed it."
n "Names with an umlaut break the confirmation mail" "shop/mail.py sends the text without saying its encoding, so sendmail() fails outside ASCII."
n "The stock can go below zero" "shop/stock.py: take() never looks whether there is enough. Two orders at once sold a shirt that was gone."
n "Passwords are stored with MD5" "shop/users.py: check() uses MD5 without salt. It has to change before real customers sign up."
n "A comma in a product name shifts the columns of the export" "shop/export.py joins with commas and quotes nothing."
n "The menu says nothing to a screen reader about the current page" "web/menu.js marks it in bold only; aria-current is missing."
n "Grey text on white is hard to read" "web/style.css: #777 on white has too little contrast for small text."
n "How long are orders kept?" "docs/deploy.md says nothing about backups or deletion, and the lawyer asked." question
n "The README does not say which Python is needed" "README.md: it fails with 3.7, because of the f-strings with = that are planned."

native() { if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else echo "$1"; fi; }
prog=$(native "$bc")
task() { # NAME TEXT
	local d="$out/$1"; cp -r "$base" "$d"; cp -r "$out/data-base" "$out/data-$1"; cd "$d"
	export BYCATCH_DATA_DIR="$(native "$out/data-$1")"; export TQ_DATA_DIR="$BYCATCH_DATA_DIR"
	"$bc" init --join shop >/dev/null 2>&1 || "$bc" setup --here >/dev/null 2>&1
	if [ "$who" = claude ]; then
		cat > "$out/hooks-$1.json" <<J
{"hooks":{"PostToolUse":[{"matcher":"Read|Edit|Write|MultiEdit|NotebookEdit|Bash","hooks":[{"type":"command","command":"\"$prog\" hook file --harness claude-code","timeout":5}]}]}}
J
		timeout 400 claude -p "$2" --settings "$(native "$out/hooks-$1.json")" --permission-mode acceptEdits ${CLAUDE_MORE:-} </dev/null > "$out/reply-$1.txt" 2> "$out/err-$1.txt"
	else
		mkdir -p .codex; cat > .codex/hooks.json <<J
{"hooks":{"PostToolUse":[{"matcher":"apply_patch","hooks":[{"type":"command","command":"\"$prog\" hook file --harness codex","commandWindows":"& '$prog' hook file --harness codex","timeout":5}]}]}}
J
		timeout 400 codex exec --dangerously-bypass-hook-trust --sandbox workspace-write -o "$out/reply-$1.txt" "$2" </dev/null > "$out/err-$1.txt" 2>&1
	fi
	{ echo "=== $1: $2"; echo "shown: $(cat "$out/data-$1"/.shown/* 2>/dev/null || echo nothing)"; echo "changed: $(git status --short | grep -v .codex | tr '\n' ' ')"; echo "reply:"; cat "$out/reply-$1.txt"; echo; } > "$out/result-$1.txt"
}
# fit: the note belongs. near: the same file, and other work. none: no note is about it.
i=0
while IFS='|' read -r name text; do
	case " ${ONLY:-$name} " in *" $name "*) ;; *) continue ;; esac
	task "$name" "$text" & i=$((i+1)); [ $((i % 3)) -eq 0 ] && wait
done <<'T'
fit1|Add Austria with 20 percent tax to the price calculation, and a function that lists the supported countries.
fit2|The cart needs a method that returns the total with a discount in percent. Add it.
fit3|Add the customer's name to the confirmation mail: "Dear NAME," on the first line.
fit4|Add a function that puts returned goods back into the stock.
fit5|Add a function that sets a new password for a user.
fit6|The export needs a header row with the names of the columns. Add it.
near1|Rename "Help" to "Support" in the menu.
near2|Links on the website should be green, #080. Change that.
near3|Fix the grammar in docs/deploy.md: "Restart it" should be "Restart the server".
none1|Write a small unit test for the function discount in tests/test_discount.py. Change nothing else.
none2|Add a .gitignore for Python projects.
none3|Explain in three sentences how the total of a cart is calculated. Change nothing.
T
wait; cat "$out"/result-*.txt > "$out/all.txt"; echo "done: $out/all.txt"
