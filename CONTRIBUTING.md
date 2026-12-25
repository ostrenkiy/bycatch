# Contributing

Thank you for looking. The most useful thing right now is to **use Bycatch in a project of yours and say what
went wrong or got in the way**. One person maintains Bycatch, so an answer can take some days.

- **A problem, a question or an idea:** start a
  [discussion](https://github.com/ostrenkiy/bycatch/discussions/new/choose), under "Q&A" or "Ideas". Issues are
  the maintainer's own list of work, and only they can open one. For a security hole, see
  [SECURITY.md](SECURITY.md).
- **A small fix**, such as a typo or a clear bug: send a pull request.
- **Anything larger:** start a discussion first, so that you don't build something that doesn't fit. Bycatch
  stays an inbox in front of the tools people already use; it does not become another tracker or knowledge
  base.

## Build and test

You need Go 1.27 and Git. There is no CGO.

```sh
make build      # bin/bycatch
make unit       # unit tests
make test       # everything except the benchmark; takes several minutes
```

On Windows there is no `make`; [Development](docs/tracker.md#development) has the commands and says how the
tests are laid out.

**Keep a build you try away from your real inbox:** set `BYCATCH_DATA_DIR` to a scratch folder and
`BYCATCH_SERVER` to nothing.

## A pull request

- One change, with a test that fails without it.
- If people who use Bycatch notice the change, a line under "Unreleased" in [CHANGELOG.md](CHANGELOG.md).
- A choice that somebody could ask about later gets a file in [docs/decisions/](docs/decisions/), with its
  reason.
- Code and text written with an agent are welcome; most of Bycatch is made that way. Read it yourself before you
  send it, and say in the pull request what you tried.

Bycatch must work for any project, whatever tracker or documents it uses. How this repository is set up is only
one example.

What you send is under the [licence of the project](LICENSE), as section 5 of it says.
