package cli

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// After the person has answered notes, an agent looks round in many ways before it says what became of them, and no
// list of commands that only look was ever long enough. So in a record of Claude Code only what is known as work counts
// there: a file was changed, or code was run. A program that is not known here is taken for looking. That is the cheaper
// mistake: the question about what was only told is put off then, and the other one makes the person read an answer twice
// (docs/decisions/2026-12-27-an-answer-to-the-list-brings-no-look-back.md).

func setOf(words string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(words) {
		set[w] = true
	}
	return set
}

var (
	// changesFiles are programs that change files, those of PowerShell included.
	changesFiles = setOf(`rm rmdir mv cp mkdir touch tee ln chmod chown truncate dd patch rsync install tar unzip shred
		set-content add-content clear-content out-file new-item remove-item move-item copy-item rename-item
		ni ri mi ci rni ac del erase rd md ren move copy`)

	// runsCode are programs that run code: tests, builds, scripts.
	runsCode = setOf(`sh bash zsh dash ksh fish pwsh powershell cmd eval source . iex invoke-expression invoke-pester start-process
		python py pypy uv uvx pytest tox nox poetry pipenv pip hatch pdm ruff mypy black flake8 pylint
		node npm npx pnpm yarn bun bunx deno tsc tsx ts-node jest vitest mocha playwright cypress eslint prettier biome turbo nx vite webpack
		go gofmt golangci-lint cargo rustc make gmake cmake ctest ninja meson bazel bazelisk buck just task gcc clang cc
		java javac mvn mvnw gradle gradlew kotlin kotlinc sbt scala ant dotnet msbuild nuget swift xcodebuild xcrun pod fastlane flutter dart
		ruby rake bundle rspec rails gem php composer phpunit artisan perl lua mix elixir rebar stack cabal ghc julia rscript
		docker podman docker-compose terraform ansible-playbook kubectl helm pre-commit shellcheck bats tilt`)

	// gitWork are commands of Git that change the files of the project. add and commit belong to filing.
	gitWork = setOf("apply am checkout switch restore reset merge rebase pull stash cherry-pick revert rm mv clean bisect submodule worktree")

	// helpers are tools that let another agent work. What it did stands in a record of its own.
	helpers = setOf("Task Agent Workflow")

	// standsBefore are words that stand before the program.
	standsBefore = setOf("do then else elif if while until ! { time sudo env timeout nohup nice command exec xargs builtin")
)

var (
	assigned  = regexp.MustCompile(`^(\w+)=(.*)$`)
	variable  = regexp.MustCompile(`\$(?:env:)?(?:\{(\w+)\}|(\w+))`)
	beforeArg = regexp.MustCompile(`^(-.*|\{\}|[0-9.]+[smhd]?|\w+=.*)$`)
	driveInSh = regexp.MustCompile(`^/([A-Za-z])/`)
)

// claudeAnswers reports whether the use of a tool of Claude Code passes on what the person said about a note, and
// whether it is work.
func (m ownMemory) claudeAnswers(s toolStep) (word, work bool) {
	switch {
	case s.shell:
		return m.shellAnswers(s.command, s.tool == "PowerShell")
	case slices.Contains(editingTools, s.tool):
		return false, !m.aside(s.file)
	}
	return false, helpers[s.tool]
}

func (m ownMemory) shellAnswers(line string, powershell bool) (word, work bool) {
	names := map[string]string{"HOME": m.home, "USERPROFILE": m.home}
	in := "" // where a cd went
	place := func(file string) string {
		file = variable.ReplaceAllStringFunc(file, func(v string) string {
			name := variable.FindStringSubmatch(v)
			if known, ok := names[name[1]+name[2]]; ok {
				return known
			}
			return v
		})
		if rest, ok := strings.CutPrefix(strings.ReplaceAll(file, `\`, "/"), "~/"); ok {
			return m.home + "/" + rest
		}
		if in != "" && !strings.HasPrefix(file, "/") && !strings.Contains(file, ":") {
			return in + "/" + file
		}
		return file
	}
	for _, one := range shellCommands(line, powershell) {
		for _, file := range one.into {
			work = work || !nowhere(file) && !m.aside(place(file))
		}
		words := one.words
		for len(words) > 0 {
			if set := assigned.FindStringSubmatch(words[0]); set != nil {
				names[set[1]] = place(set[2])
				words = words[1:]
			} else if standsBefore[words[0]] {
				words = words[1:]
				for len(words) > 0 && beforeArg.MatchString(words[0]) {
					words = words[1:]
				}
			} else {
				break
			}
		}
		if len(words) == 0 {
			continue
		}
		name, args := programName(words[0]), words[1:]
		switch {
		case name == brand.Name:
			if len(args) > 0 && args[0] == "sort" {
				word = word || slices.ContainsFunc(args, func(w string) bool { return slices.Contains(personsWord, w) })
			} else {
				work = work || len(args) > 0 && !slices.Contains(readingCommands, args[0])
			}
		case name == "cd" || name == "pushd" || name == "set-location":
			if len(args) > 0 {
				in = place(args[len(args)-1])
			}
		case name == "git":
			work = work || gitWork[gitCommand(args)]
		case name == "sed":
			work = work || slices.ContainsFunc(args, func(w string) bool { return strings.HasPrefix(w, "-i") || strings.HasPrefix(w, "--in-place") })
		case name == "find":
			work = work || slices.ContainsFunc(args, func(w string) bool {
				return w == "-delete" || strings.HasPrefix(w, "-exec") || strings.HasPrefix(w, "-ok")
			})
		case changesFiles[name]:
			files := slices.DeleteFunc(slices.Clone(args), func(w string) bool { return strings.HasPrefix(w, "-") })
			if len(files) > 1 && strings.HasSuffix(name, "-content") {
				files = files[:1] // the text follows
			}
			work = work || len(files) == 0 || slices.ContainsFunc(files, func(file string) bool { return !m.aside(place(file)) })
		case name == "" || runsCode[name]:
			work = true
		}
	}
	return word, work
}

// programName is the name of a program without its folder, its ending and its version, or empty for a script of the
// project, which is called by a relative path.
func programName(word string) string {
	word = strings.ReplaceAll(word, `\`, "/")
	name := strings.ToLower(path.Base(word))
	for _, end := range []string{".exe", ".cmd", ".bat"} {
		name = strings.TrimSuffix(name, end)
	}
	if name == brand.Name || name == "." {
		return name
	}
	if strings.Contains(word, "/") && !strings.HasPrefix(word, "/") && !strings.Contains(word, ":/") || strings.HasSuffix(name, ".sh") || strings.HasSuffix(name, ".ps1") {
		return ""
	}
	return strings.TrimRight(name, "0123456789.")
}

// gitCommand is the command of Git after the options that stand before it.
func gitCommand(args []string) string {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-C" || args[i] == "-c":
			i++
		case !strings.HasPrefix(args[i], "-"):
			return args[i]
		}
	}
	return ""
}

// nowhere reports whether output that goes there is thrown away.
func nowhere(file string) bool {
	return file == "/dev/null" || strings.EqualFold(file, "$null") || strings.EqualFold(file, "nul")
}
