package cli

import "github.com/spf13/pflag"

func init() {
	register(&Command{
		Name:    "digest",
		Summary: "what was caught and what became of it; a picture to share",
		Help:    digestHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("since", "", "")
			f.String("picture", "", "")
			f.String("caption", "", "")
		},
		Run: runDigest,
	})
}

const digestHelp = `usage: {cmd} digest [--since DURATION] [--picture FILE.png [--caption TEXT]]

What was caught lately, and what became of it: sent home, done on the spot,
dropped, or still in the net. The numbers are counts from the inbox of this
project. What an entry came to at its home is not known here.

  --since DURATION   how far back, from now (default 7d): 36h, 3d, 30d
  --picture FILE     draw a picture to share, 2400 by 1260 pixels: the net with
                     a mesh filled for each catch, and the numbers. No text of
                     a note is in it, and no name of the project. It is made
                     on this computer and sent nowhere. A file that is there
                     already is left alone
  --caption TEXT     a line of your own in the picture, up to 60 characters

{cmd} prime --caught counts the same and never writes a file.

examples:
  {cmd} digest
  {cmd} digest --since 30d --picture ~/december.png --caption "December"
`
