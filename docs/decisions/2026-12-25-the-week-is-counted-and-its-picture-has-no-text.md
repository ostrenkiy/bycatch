# The week is counted, and its picture has no text of a note

> **Replaced on 2026-12-27:** the weekly count and its picture are gone. [Bycatch becomes small](2026-12-27-bycatch-becomes-small.md) says why.

25 December 2026, decided by ostrenkiy: people do not notice what never gets lost any more, so Bycatch says on request what it
caught in a week, in three lines in the chat, with a picture to share as an extra (issue 138). The choices below were made while building it.

- **The numbers add up.** "27 caught, 19 sent home, 3 done, 4 dropped" reads as if the rest belonged to the first. So what became of the items
  of the week is counted for these items only. What left in the week and is older has a line of its own.
- **No titles.** The text of an item is erased when it is sorted. Reading it back from the homes would ask every tool, and it would
  put private words next to a picture that is made to be shared.
- **What an entry came to at its home is not said.** Bycatch does not know it for most homes, and an estimate would be wrong for somebody.
- **Two commands.** Counting is `prime --caught`, which a session may run without asking, because it only reads. The picture writes a file, so it
  is with `digest`, which asks. On the loop `digest` showed the empty tracker until now.
- **The picture is a PNG that the program draws itself.** An SVG is not shown by most places where people share, and a web page would need a browser.
  It costs one module, `golang.org/x/image`, and two typefaces of 70 KB together.
- **A mesh for each catch, up to 240.** So the picture says what the number says. Above that meshes would be too small to see, and only
  the number is right.
- **An empty week has no picture.** The answer in words says that nothing was caught.
- **An existing file is never replaced.** An agent chooses the name, and a slip would cost somebody a file.
