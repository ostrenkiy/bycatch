package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// belowShown is how many repositories below the session's directory a session-start names.
const belowShown = 8

// belowAsked is how many repositories below are named that wait for a person's yes.
const belowAsked = 3

// hookBelow returns the projects directly below a directory that is in none, for a session
// that started above its repositories. One that cannot be read, or that may not be used, is
// left out: nobody chose to work in it. asked holds a line for each that is on the inbox of a
// server and waits for a person's yes. Without it a new machine in a cloud would just be silent.
func hookBelow(c *Context, dir string) (found []*project.Config, asked []string) {
	dirs, err := project.Below(c.Path(dir), computerIsSetUp(c))
	if err != nil {
		return nil, nil
	}
	for _, at := range dirs {
		cfg, err := c.ConfigAt(at)
		if err != nil || cfg.Root != at {
			continue
		}
		may, err := project.MayUseBelow(cfg)
		switch {
		case err == nil && may:
			// Two copies of one repository, or its old and its new name, have one inbox. Each would
			// name the same notes, and more than one repository gets only a short list.
			if !cfg.Off() && slices.ContainsFunc(found, func(one *project.Config) bool {
				return !one.Off() && one.Project == cfg.Project && one.Server == cfg.Server && hasRules(one) == hasRules(cfg)
			}) {
				continue
			}
			found = append(found, cfg)
		case refused(err) && hasRules(cfg) && !cfg.Off():
			asked = append(asked, "In "+belowName(cfg)+", below this directory: "+leftUnavailable(err, heldNotes(cfg)))
		}
	}
	return found, asked
}

// computerIsSetUp reports whether repositories without files of ours have an inbox here.
func computerIsSetUp(c *Context) bool {
	dir, err := project.DataDir(c.Env, c.Dir)
	return err == nil && project.ComputerIsSetUp(dir)
}

// belowName is how a repository below the session's directory is called in a text: by the
// name of its directory, on one line.
func belowName(cfg *project.Config) string { return cut(readPlain(filepath.Base(cfg.Root)), 80) }

// belowWhere stands above a text about one repository below. The commands find no project
// where the session is, so it says where they do.
func belowWhere(cfg *project.Config) string {
	return fmt.Sprintf("Below this directory, in %s (%s commands run there):\n", belowName(cfg), brand.Name)
}

// belowLeft is what a hook has on one of several repositories, for --json.
type belowLeft struct {
	Dir   string          `json:"dir"`
	State *loop.State     `json:"leftovers,omitempty"` // session-start
	Stop  *hookStopResult `json:"stop,omitempty"`      // stop
	Error *api.Error      `json:"error,omitempty"`
}

// hookSeveral is a hook of a session that has several projects below its directory. It does
// its part in each.
func hookSeveral(ctx context.Context, c *Context, below []*project.Config, event, harness string, in hookInput) error {
	all := []belowLeft{}
	var rows, reasons []string
	var first error
	for _, cfg := range below {
		one, on := belowLeft{Dir: cfg.Root}, true
		var err error
		if event == hookStop {
			var res hookStopResult
			if res, err = hookAsk(ctx, c, cfg, harness, in, belowName(cfg)); err == nil {
				one.Stop = &res
				if res.Asked {
					reasons = append(reasons, res.Reason)
				}
			}
		} else {
			left := hookLeftovers(ctx, c, cfg, event, harness, in)
			on, one.State, err = left.on, left.state, left.err
			if left.state != nil {
				rows = append(rows, belowName(cfg)+"  "+strings.TrimPrefix(loopHeader(*left.state), brand.Title+" leftovers · "))
			}
		}
		if err != nil {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				err = api.Errorf(api.CodeUnavailable, "the leftovers were not read in time")
			}
			one.Error = api.AsError(err)
			rows = append(rows, belowName(cfg)+"  unavailable: "+cut(readPlain(one.Error.Message), 120))
			if first == nil {
				first = err
			}
		}
		if on {
			all = append(all, one)
		}
	}

	switch {
	case c.JSON:
		return c.PrintJSON(struct {
			Below []belowLeft `json:"below"`
		}{all})
	case event == hookStop && len(reasons) > 0:
		if err := hookGoOn(c, harness, in, strings.Join(reasons, "\n")); err != nil {
			return err
		}
	case event == hookStart && len(rows) > 0:
		more := ""
		if n := len(rows) - belowShown; n > 0 {
			rows, more = rows[:belowShown], fmt.Sprintf("  +%d more\n", n)
		}
		hookPrint(c, "Repositories below this directory that use "+brand.Title+", with their leftovers:\n"+
			"  "+strings.Join(rows, "\n  ")+"\n"+more+
			leftNotice+"\n"+facts(brand.Name+" commands run in one of them", brand.Cmd("prime")+" there lists its leftovers")+"\n"+threadStart(c))
	}
	return first
}
