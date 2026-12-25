package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// try does with the keys what the machine does, and what somebody would do who took the machine over.
func (s setup) try(ctx context.Context, place, region string, add, read appKey) error {
	do := func(k appKey, method, path, body string) (int, http.Header, string, error) {
		req, err := http.NewRequestWithContext(ctx, method, place+path, strings.NewReader(body))
		if err != nil {
			return 0, nil, "", err
		}
		sign(req, k, region, []byte(body), time.Now())
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, "", err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return resp.StatusCode, resp.Header, string(data), err
	}
	const name, text = "/try/storage", "A try of the storage. It goes away by itself."

	// A new key can take some seconds until every machine there knows it.
	var status int
	var head http.Header
	var err error
	for range 10 {
		if status, head, _, err = do(add, http.MethodPut, name, text); err != nil || status == http.StatusOK {
			break
		}
		time.Sleep(s.wait)
	}
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("the key for the machine cannot add a copy (%d)", status)
	}
	version := head.Get("X-Amz-Version-Id")
	if version == "" {
		return fmt.Errorf("the storage keeps no versions, so a copy could be overwritten")
	}
	old := name + "?versionId=" + url.QueryEscape(version)

	for _, no := range []struct{ what, method, path, body string }{
		{"read a copy", http.MethodGet, name, ""},
		{"list the copies", http.MethodGet, "?list-type=2", ""},
		{"delete a copy for good", http.MethodDelete, old, ""},
		{"switch the versions off", http.MethodPut, "?versioning", `<VersioningConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Status>Suspended</Status></VersioningConfiguration>`},
	} {
		status, _, _, err := do(add, no.method, no.path, no.body)
		if err != nil {
			return err
		}
		// Any other failure, such as "not found", would not show that it is forbidden.
		if status != http.StatusForbidden && status != http.StatusUnauthorized {
			return fmt.Errorf("the key for the machine is not kept from this: %s (%d)", no.what, status)
		}
	}
	// These it may do: a new version in front, and a mark that hides the file. The old one has to stay.
	if _, _, _, err := do(add, http.MethodPut, name, "something else"); err != nil {
		return err
	}
	if _, _, _, err := do(add, http.MethodDelete, name, ""); err != nil {
		return err
	}
	for range 10 {
		var got string
		if status, _, got, err = do(read, http.MethodGet, old, ""); err != nil {
			return err
		}
		if status == http.StatusOK {
			if got != text {
				return fmt.Errorf("the first version of a copy was changed")
			}
			break
		}
		time.Sleep(s.wait)
	}
	if status != http.StatusOK {
		return fmt.Errorf("the key for reading cannot get the first version of an overwritten copy (%d)", status)
	}
	if status, _, list, err := do(read, http.MethodGet, "?versions", ""); err != nil || status != http.StatusOK || !strings.Contains(list, strings.TrimPrefix(name, "/")) {
		return fmt.Errorf("the key for reading cannot list the copies (%d, %v)", status, err)
	}
	if status, _, _, err := do(read, http.MethodPut, name, "x"); err != nil || status != http.StatusForbidden && status != http.StatusUnauthorized {
		return fmt.Errorf("the key for reading can write (%d, %v)", status, err)
	}
	return nil
}

// sign puts the signature of AWS, version 4, on a request, which storages with the S3 protocol ask for.
func sign(req *http.Request, k appKey, region string, body []byte, now time.Time) {
	day, at := now.UTC().Format("20060102"), now.UTC().Format("20060102T150405Z")
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	req.Header.Set("X-Amz-Date", at)
	req.Header.Set("X-Amz-Content-Sha256", hash)
	const names = "host;x-amz-content-sha256;x-amz-date"
	var c bytes.Buffer
	fmt.Fprintf(&c, "%s\n%s\n%s\nhost:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n\n%s\n%s",
		req.Method, req.URL.EscapedPath(), strings.ReplaceAll(req.URL.Query().Encode(), "+", "%20"), req.URL.Host, hash, at, names, hash)
	whole := sha256.Sum256(c.Bytes())
	scope := day + "/" + region + "/s3/aws4_request"
	mac := func(key []byte, text string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(text))
		return h.Sum(nil)
	}
	key := mac(mac(mac(mac([]byte("AWS4"+k.Key), day), region), "s3"), "aws4_request")
	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s,SignedHeaders=%s,Signature=%s", k.ID, scope, names,
		hex.EncodeToString(mac(key, "AWS4-HMAC-SHA256\n"+at+"\n"+scope+"\n"+hex.EncodeToString(whole[:])))))
}
