# A session looks for answers while its question is open

2026-12-25 · Owner: ostrenkiy

With one inbox on a server, an answer given on another computer has to reach the session that asked, at the end of
its next turn, and a session with nothing waiting asks the server nothing (issue 145).

Chosen by Claude while building it, not yet confirmed:

- **The computer of the session remembers what waits,** and asks the server only while something does. The server is as
  before, so this works with a server of v0.4.0 too.
- **At the end of a turn, not in between.** The server cannot call a session, and a session that works on something
  should not be interrupted. If the agent is idle, it hears the answer after the next message to it.
- **The answer itself stands in what the session reads,** with who gave it, so it need not look it up.
- **Only answers, and a yes whose item still has to go home.** An item that was dropped, or sent home at once, on
  another computer is no news to the session.
- **A server that cannot be reached is left alone for two minutes,** so that an open question does not slow down
  every turn on a train.
