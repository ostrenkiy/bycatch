// Package cli is the command line: it reads arguments, hands them to the package that knows the
// rules (internal/loop for what happens to a leftover, internal/setup for what is written into a
// repository, internal/health for the checks), and renders the typed result as text or JSON.
//
// # One command, one file
//
// Each command lives in cmd_<name>.go and registers itself from init. cmd_version.go is the
// shortest one and shows the shape: a name, a summary for the root help, the help text, the flags
// and the function that runs it. What several commands share about leftovers is in loop.go:
// c.Loop() opens the inbox of this repository, on this computer or on a server, with the rules
// file beside it.
//
// # Arguments
//
// Reading arguments never returns an error. The first problem is remembered, so a command reads
// what it needs in a row and then asks c.Err() once, before it does anything. Err also reports
// arguments that nobody took.
//
// Flags are declared on a pflag.FlagSet and read by name:
//
//	c.Str("why")  c.Text("why")   a string; Text also takes "-" to mean stdin
//	c.Strs("path")                a repeatable flag: declare it StringArray, never
//	                              StringSlice, which splits a text at its commas
//	c.Int("limit")  c.Count("limit")      Count refuses a negative number
//	c.Bool("send")  c.Has("why")          Has: was it given at all
//	c.Duration("since")                   Go syntax plus d for days; 0 if absent
//
// Positionals come from the cursor c.Args(), in order:
//
//	a := c.Args()
//	a.Text("TITLE")          required text; "-" reads stdin; the name appears in "missing text"
//	a.OptText("reason")      text if there is any
//	a.Word("event", "session-start", "session-end")   one of a few fixed words
//	a.More()                 is anything left
//
// Before any of that, a pre-pass decides what is a flag at all (see prepass): only
// --name and --name=value with a name the command declares, and -h. Free text may start
// with a dash; an unknown --flag is an error that names the real one when it is a slip
// of the hand or a common guess away (see nearest, flagGuesses); a bare -- ends the
// flags. A flag that takes one value may be given once.
//
// The harness hook acts for a directory and a session it is told on stdin, not its own:
// c.ConfigAt(dir) resolves that directory's project.
//
// # Whose inbox
//
// The project file is committed and the name in it is no secret, so the name alone does
// not open an inbox: it is used only from a repository that is attached to it, or by the
// command that creates it (project.Admit, which explains why). The framework asks where it opens the
// inbox, after the arguments were found to be in order; a command file does nothing for it. The
// refusal is an error like any other (class refused, exit 5). init attaches the repository it runs in
// and init --remove detaches it, which makes attaching a person's step: no harness is set up to run
// init without asking.
//
// # Output
//
//   - Text goes to c.Stdout (c.Printf, c.Println). With --json that writer discards, so
//     text can never end up next to the JSON document.
//   - c.PrintJSON(result) prints the one document of a --json run: the typed result.
//   - An error is returned, never printed: text mode shows "error: …" and a "try: …"
//     line per hint on stderr; --json shows {"error":{…}} on stdout. The exit code is
//     the error class's. A usage error gets a last hint naming the command's help; add
//     more specific ones with Hint. An error with no hint at all is given one.
//   - That shape holds whatever the texts hold: a hint is printed on one line, a line
//     break inside it as a space, and the further lines of a message are set under its
//     first, so that nothing in them reads as a second error or as one hint more.
//     c.Hints prints the hints of a result the same way. Write a hint as one line.
//   - Exit(n) ends with an exit code and no error message, after the result has been
//     printed (`check` exits 7 this way).
//   - c.Stderr is for notes that are not the result.
//   - A command that must never fail its caller (the harness hook) sets NeverFail:
//     whatever goes wrong, the process exits 0, with the error as the one document on
//     stdout under --json and otherwise at most one line on stderr.
//
// Text shapes are shared (format.go): title for a quoted title cut at 80, span for lengths of time,
// shortSession for a session id in a line of text, flat and oneLine for text that has
// to stay on one line, cut and cutPrinted for text that has a length to keep to,
// plural, facts, field, quote and shellQuote.
//
// # Text that other people wrote
//
// Titles, reasons, names and the messages of errors were written by other sessions and people, or come from a server. They are data and are
// printed as data (DESIGN section 7). Two things happen without a command file doing
// anything, and two are the command file's to do:
//
//   - Every writer the framework hands out is a sanitising writer (sanitize.go):
//     c.Stdout and c.Stderr, and so c.Printf, c.Println, c.Hints and the printing of
//     errors. A newline and a tab pass. Every other control character, every bidi or
//     other invisible format character, every code point that Unicode has reserved as
//     invisible and every byte that is not UTF-8 comes out in escaped form (\x1b,
//     \u202e, \xff), the zero-width joiner of an emoji sequence included. So does a
//     variation selector that does not stand directly behind a character it can
//     select a form of: an emoji and a keycap keep theirs, and a run of them, which
//     is how a text is hidden behind a visible one, is spelt out. The colours of
//     look.go are the one thing that goes past it, and look.put cleans each text in them.
//     A command has no other way to the process's streams, and a test fails if a file of this package
//     names os.Stdout, calls fmt.Print or uses the standard logger, under whatever
//     name it imports the package.
//   - c.PrintJSON escapes the same characters as \uXXXX inside the strings of the
//     document, which still decodes to the same values. A command that prints JSON as
//     text passes it through escapeJSON first.
//   - A field that is one line by definition (a title, a name, a path, an
//     actor, a session) is printed on one line by the command
//     file: bare through flat, which turns line breaks and tabs inside it into single
//     spaces, or in quotes through title or quote, which spell out what flat removes
//     (quote writes \n and \t; title makes a line break a space first). The shared
//     shapes above do so already, and table prints a line break or a tab that is
//     still in a cell as a space. flat also puts free text on one line where a list
//     has one line for it. Text that keeps its lines (a why) is
//     printed through field or as it is: its line breaks are its own, and nothing else
//     in it reaches a terminal unescaped.
//   - A character that is escaped is longer on the screen than in the string: four,
//     six or ten places for one. table and padRight measure a cell as it will be
//     printed, and title and shortSession count such a character for the places it
//     takes when they cut. A command that lines text up or holds it to a length by
//     its own count does the same: it measures with printedLen and cuts with
//     cutPrinted, where cut counts the characters of the text itself.
//
// # Help
//
// Help is hand-written, at most 23 lines of 80 columns (the framework adds one line for
// --json and --help; a test measures the result against 24 by 80). Every flag the
// command declares has to appear in it; a test checks that too. No string literal
// outside internal/brand may spell the product name, so help texts use the placeholders
// of expand: {cmd} for the command name, {env:SESSION} for a variable, {file} for the
// project file. Commands shown in hints are built with brand.Cmd.
//
// # Naming
//
// An identifier that serves one command carries that command's name (versionHelp, runVersion).
// Shared helpers live in the files without a cmd_ prefix.
//
// # Tests
//
// A command's tests run it in-process with an inbox and homes of their own: see newTestCLI in
// harness_test.go. What the built program does is tested in test/scenario.
package cli
