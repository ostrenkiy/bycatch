# Security and data

What Bycatch may do, what it does not protect against, where your notes lie, and how to take it out again. To
report a hole, see [SECURITY.md](../SECURITY.md).

## What `bycatch init` allows, and why

Without allow entries every `bycatch` call in Claude Code asks for permission, and under Codex it fails, because the
default Codex sandbox can neither write the inbox in the user data directory nor reach a server on localhost. So
`init` allows the everyday commands one by one, for both: `prime`, `add`, `show`, `groom`, `homes`, `check`, and of `sort` the forms that
send nothing (the list, `--show`, `--ask`, `--done`, `--drop`). `sort --send` keeps asking, because it can put a note
where others read it. So do `init`, `serve`, `digest`, `export` and the rest.

For the Claude Code sandbox it grants write access to this project's directory only, never the whole data
directory. The Codex rule file applies only to `bycatch` called by name, not to a file named `bycatch` that a session
wrote somewhere. `bycatch init --no-allow` sets up without any of this. `init` does not write through symbolic links
it cannot vouch for, and never writes user-level or global files; `bycatch setup`, for a whole computer, writes only those.

## Which repository may use an inbox

The project name in `.bycatch.toml` is not a secret, so a repository from someone else could name your project. An
inbox is therefore used only from repositories attached to it: `<data dir>/<project>/attached` lists them, one per line.
The first repository is attached by its first command or by `bycatch init`; all worktrees of a repository count as one.
Any other repository that names the project is refused with exit 5, and its session-start hook prints one line saying
how a person attaches it:

```
$ bycatch sort
error: inbox webapp-d099 on this machine belongs to another repository, and this one has not been attached to it
  try: if this is another clone of that repository, a person attaches it by running `bycatch init` in /…/clone
  try: to give this repository an inbox of its own instead, change the project line in /…/clone/.bycatch.toml by hand to a new name, then run `bycatch init` in /…/clone
```

`bycatch add` there keeps the note on the computer until somebody has decided.

In another clone, also one made anew at the path of a deleted one, or in a repository moved to a new path, attaching
takes two steps. `bycatch init` names the repositories the inbox already belongs to, attaches nothing and exits 5; a
person who sees that this is another clone of one of them runs `bycatch init --join`. The project name is committed and
public, so a repository opened first can take it; the everyday refusals tell a session nothing about the owner's
repository, and `bycatch init` is where a person sees whose inbox it is before joining.

A repository inside another one, such as a submodule or a clone under `vendor/`, does not get the inbox of the
repository around it. If it is part of the same work, a person runs `bycatch init --join` in it, which attaches it and
writes no files there; `bycatch init --remove` undoes that. Plain `bycatch init` gives it an inbox of its own.

This is not a sandbox. A session told to go around it can read the database file directly or append to the record, and
settings that set `BYCATCH_DATA_DIR` or `BYCATCH_SERVER` are not covered. With a server each computer asks once for each
repository, and [the guide](shared-inbox.md) says what a key opens.

## What touches the network

Only `bycatch serve`, `bycatch login`, a command that `BYCATCH_SERVER` or a sign-in points at a server, and the look for a new version. A task that goes to
GitHub or to another tracker is put there by your agent, with its own tools and your permission.

**The look for a new version.** Without a server, the first session of a day reads the install script of the last release at
`raw.githubusercontent.com`, once a day at most. The request says `bycatch` and nothing of your computer, your version, your notes or your projects.
GitHub sees your network address, as with any page. `bycatch version --notice off` ends it. With a server nothing is asked: the server
says its own version with each answer. In a cloud session, in CI, and in a build that is no release, nothing is asked or said.
Bycatch never updates itself: your agent offers it, and runs the update after your yes.

A few commands start a program. Signing in to a server opens your browser. `bycatch check` asks the installed
Bycatch for its version. `bycatch check`, `bycatch setup` and, once a day in Codex, `bycatch prime` ask Codex whether you trusted
the hooks. That starts no session, and Bycatch never gives that trust itself. Codex reaches OpenAI and
GitHub then and writes its usual files into its own folder (databases, a log, its skills), as it does whenever it starts; Bycatch passes it nothing but its own name and the folder. For a second look at a
finished change, `bycatch prime --look` asks `git` which commits it has and how large it is, and so does the end of a turn that pushed, where the project switched that on. Git fetches nothing for it. Nothing else in Bycatch starts a process, and a test checks it.

The rules file is committed and may come from a repository you do not control: it is read strictly, and a path in it
cannot leave the repository. **The server address and the token come from the environment** (`BYCATCH_SERVER`,
`BYCATCH_TOKEN`) **or from a sign-in, never from the project file**, which can name the project but never where requests and
credentials go; any other key in it is an error. The client refuses addresses with credentials in them, follows no
redirect, and sends a key over plain `http://` only to this computer itself.

## Text from others is printed as data

Titles and reasons are written by other sessions and people. Every printed field goes through one writer that escapes
what could reach the terminal as a command or hide what a text says (escape sequences, bidirectional and zero-width
characters, invalid UTF-8); `--json` escapes the same characters. The brief and the list say that titles are text
written by others.

```
$ bycatch add "$(printf 'Rename the file \xe2\x80\xaetxt.exe')" --why "seen in the upload form"
+ B-2 noted, unsorted
$ bycatch sort
[…]
  B-2  <1m  no kind yet  "Rename the file \u202etxt.exe"
```

## Where the notes lie

One SQLite file per project, at `<data dir>/<project>/buffer.db`, outside every working tree. The data directory is
`BYCATCH_DATA_DIR` if set, else

- macOS: `~/Library/Application Support/bycatch`
- Linux: `${XDG_DATA_HOME:-~/.local/share}/bycatch`
- Windows: `%USERPROFILE%\.local\share\bycatch`

The project's directory (mode 0700) also holds the record of attached repositories and copies of the inbox from before a
change of its format. Once an item is sorted, the inbox keeps only what became of it, and for up to 14 days a copy of
its text where the sort may turn out wrong.

## If you used the old task tracker

Up to v0.6 Bycatch had a task tracker of its own ([why it is gone](decisions/2026-12-25-the-old-task-tracker-is-removed.md)).
Its file, `bycatch.db` or `tq.db` in the same directory, stays where it is. While something open is left in it, the
brief of a session says so. `bycatch export` in the repository writes all of it out as Markdown, or as JSON with `--json`: open
tasks first, then questions, lessons and closed tasks. Your agent can then put what still matters
where your tasks live now. After an export nothing more is said.

## Take it out

`bycatch init --remove` takes out what `init` wrote and detaches the repository; `bycatch setup --remove` does so for a
whole computer. The notes stay, and so does `.bycatch.rules.toml`, which holds the repository's own choices: delete it by
hand. In the settings files it merged into, only its own entries go (one exception is in [PROBLEMS.md](../PROBLEMS.md)).
To delete the notes as well, delete the project's directory in the data directory, for example
`rm -r "$HOME/Library/Application Support/bycatch/webapp-d099"` on macOS. Remove the plugin, if you installed it, with
`claude plugin uninstall bycatch`, and then the program.
