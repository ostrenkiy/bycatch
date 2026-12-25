# A turn that ends without a reply is asked with a block

2026-12-25 · Owner: ostrenkiy

In a thread of a Claude project a session can end its turn with a tool call and no text. The question of the `stop`
hook then never reached the agent, although its items were marked as asked (issue 292). ostrenkiy asked for the repair.
Chosen by Claude while building it:

- **Without a reply the line goes out as `"decision": "block"`,** and with one as `additionalContext`, as before
  (issue 163). The hook tells the two apart by `last_assistant_message`, which is missing or empty in the first case.
- **The price is small.** The block is shown as an error of a hook, but only where the session had not written anything.
- **"Asked" is still set when the question goes out.** A hook is not told whether its answer arrived. Asking again
  until the session shows that it goes on (`stop_hook_active`) would ask twice in this very case, because the block
  is read in the next turn and not by going on.

## What the trials showed

Real turns in one cloud thread, Claude Code 2.1.358, with the answer of the hook written to a log.

| The turn ended | The hook answered with | The question |
| --- | --- | --- |
| without a message, 2 turns | `additionalContext` (v0.6.0) | never arrived |
| without a message, 1 turn | `block`, put in by hand | came at the start of the next turn |
| without a message, 1 turn | `block`, from this change | came at the start of the next turn |
| with a message to the person, 1 turn | `additionalContext` (v0.6.0) | came at once |
| with a message to the person, 1 turn | `block`, from this change | came at once |

A message to the person is a tool call there too, so the hook sees no reply in either case.

The first of the two lost ones was a real note and was not logged; its time of asking stood in the inbox.

Not tried: Claude Code outside such a thread where a turn ends without text, and other versions of it.
