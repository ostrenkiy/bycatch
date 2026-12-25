package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// UpdateAskedFile is the file in the data directory whose change asks for an update. The server
// has no rights to install anything. Whoever runs it lets something with those rights watch the
// file; deploy/server-update.sh sets that up.
const UpdateAskedFile = "update-asked"

// askAgain is how long one ask counts. The service that watches is started once in that time at
// most, however often somebody with the key calls.
const askAgain = 20 * time.Second

// Updates lets a release say that there is a new version:
//
//	POST /update   Authorization: Bearer <key>   ask for an update
//	GET  /update                                 only look
//
// Both answer {"version":"v1.2.3"}, the version that runs, so that the caller can see the new
// one arrive. The key opens nothing else, and the keys of the inbox do not open this. A request
// carries nothing: which version is installed, and from where, is decided on the server.
type Updates struct {
	Key     string
	Version string
	DataDir string
}

// LoadUpdateKey reads the key from a file that holds nothing else.
func LoadUpdateKey(file string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", api.Errorf(api.CodeUsage, "cannot read the update key %s: %v", file, unwrapPath(err)).
			Hint("write one long random key into it, and let the user of the server read it")
	}
	key := strings.TrimSpace(string(data))
	if err := checkToken(key); err != nil {
		e := api.AsError(err)
		e.Message = file + ": " + e.Message
		return "", e
	}
	return key, nil
}

func (u *Updates) handler(logf func(string, ...any)) http.HandlerFunc {
	want := sha256.Sum256([]byte(u.Key))
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, got, _ := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
		sum := sha256.Sum256([]byte(strings.TrimSpace(got)))
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(sum[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, api.Errorf(api.CodeUnauthorized, "this needs the update key of the server").
				Hint("send the header Authorization: Bearer KEY; a key of the inbox does not open it"))
			return
		}
		status := http.StatusOK
		switch r.Method {
		case http.MethodGet:
		case http.MethodPost:
			if err := u.ask(time.Now()); err != nil {
				logf("cannot ask for an update: %v", err)
				writeError(w, http.StatusInternalServerError, api.Errorf(api.CodeInternal, "the server could not pass the request on").
					Hint("tell whoever runs the server that its data directory cannot be written"))
				return
			}
			status = http.StatusAccepted
		default:
			w.Header().Set("Allow", "GET, POST")
			writeError(w, http.StatusMethodNotAllowed, api.Errorf(api.CodeUsage, "%s is not allowed here", r.Method).
				Hint("POST asks for an update, GET says which version runs"))
			return
		}
		setJSONHeaders(w)
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(struct {
			Version string `json:"version"`
		}{u.Version})
	}
}

func (u *Updates) ask(now time.Time) error {
	path := filepath.Join(u.DataDir, UpdateAskedFile)
	info, err := os.Stat(path)
	if err == nil && now.Sub(info.ModTime()).Abs() < askAgain {
		return nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.WriteFile(path, []byte(now.UTC().Format(time.RFC3339)+"\n"), 0o600)
}
