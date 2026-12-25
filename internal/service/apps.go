package service

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/ostrenkiy/bycatch/internal/account/web"
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/connector"
	"github.com/ostrenkiy/bycatch/internal/inbox"
)

// metadataPath is where an app looks for who lets it in (RFC 9728). It asks with the path of the
// connector behind it, or without.
const metadataPath = "/.well-known/oauth-protected-resource"

// apps are the addresses for chat apps, beside those for the command.
func apps(cfg Config, site *web.Site, all *spaces) map[string]http.Handler {
	metadata := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(site.ResourceMetadata())
	})
	return map[string]http.Handler{
		"GET " + metadataPath:                     metadata,
		"GET " + metadataPath + web.ConnectorPath: metadata,
		web.ConnectorPath: connector.New(connector.Options{
			Metadata: site.API + metadataPath + web.ConnectorPath, Scope: web.Scope, Version: cfg.Version, Now: cfg.Clock.Now, Logf: cfg.Log,
			Open: func(r *http.Request) (connector.Visit, func(), error) {
				k, err := site.App(r)
				if err != nil {
					return connector.Visit{}, nil, err
				}
				acc, err := site.Accounts.Account(r.Context(), k.Account)
				if err != nil {
					return connector.Visit{}, nil, err
				}
				box, done, err := all.take(k.Space)
				if err != nil {
					return connector.Visit{}, nil, err
				}
				return connector.Visit{App: k.Name, Person: acc.Name, Notes: appNotes{box, keyName(k)}}, done, nil
			},
		}),
	}
}

// appNotes are the inboxes of a space as an app gets them: within the limits of the space, and with
// the name of the app on what it writes.
type appNotes struct {
	box *spaceInbox
	key string
}

func (n appNotes) Projects() ([]string, error) { return projects(n.box.dir) }

func (n appNotes) Inbox(project string) buffer.Buffer { return inbox.New(line{named{n}, project}) }

type named struct{ appNotes }

func (n named) Dispatch(ctx context.Context, name, op string, meta api.Meta, args json.RawMessage) (json.RawMessage, error) {
	return n.box.Dispatch(inbox.WithKey(ctx, n.key), name, op, meta, args)
}
