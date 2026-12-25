package client

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// released is the one form of a version that is believed. What a server or a page answers comes before an
// agent, so nothing else of it is passed on.
var released = regexp.MustCompile(`^v(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})\.(0|[1-9][0-9]{0,3})$`)

// Released reports whether a version is one of a release, and no build in between.
func Released(version string) bool { return released.MatchString(version) }

// Version is what the server said it runs, or empty.
func (h *HTTP) Version() string { return h.version }

func (h *HTTP) heard(resp *http.Response) {
	if v := resp.Header.Get(brand.VersionHeader); Released(v) {
		h.version = v
	}
}

// Newest reads which version the install script at an address installs. The request says nothing
// about this computer or its version.
func Newest(ctx context.Context, script string, timeout time.Duration) (string, error) {
	hc := newHTTPClient(timeout)
	defer hc.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, script, nil)
	if err != nil {
		return "", api.Errorf(api.CodeInternal, "the address of the downloads is wrong: %v", err)
	}
	req.Header.Set("User-Agent", brand.Name)
	resp, err := hc.Do(req)
	if err != nil {
		return "", api.Errorf(api.CodeUnavailable, "the download page did not answer").Hint("look at the connection and try again")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		// It says so in its first lines.
		lines := bufio.NewScanner(io.LimitReader(resp.Body, 1<<10))
		for lines.Scan() {
			after, ok := strings.CutPrefix(lines.Text(), "# Installs "+brand.Title+" ")
			if version, _, _ := strings.Cut(after, " "); ok && Released(version) {
				return version, nil
			}
		}
	}
	return "", api.Errorf(api.CodeUnavailable, "the download page does not say which version is the newest").Hint("try again later")
}
