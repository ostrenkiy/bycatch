# The setup asks about an account once there is one

2026-12-25, part of issue 132

`bycatch login` was a second command that a newcomer had to know of. The owner chose to have the sign-in inside the setup.

**One question after the one about tasks, and Enter means no.** Without an account everything stays on the computer, as before. The question
says that the notes lie on a server then, because that is what a person agrees to.

**The question comes only when the service has an address.** `signInAt` in `internal/cli/setup_account.go` is empty until it is online, and
filling it in switches the question on. A question that leads nowhere would be worse than none. `bycatch setup --login ADDRESS` works from now on with
any server that has accounts.

**It stays empty after the service went online on 26 December 2026,** until a copy was restored once and the owner wants to invite people. The question
says that an invitation is needed, so that nobody signs in with GitHub only to be turned away.

**The files are written first, and the sign-in comes after.** If the browser is closed or the server is away, the computer is set up all the same,
and the message names the command that goes on.

**The list of repositories follows at once,** so a new computer needs one run: tasks, account, repositories.
