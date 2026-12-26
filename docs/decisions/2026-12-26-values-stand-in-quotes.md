# Values stand in quotes in the commands Bycatch shows

2026-12-26 · Owner: ostrenkiy

`bycatch setup` writes rules that let Codex run `bycatch add` and others without asking, outside its sandbox. On Windows
`bycatch add "T" --why "R" --noticed 2026-12-11` was held inside the sandbox all the same and could not open the inbox. The guide of the look back taught
exactly this form.

**The reason.** On Windows Codex takes a command apart with a small grammar of its own before it looks at the rules (0.180.0,
`shell-command/src/command_safety/powershell_tree_sitter.rs`). What that grammar can't read stays closed, and no rule holds for it. Seen with that code:

| held back | read |
|---|---|
| a bare value that begins with a digit and is no plain number: `2026-12-11`, `5b48368e-…`, `1022c93` | the same in quotes; `12`; `B-12` |
| `$` in double quotes: `"It costs $5"` | `'It costs $5'` |
| `’ “ ” – —` anywhere in the command | `'` and `-` |
| `\"` inside double quotes, `2>&1`, a lone `-` for reading from stdin | |

**So:**

- Commands that Bycatch shows have such values in quotes. In every other shell this means the same. A test looks for bare ones.
- When Codex's sandbox on Windows keeps Bycatch from the inbox, the error first says how to write the command, and then how to ask for approval.

**What this does not do.** An agent that writes a title with a typographic dash still fails once. The start message does not warn of it: that would be
words in every session for something that one line repairs when it happens. The grammar is Codex's own and can change.
