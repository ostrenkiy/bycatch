# A session says when there is a new version

2026-12-25, issue 301

People updated by hand on each computer, and nothing told them to. The auto-update of a plugin marketplace is off for ones that are not
Anthropic's, and no field can switch it on. The owner chose a word in the session and an update after a yes.

**Bycatch does not update itself.** A new version can change the inbox so that an older one on another computer can't open it. A person
decides when that happens, and it works the same for the installer, Homebrew, Scoop and the plugin.

**With a server the word comes with its answers,** in a header, and nobody else is asked. Whoever runs their own server and leaves it on an old
version hears nothing from it; `bycatch version --latest` looks at the download page.

**Without a server the first lines of the public install script are read,** once a day at most. It is the text that the update would run anyway, it
is there for every release since v0.6.0, and it needs no page of its own that could be forgotten. Before this Bycatch asked nobody
anything, so it can be switched off, and docs/security.md says what is sent.

**Only the form `v1.2.3` is believed,** because the answer ends up before an agent. The command that updates comes from the program and never from the
answer.

**No word in a cloud session, in CI or in a build that is no release.** A cloud machine gets its program from a setup script and is gone
afterwards. No word either in a session that offers something else, and once a week at most about the same version.

**The start of a session waits one second at most for the page,** and a page that does not answer is left alone for the day.
