# One setup for a whole computer

2026-12-25 · Owner: ostrenkiy

ostrenkiy chose on 2026-12-25 to have one line with one question, and to set up the computer and not each project
(issue 127). How it is done was chosen by Claude while building it, not yet confirmed:

- **A repository needs no file.** Its inbox is found by its address, or by its path where it has none. `bycatch init` stays
  for teams, and what a repository says about itself comes before the settings of the computer.
- **The one question is where tasks and ideas go.** Decisions and facts are asked about when the first one comes up. Enter
  leaves tasks open too, so nobody has to know the answer on the first day.
- **Tasks and ideas wait for a yes before they leave the computer.** The choice is made once for every repository, also for
  those of other people, so a mistake would be seen by others.
- **Each yes of issue 143 stays.** With a server or an account a repository is still let in once on each computer, whether
  it has files of ours or not. An address proves nothing about whose a repository is, and one question less is not worth a note
  that leaks. Without a server nothing is asked. A lighter way, to ask only where the server has the inbox already, was
  put off. Versions up to v0.5.1 did not keep whether a person had said yes, so after the update each repository is asked
  about once more: one question more is better than taking an unasked yes for one.
- **The install line lies in the public tap** until bycatch.ai has a page. It carries the checksums of its version, so a changed
  download is not installed. It needs no administrator.
- **The program goes with `--remove` only if the line installed it.** Homebrew and Scoop take out what is theirs.
- **Folders without Git stay silent.** An inbox belongs to a repository.
