package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/origin"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Whoever notes something is shown the older notes about the same file (addBefore). These are the
// notes with their files.

// fileListFor is how long the list of notes of a server is used before it is asked for again, also
// when the server did not answer.
const fileListFor = 15 * time.Minute

// fileList is the list of a server's notes as it lies on this machine: what a note is found by, and
// no reason. It saves a request with every note.
type fileList struct {
	At    time.Time  `json:"at"`
	Items []fileNote `json:"items"`
}

type fileNote struct {
	Ref     string       `json:"ref"`
	Title   string       `json:"title"`
	Session string       `json:"session"`
	Files   buffer.Files `json:"files"`
}

// fileItems are the notes in the inbox with the files each is about. A note from before that was
// kept, or of a project that does not keep it, has those that its text names.
func fileItems(ctx context.Context, c *Context, cfg *project.Config, b buffer.Buffer) []buffer.Item {
	about := func(items []buffer.Item) []buffer.Item {
		out := items[:0]
		for _, it := range items {
			it = fileItem(cfg, it)
			if it.Origin.Files != "" && !it.Locked() {
				out = append(out, it)
			}
		}
		return out
	}
	if cfg.Server == "" {
		items, err := b.List(ctx)
		if err != nil {
			return nil
		}
		return about(items)
	}

	file := filepath.Join(inbox.Dir(project.StoreDir(cfg.DataDir, cfg.Project), cfg.Server), "files.json")
	var list fileList
	if text, err := os.ReadFile(file); err == nil {
		json.Unmarshal(text, &list)
	}
	if since := c.Now().Sub(list.At); since < 0 || since > fileListFor {
		// Written down first: others of this moment go on with what there is, and a server that is gone
		// is not asked with every note.
		list.At = c.Now()
		saved := saveFileList(file, list)
		if !saved {
			return nil
		}
		if items, err := b.List(ctx); err == nil {
			list.Items = nil
			for _, it := range about(items) {
				list.Items = append(list.Items, fileNote{it.Ref, it.Title, it.Session, it.Origin.Files})
			}
			saveFileList(file, list)
		}
	}
	var items []buffer.Item
	for _, n := range list.Items {
		if id, err := buffer.ParseRef(n.Ref); err == nil {
			items = append(items, buffer.Item{ID: id, Ref: n.Ref, Title: n.Title, Session: n.Session, Origin: buffer.Origin{Files: n.Files}})
		}
	}
	return items
}

// fileItem is a note with the files it is about: those that its text names, where none were kept.
func fileItem(cfg *project.Config, it buffer.Item) buffer.Item {
	if it.Origin.Files == "" && !it.Locked() {
		named, _ := origin.Read(origin.Moment{Root: cfg.Root, Dir: cfg.Root, Text: it.Title + "\n" + it.Why})
		it.Origin.Files = named.Files
	}
	return it
}

// saveFileList writes the list, whole or not at all, for its owner alone.
func saveFileList(file string, list fileList) bool { return saveJSON(file, list) }

// saveJSON writes a file of the program's own beside the store, whole or not at all.
func saveJSON(file string, what any) bool {
	text, err := json.Marshal(what)
	if err != nil || os.MkdirAll(filepath.Dir(file), 0o700) != nil {
		return false
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".new-*")
	if err != nil {
		return false
	}
	_, err = tmp.Write(text)
	if tmp.Close() != nil || err != nil || os.Rename(tmp.Name(), file) != nil {
		os.Remove(tmp.Name())
		return false
	}
	return true
}
