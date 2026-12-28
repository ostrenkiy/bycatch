package cli

import (
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/record"
)

// A person says yes or no to what was prepared (package loop, yes.go). The word can be for many
// items at once.

// sortAll stands for every item that waits for a yes.
const sortAll = "all"

// sortWord is what came of the word on one item.
type sortWord struct {
	ID     string       `json:"id"`
	Result *loop.Result `json:"result,omitempty"`
	Error  *api.Error   `json:"error,omitempty"`
}

// sortIDs reads the items that a yes or a no is for, each once.
func sortIDs(c *Context, l *loop.Loop, words []string) ([]int64, error) {
	if len(words) == 1 && strings.EqualFold(words[0], sortAll) {
		if c.cfg == nil || c.cfg.Meta.Kind != api.KindPerson {
			// Another session may have prepared something since the person saw the list.
			return nil, usagef("a person's word is for what they were shown, so name the items").
				Hint("%s lists what waits for a yes", brand.Cmd("sort"))
		}
		ids, err := l.Proposals(c.Context(), loopTally(c.cfg).Read().Proposal)
		if err == nil && len(ids) == 0 {
			err = api.Errorf(api.CodeNotFound, "nothing waits for a yes").Hint("%s lists the buffer", brand.Cmd("sort"))
		}
		return ids, err
	}
	var ids []int64
	seen := map[int64]bool{}
	for _, word := range words {
		id, err := buffer.ParseRef(word)
		if err != nil {
			return nil, sortNoID(word)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// An agent that had found a finished task in a file tried to close the file here, and then read two help
// texts to find out how (issue 409).
func sortNoID(word string) *api.Error {
	if strings.ContainsAny(word, `/\`) {
		return usagef("%s is not the id of a leftover, and only leftovers in the inbox are sorted here", quote(word)).
			Hint("to close a task that is a file or a line, change it yourself, as this project closes others: a folder for closed ones, a mark, or taking it out")
	}
	return usagef("%s is not the id of a leftover", quote(word)).
		Hint("the ids of leftovers look like B-12; %s lists them", brand.Cmd("sort"))
}

// sortSay passes a yes or a no on for each item.
func sortSay(c *Context, l *loop.Loop, words []string, yes bool, by string) error {
	ids, err := sortIDs(c, l, words)
	if err != nil {
		return err
	}
	say := l.Refuse
	if yes {
		say = l.Approve
	}
	one := func(id int64) (loop.Result, error) {
		if yes {
			if err := sortNobodySaid(c, l, id); err != nil {
				return loop.Result{}, err
			}
		}
		res, err := say(c.Context(), id, by)
		if err == nil {
			sortTally(c, l, res)
		}
		return res, err
	}
	if len(ids) == 1 && !strings.EqualFold(words[0], sortAll) {
		res, err := one(ids[0])
		if err != nil {
			return err
		}
		if c.JSON {
			return c.PrintJSON(res)
		}
		c.printResult(l, res, sortResultText(res, false, false, false))
		return nil
	}
	return sortEach(c, l, ids, one, func(res loop.Result) string { return sortResultText(res, false, false, false) })
}

// sortEach does the same with several items. One that fails does not keep the others from going:
// each says what came of it, and the command fails with the class of the first failure.
func sortEach(c *Context, l *loop.Loop, ids []int64, one func(int64) (loop.Result, error), text func(loop.Result) string) error {
	var out []sortWord
	code := api.ExitOK
	for _, id := range ids {
		w := sortWord{ID: buffer.Ref(id)}
		if res, err := one(id); err != nil {
			w.Error = api.AsError(err)
			if code == api.ExitOK {
				code = w.Error.Code.ExitCode()
			}
		} else {
			w.Result = &res
		}
		out = append(out, w)
	}
	if c.JSON {
		if err := c.PrintJSON(map[string]any{"results": out}); err != nil {
			return err
		}
	} else {
		for _, w := range out {
			if w.Error == nil {
				c.printResult(l, *w.Result, text(*w.Result))
				continue
			}
			c.Printf("! %s: %s\n", w.ID, readPlain(w.Error.Message))
			for _, hint := range w.Error.Hints {
				c.Printf("  try: %s\n", readPlain(hint))
			}
		}
	}
	if code != api.ExitOK {
		return &exitError{code: code}
	}
	return nil
}

// sortNobodySaid keeps an agent from passing on a yes that nobody can have given: this session noted the item itself, and
// the person has said nothing in it since. Only what the session's record shows for certain counts. Where there is no
// record, or the word comes from another session or another computer, it is taken as before.
func sortNobodySaid(c *Context, l *loop.Loop, id int64) error {
	if l.Who.Kind == api.KindPerson {
		return nil
	}
	it, err := l.Show(c.Context(), id)
	if err != nil || !it.Open() || !it.Proposed() || it.Session != l.Who.Session ||
		!record.SilentSince(record.Find(c.Env, l.Who.Session, c.Now()), it.NotedAt, c.Now()) {
		return nil // what is wrong with it is said where the yes is recorded
	}
	return api.Errorf(api.CodeRefused, "you noted %s after the person's last message, so they have not seen it and cannot have said yes to it", it.Ref).
		Hint("a wish to note something is no yes to filing it: put it to them at the end of your reply, and it waits here until they answer").
		Hint("pass their word on after their next message: %s", brand.Cmd("sort", it.Ref, "--yes", "--by", "NAME"))
}

// sortTally counts an item that went home, for the offer of a grooming.
func sortTally(c *Context, l *loop.Loop, res loop.Result) {
	if s := res.Item.Outcome; res.Already || s != buffer.Sent && s != buffer.Placed || l.Rules.OfferAfter <= 0 {
		return
	}
	if cfg, err := c.Config(); err == nil {
		loopTally(cfg).Home(c.Now())
	}
}

// sayYes is the pair of commands that pass a person's word on. refs are the items, or a
// stand-in for them. It names what each does, because a person who is told "I'd drop it" says yes to
// that, and --yes would file the item.
func sayYes(refs ...string) string {
	return brand.Cmd(append(append([]string{"sort"}, refs...), "--yes", "--by", "NAME")...) + " files, the same with --no drops"
}

// sortProposedText is the answer to a send that waits for a person's yes.
func sortProposedText(it buffer.Item) string {
	advice := ""
	if loop.Advice(it.Why) == loop.AdviceDrop {
		advice = "  you advise to drop it, so their \"yes\" to that is --no\n"
	}
	return "+ " + it.Ref + " is prepared and waits for a person's yes; nothing was sent\n" +
		"  if they asked you to note it, that is no yes yet: they have not seen what would be filed\n" +
		"  put it to them once, at the end of your reply, with the others of this session in one list under a line **" + waitMark + " N wait for you**:\n" +
		"  numbered, by title, why it matters and what a \"yes\" does; no owner, no kind\n" +
		"  pass their word on: " + sayYes(it.Ref) + ". Several ids can stand in one command\n" + advice
}
