package web

import (
	"time"

	"github.com/ostrenkiy/bycatch/internal/limit"
)

// The limits. The first four count for each address, the others for each account. Keys and codes
// have 256 random bits and cannot be guessed; these keep a program that runs wild, or a person
// who tries, from keeping the server busy.
var (
	limitSignIn    = limit.Rule{Name: "signin", Max: 30, Per: 10 * time.Minute}
	limitCallback  = limit.Rule{Name: "callback", Max: 30, Per: 10 * time.Minute}
	limitWrongKey  = limit.WrongKey
	limitWrongCode = limit.Rule{Name: "wrong code", Max: 30, Per: 10 * time.Minute}
	limitNewKey    = limit.Rule{Name: "new key", Max: 30, Per: time.Hour}
	limitRequests  = limit.Requests // of all programs of a space together
	limitExport    = limit.Rule{Name: "export", Max: 10, Per: time.Hour}
)
