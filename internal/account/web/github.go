package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/account"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// ServiceGitHub is the name of GitHub in invitations and identities.
const ServiceGitHub = "github"

// GitHub signs people in with an OAuth app. It asks for no right at all: what comes back is the
// public profile, and the token that read it is forgotten with the request.
type GitHub struct {
	ClientID     string
	ClientSecret string

	// Web and API are the addresses of GitHub; empty means the public one. Tests put a
	// made-up GitHub there.
	Web, API string

	// Client makes the requests. nil is one with a time limit.
	Client *http.Client
}

func (g GitHub) web() string { return cmpOr(g.Web, "https://github.com") }
func (g GitHub) api() string { return cmpOr(g.API, "https://api.github.com") }

func cmpOr(a, b string) string {
	if a != "" {
		return strings.TrimSuffix(a, "/")
	}
	return b
}

// start is the address that asks the person at GitHub.
func (g GitHub) start(state, challenge, back string) string {
	return g.web() + "/login/oauth/authorize?" + url.Values{
		"client_id":             {g.ClientID},
		"redirect_uri":          {back},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}.Encode()
}

// finish turns the code GitHub sent back into the person. Its errors never hold the code, the
// token or the secret.
func (g GitHub) finish(ctx context.Context, code, verifier, back string) (account.Identity, error) {
	form := url.Values{
		"client_id":     {g.ClientID},
		"client_secret": {g.ClientSecret},
		"code":          {code},
		"code_verifier": {verifier},
		"redirect_uri":  {back},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.web()+"/login/oauth/access_token", strings.NewReader(form.Encode()))
	if err != nil {
		return account.Identity{}, errors.New("the address of the sign-in service cannot be used")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var token struct {
		AccessToken string `json:"access_token"`
		Error       string `json:"error"`
	}
	// GitHub says no to a code with status 200 and an error in the answer.
	if err := g.ask(req, &token); err != nil {
		return account.Identity{}, fmt.Errorf("asking for the token: %w", err)
	}
	if token.AccessToken == "" {
		return account.Identity{}, fmt.Errorf("asking for the token: the answer was %s", strconv.QuoteToASCII(cut(token.Error, 60)))
	}

	req, err = http.NewRequestWithContext(ctx, http.MethodGet, g.api()+"/user", nil)
	if err != nil {
		return account.Identity{}, errors.New("the address of the sign-in service cannot be used")
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	var user struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if err := g.ask(req, &user); err != nil {
		return account.Identity{}, fmt.Errorf("asking who it is: %w", err)
	}
	if user.ID <= 0 || user.Login == "" {
		return account.Identity{}, errors.New("asking who it is: the answer names nobody")
	}
	return account.Identity{Service: ServiceGitHub, Subject: strconv.FormatInt(user.ID, 10), Name: user.Login}, nil
}

func (g GitHub) ask(req *http.Request, into any) error {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", brand.Title)
	c := http.Client{Timeout: 10 * time.Second}
	if g.Client != nil {
		c = *g.Client
	}
	// The request carries a secret, which goes to no other address.
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // without the address
		}
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the answer had status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(into); err != nil {
		return errors.New("the answer was no JSON")
	}
	return nil
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
