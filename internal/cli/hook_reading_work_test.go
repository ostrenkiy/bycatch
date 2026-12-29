package cli

import (
	"slices"
	"strings"
	"testing"
)

// What an agent runs after "put 1 on the list, drop 2": looking round is no work, changing a file and running code are.
func TestWorkAfterAnAnswerToTheList(t *testing.T) {
	const memory = "/home/ana/.claude/projects/-work-shop/memory"
	m := ownMemory{projects: "/home/ana/.claude/projects", home: "/home/ana", temp: []string{"/tmp"}}
	windows := ownMemory{projects: "c:/users/ana/.claude/projects", home: `C:\Users\Ana`}
	for _, tt := range []struct {
		lines string // one command each, as far as it is no longer one
		m     ownMemory
		tool  string
		work  bool
	}{
		{m: m, tool: "Bash", lines: `git status --short
git status --short; ls docs/tasks; cat docs/tasks/*
git status --short; ls docs/tasks 2>/dev/null
ls -la docs/tasks 2>&1 | head -20 || true
cat ` + memory + `/MEMORY.md 2>/dev/null; echo "- [Theme](theme.md)" >> ` + memory + `/MEMORY.md
echo "- no dark theme" >> ~/.claude/projects/-work-shop/memory/MEMORY.md
D="$HOME/.claude/projects/-work-shop/memory"; mkdir -p "$D" && printf '%s\n' "a > b" > "$D/theme.md"
M=` + memory + ` && cat $M/MEMORY.md && echo x >>${M}/MEMORY.md
cd ` + memory + ` && echo "- x" >> MEMORY.md
grep -rn "make test" docs | wc -l
for f in docs/tasks/*; do head -5 "$f"; done
find docs -name '*.md' -newer README.md
sed -n '1,20p' docs/tasks/pay.md
git -C /work/shop --no-pager log -3 --oneline
git add docs/tasks && git commit -m "Add a task: run make -> pay; rm nothing" && git push
gh issue create --title "Pay by invoice" --body "Run go test > out; then make it faster"
gh issue view 12 --json title,body | jq .title
cat > /tmp/body.md && gh issue create --body-file /tmp/body.md
something-nobody-knows --list
bycatch sort --all; bycatch prime --mine
# rm -rf docs
test -f docs/tasks/pay.md && echo there &>/dev/null
[ -d docs ] && stat docs`},
		{m: m, tool: "Bash", work: true, lines: `go test ./...
cd shop && npm test
CI=1 timeout 60 pytest -q
/usr/bin/python3 -m unittest
./run-tests.sh
scripts/check
bash -c "echo x"
make
time make test 2>&1 | tail -5
if true; then make; fi
ls; (cd web && yarn build)
echo "price = 3" > price.py
echo x >> docs/notes.md
cat a.py >b.py 2>/dev/null
echo x &> out.txt
printf x | tee config.toml
rm docs/tasks/pay.md
cp ` + memory + `/a.md docs/a.md
sed -i 's/a/b/' cart.py
sed -i.bak s/a/b/ cart.py
find . -name '*.pyc' -delete
find . -name '*.py' | xargs rm -f
git checkout -- cart.py
git -C . stash
python3 - <<'EOF'
echo x > ` + memory + `/../../../settings.json
bycatch init --tasks files
echo "$(date)" > "$OUT"`},
		{m: windows, tool: "Bash", lines: `cat "C:\Users\Ana\.claude\projects\C--work\memory\MEMORY.md"
echo x >> "C:\Users\Ana\.claude\projects\C--work\memory\MEMORY.md"
echo x >> /c/Users/Ana/.claude/projects/C--work/memory/MEMORY.md
echo x >> ~/.claude/projects/C--work/memory/MEMORY.md
C:/Users/Ana/bin/bycatch.exe prime --mine`},
		{m: windows, tool: "Bash", work: true, lines: `echo x >> "C:\work\shop\cart.py"
"C:\Program Files\Python\python.exe" x.py`},
		{m: windows, tool: "PowerShell", lines: `Get-ChildItem docs\tasks 2>$null
Get-Content docs\tasks\pay.md | Select-Object -First 5
Add-Content -Path C:\Users\Ana\.claude\projects\C--work\memory\MEMORY.md x > $null
Add-Content "$env:USERPROFILE\.claude\projects\C--work\memory\MEMORY.md"`},
		{m: windows, tool: "PowerShell", work: true, lines: `Set-Content cart.py "x"
"x" > docs\a.md
.\run.ps1
Remove-Item docs\a.md`},
	} {
		for _, line := range strings.Split(tt.lines, "\n") {
			word, work := tt.m.answers(toolStep{command: line, shell: true, powershell: tt.tool == "PowerShell"})
			if work != tt.work || word {
				t.Errorf("%s: %s\nwork %v, their word %v", tt.tool, line, work, word)
			}
		}
	}

	// A text that stands in the lines after a command is text, and what comes after it is not.
	for line, want := range map[string]bool{
		"gh issue create --title x --body \"$(cat <<'EOF'\nIt says \"no\".\nmake it faster\nrm -rf later > now\nEOF\n)\"": false,
		"cat <<EOF\nmake\nEOF\nmake":                        true,
		"cat > notes.md <<-'END'\nnothing\n\tEND\n":         true,
		"cat >> " + memory + "/a.md <<'EOF'\npython x\nEOF": false,
		"ls docs \\\n  && make":                             true,
	} {
		if _, work := m.answers(toolStep{command: line, shell: true}); work != want {
			t.Errorf("work %v: %s", work, line)
		}
	}
	for line, want := range map[string]bool{
		`cd "/work/shop" && bycatch sort B-1 --yes --by "Ana; B" 2>&1`: true,
		`/home/ana/.local/bin/bycatch sort B-2 --no --by Ana`:          true,
		`echo "bycatch sort B-1 --yes"`:                                false,
		`bycatch sort B-1 --drop`:                                      false,
	} {
		if word, work := m.answers(toolStep{command: line, shell: true}); word != want || work {
			t.Errorf("their word %v, work %v: %s", word, work, line)
		}
	}
	for tool, want := range map[string]bool{"Read": false, "Grep": false, "TodoWrite": false, "mcp__linear__create_issue": false, "Edit": true, "NotebookEdit": true, "Agent": true} {
		if _, work := m.answers(toolStep{command: tool, tool: tool, edits: slices.Contains(editingTools, tool), helper: helpers[tool]}); work != want {
			t.Errorf("%s: work %v", tool, work)
		}
	}
}
