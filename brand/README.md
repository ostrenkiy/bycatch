# How Bycatch looks

![A net sways in dark water. Small things sink into it and turn orange where they are caught](header.webp)

**The net moves.** That is the picture people remember, so it comes first wherever there is room for it. Things
sink, the net catches them and gives under them, and it springs back when they go home.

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

## Files to use

| For | File |
| --- | --- |
| Dark or light ground, one colour | `mark-for-dark.svg`, `mark-for-light.svg`, `mark-one-colour.svg` |
| Tab icon, avatar | `icon.svg`, `avatar.png` |
| Link preview, 1200 × 630 | `link-preview.png` |
| Top of a README | `header.webp`, a loop of 9 seconds |

Everything is drawn by one file, [source/net.js](source/net.js): `first-page.html` is a draft of the website (open it
in a browser), `film.js` films `film.html` and `header.html`, and `pictures.js` makes the still pictures, posters
included. Each says at its top how to run it. The typefaces, Schibsted Grotesk and JetBrains Mono, come from
Google Fonts.
