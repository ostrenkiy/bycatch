# How Bycatch looks

![A net in dark water catches ten small things, and they turn orange. Three stay and join a list, the others fall through as empty outlines. The list gets long, and the net hangs heavy. After the words “Yes to all but 3” most of the list drops out, what matters goes home, and the net springs back](header.webp)

**The net moves.** That is the picture people remember, so it comes first wherever there is room for it. Things
sink, the net catches them and gives under them, and it springs back when they go home.

**The net sorts what it caught.** What matters turns from orange to kelp and stays or goes home. What nobody would miss
falls through as an empty outline.

**The net gets clean, too.** What is on the list already is kelp, because orange only marks what was caught just now. A
long list makes the net hang heavy. What an agent proposes to clear out opens up. Nothing drops before a person said
yes: then it falls as an empty outline, and the net rises.

![Four meshes: empty, caught in orange, waiting for you, and gone home](states.png)

![The mark on dark, on light, in one colour and as an icon](mark.png)

![The six colours and the two typefaces](colour.png)

## In the terminal

A person who looks sees this, with the marks in colour. An agent, a script and a pipe get plain text.

```
◆ 3 in the net   ◈ 1 waits for you

  ◈ B-4  May the export hold e-mail addresses?
         question · 1d · The new export would show them
```

The code is in [look.go](../internal/cli/look.go).

## A week to share

`bycatch digest --picture week.png` draws the net with a mesh filled for each catch. The code is in
[internal/picture](../internal/picture), which moves the net as `net.js` does and lets it hang still.

## Files to use

| For | File |
| --- | --- |
| Dark or light ground, one colour | `mark-for-dark.svg`, `mark-for-light.svg`, `mark-one-colour.svg` |
| Tab icon, avatar | `icon.svg`, `avatar.png` |
| Link preview, 1200 × 630 | `link-preview.png` |
| Top of a README | `header.webp`, a loop of 9 seconds |

Everything is drawn by one file, [site/net.js](../site/net.js), which the [website](../site/README.md) uses too:
`source/film.js` films `film.html` and `header.html`, and `source/pictures.js` makes the still pictures, posters included. Each
says at its top how to run it. The typefaces are Schibsted Grotesk and JetBrains Mono.
