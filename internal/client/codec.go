package client

import (
	"bytes"
	"encoding/json"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// MaxRequestBytes is the largest request either client sends: the server's limit on a
// request body. The local client enforces it too, so a note that is accepted locally is
// never one that a server would turn away.
const MaxRequestBytes = 1 << 20

// encodeRequest builds the envelope both transports carry. nil args are sent as an
// empty object.
func encodeRequest(op string, meta api.Meta, args any) ([]byte, *api.Error) {
	rawArgs := json.RawMessage("{}")
	if args != nil {
		b, err := marshal(args)
		if err != nil {
			return nil, api.Errorf(api.CodeInternal, "cannot encode the arguments of %s: %v", op, err).
				Hint("this is a bug in %s: report it with the command that caused it", brand.Title)
		}
		if !bytes.Equal(b, []byte("null")) {
			rawArgs = b
		}
	}
	body, err := marshal(api.Request{Meta: meta, Args: rawArgs})
	if err != nil {
		return nil, api.Errorf(api.CodeInternal, "cannot encode the request for %s: %v", op, err).
			Hint("this is a bug in %s: report it with the command that caused it", brand.Title)
	}
	if len(body) > MaxRequestBytes {
		return nil, tooLarge(len(body))
	}
	return body, nil
}

func tooLarge(n int) *api.Error {
	return api.Errorf(api.CodeUsage, "the request is %d KiB; the limit is %d KiB", (n+1023)/1024, MaxRequestBytes/1024).
		Hint("shorten the text: keep long output in a file and name the file in the text")
}

// marshal encodes v without escaping <, > and &: the text is read by people and agents,
// never embedded in HTML.
func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// decodeResult fills result from an operation's JSON. Numbers that land in untyped
// fields (the rows of a query) keep their exact text instead of passing through float64.
func decodeResult(op string, raw json.RawMessage, result any) *api.Error {
	if result == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(result); err != nil {
		return api.Errorf(api.CodeInternal, "cannot read the result of %s: %v", op, err).
			Hint("the two ends may be different versions: compare %s on both", brand.Cmd("version"))
	}
	return nil
}
