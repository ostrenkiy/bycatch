package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"time"

	"github.com/ostrenkiy/bycatch/internal/account"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

//go:embed pages.html
var pageFiles embed.FS

//go:embed style.css
var styleCSS []byte

//go:embed icon.svg
var iconSVG []byte

const exportName = brand.Name + "-export.zip"

var pages = template.Must(template.New("").Funcs(template.FuncMap{
	"title": func() string { return brand.Title },
	"cmd":   brand.Cmd,
	"env":   brand.Env,
	"size":  size,
	"count": func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	},
	"kind": func(kind string) string {
		switch kind {
		case account.KindCloud:
			return "Key for cloud sessions"
		case account.KindApp:
			return "App"
		}
		return "Computer"
	},
}).ParseFS(pageFiles, "pages.html"))

type (
	signInData struct {
		Computer string // that waits to be connected, or empty
		App      string // or an app that does
		Query    string // of its request, encoded
	}
	accountData struct {
		Account account.Account
		Keys    []keyRow
		Usage   Usage
		Wrong   string
		Login   string // what to type on a computer

		Connector string // the address for an app
	}
	keyRow struct {
		account.Key
		Since, Last string
	}
	connectData struct {
		Account account.Account
		connectRequest
	}
	appData struct {
		Account account.Account
		appRequest
	}
	appBackData struct {
		Name string
		To   string
		Yes  bool
	}
	keyData struct {
		Account           account.Account
		Name, Key, Server string
	}
	sayData struct{ Title, Text string }
)

// Start is the address of the button. The template would escape an encoded query once more, so it
// gets the address whole; Query comes from url.Values.Encode.
func (d signInData) Start() template.URL {
	if d.Query == "" {
		return "/signin/github"
	}
	return template.URL("/signin/github?" + d.Query)
}

func (s *Site) page(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := pages.ExecuteTemplate(&buf, name, data); err != nil {
		s.Log(Event{Time: s.Clock.Now(), What: Failed, Err: "page " + name + ": " + err.Error()})
		http.Error(w, "This page could not be made.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// say is a page with one message and the way back.
func (s *Site) say(w http.ResponseWriter, status int, title, text string) {
	s.page(w, status, "say", sayData{title, text})
}

func asset(kind string, data []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(data)
	}
}

func day(t time.Time) string { return t.Format("2 January 2006") }

func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case t.IsZero():
		return "not used yet"
	case d < time.Hour:
		return "used in the last hour"
	case d < 2*time.Hour:
		return "used an hour ago"
	case d < 48*time.Hour:
		return fmt.Sprintf("used %d hours ago", int(d/time.Hour))
	}
	return fmt.Sprintf("used %d days ago", int(d/(24*time.Hour)))
}

func size(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d bytes", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}
