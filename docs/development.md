# Development

| Target | What it does |
| --- | --- |
| `make build` | the binary for this machine, in `bin/` |
| `make unit` | unit tests in `internal/`, and those of the downloads in `release/` |
| `make scenario` | the built program from outside: the nine scenarios of the inbox, `init`, the conventions of the command line |
| `make test` | `vet`, `fmt`, `unit` and `scenario` |
| `make eval` | the eval of the ranker that finds likely duplicates ([numbers](health.md#the-ranker-measured)) |
| `make cross` | static binaries for linux/amd64, linux/arm64, darwin/amd64, darwin/arm64 and windows/amd64 in `dist/` |
| `go run ./release -version v0.1.0` | the downloads, with checksums, in `dist/release/`; `release/try.sh` installs one in a home of its own and follows the guide. With `-from URL` also the marketplace file for Claude Code (it goes to `.claude-plugin/` of the repository named in the guide), the Scoop entry and the Homebrew formula, which `release/try-brew.sh` tries on a Mac or Linux. `release/try-plugin.sh` tries the Claude Code plugin |
| `make plugin` | regenerate `plugin/` from the templates `bycatch init` uses |
| `sh release/try-panel.sh` | the tests of the panel beside the chat; needs `claude`, but no sign-in |
| `make check` | `test`, `cross` and `eval`: the full final check |

`go test ./... -count=1` runs all of it and takes several minutes.

On Windows there is no `make`: run the `go` commands the targets stand for, with
`CGO_ENABLED=0`, for example `go test ./internal/... -count=1` and
`go test ./test/scenario/... -count=1`. `.github/workflows/test.yml` runs `vet`, the format
check and both of those: with `-short` on Linux for a pull request and a merge, and in full on Linux,
Windows and macOS once a week and on request.

Layout of the tests:

- Unit tests sit beside the code in `internal/`: `internal/buffer` holds the inbox, `internal/loop` what happens to a
  leftover, `internal/rank` the ranker, `internal/setup` what `init` writes and removes, `internal/cli` parsing, help
  size and output.
- `test/scenario` drives the built binary through the nine scenarios of the inbox (`loop_s1_…` to `loop_s9_…`), `init`
  end to end, attached repositories, and conventions every command keeps (`--help` fits a screen, `--json` everywhere,
  exit codes).
- `internal/rank/eval` is the eval of the ranker, with its fixtures in `testdata/`.
- `internal/bintest` is the harness of the scenario tests: it builds the binary
  once (or uses the one in `BYCATCH_TEST_BIN`), runs it as named actors in their own working
  directories, in either mode, with a clock the test moves (`BYCATCH_TEST_CLOCK_FILE`).
- `BYCATCH_TEST_CODEX`, when it names a `codex` binary, makes one test check the generated rule
  file with `codex execpolicy check`. `BYCATCH_DEBUG` prints a stack trace on a panic.

**The one-name constant.** The name lives in `internal/brand` as
`brand.Name`; the environment prefix, the project file, the data directory, the skill name
and the marker comments derive from it. A test fails when the name appears as a word in a
Go string literal anywhere else, so renaming means changing that constant, the `cmd/bycatch`
directory and the module path.
