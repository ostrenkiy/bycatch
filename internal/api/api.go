// Package api holds what the command line, the server and the inbox share: who calls, the envelope
// of a request, the one error type with its classes and exit codes, and the results that --json
// prints. It has no dependencies beyond the standard library and no behaviour of its own.
package api

import (
	"encoding/json"
	"fmt"
)

// Actor kinds.
const (
	KindPerson = "person"
	KindAgent  = "agent"
)

// Meta identifies who is calling. It comes from the environment (see internal/project)
// and is written on every note.
type Meta struct {
	Actor   string `json:"actor"`
	Kind    string `json:"kind"` // KindPerson or KindAgent
	Session string `json:"session"`
}

// Request and Response are the envelopes between a computer and a server.
type Request struct {
	Meta Meta            `json:"meta"`
	Args json.RawMessage `json:"args"`
}

type Response struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

// ---------------------------------------------------------------------------------------
// Errors and exit codes
// ---------------------------------------------------------------------------------------

// Code classifies an error. Each class has its own process exit code so that scripts and
// agents can branch without parsing text. An operation that fails changes nothing.
type Code string

const (
	CodeInternal     Code = "internal"     // unexpected failure
	CodeUsage        Code = "usage"        // bad arguments
	CodeNotFound     Code = "not_found"    // no such note or project
	CodeRefused      Code = "refused"      // refused, needs confirmation (a guard rail)
	CodeConflict     Code = "conflict"     // the current state does not allow it
	CodeUnauthorized Code = "unauthorized" // serve mode: missing or wrong bearer token
	CodeUnavailable  Code = "unavailable"  // store busy or server unreachable; safe to retry
)

// Process exit codes.
const (
	ExitOK       = 0
	ExitFailure  = 1 // internal, unauthorized, unavailable
	ExitUsage    = 2
	ExitNotFound = 3
	// 4 was that of the old task tracker for a likely duplicate.
	ExitRefused  = 5
	ExitConflict = 6
	ExitFindings = 7 // `groom --check` found something an agent can fix
)

// ExitCode maps an error class to its process exit code.
func (c Code) ExitCode() int {
	switch c {
	case CodeUsage:
		return ExitUsage
	case CodeNotFound:
		return ExitNotFound
	case CodeRefused:
		return ExitRefused
	case CodeConflict:
		return ExitConflict
	default:
		return ExitFailure
	}
}

// Error is the only error type that crosses the api boundary. Hints say what to do
// next, most useful first: each is a runnable command or one line of advice. A hint
// never suggests bypassing a guard as the first step.
type Error struct {
	Code      Code     `json:"code"`
	Message   string   `json:"message"`
	Hints     []string `json:"hints,omitempty"`
	Retryable bool     `json:"retryable,omitempty"` // true only for CodeUnavailable
}

func (e *Error) Error() string { return e.Message }

// Errorf builds an Error of the given class.
func Errorf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Retryable: code == CodeUnavailable}
}

// Hint returns e with one more hint appended.
func (e *Error) Hint(format string, args ...any) *Error {
	e.Hints = append(e.Hints, fmt.Sprintf(format, args...))
	return e
}

// AsError converts any error into an *Error, wrapping unknown ones as internal.
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	if e, ok := err.(*Error); ok {
		return e
	}
	return &Error{Code: CodeInternal, Message: err.Error()}
}

// ---------------------------------------------------------------------------------------
// Results of commands, typed here so that --json output is stable.
// ---------------------------------------------------------------------------------------

// InitAction is one path `init` looked at.
type InitAction struct {
	Path   string `json:"path"`
	Action string `json:"action"` // created, updated, unchanged, removed, skipped
	Note   string `json:"note,omitempty"`
}

type InitResult struct {
	Project string       `json:"project"`
	Root    string       `json:"root"`
	Actions []InitAction `json:"actions"`
	Next    []string     `json:"next,omitempty"` // what a person still has to do

	Homes *InitHomes `json:"homes,omitempty"` // where things go; absent when this run had nothing to say of it
}

// InitHomes is where the kinds of item go: what a run recorded, and what a person has yet to
// choose, with what the project uses and the advice that follows from it.
type InitHomes struct {
	Chosen    []InitHome   `json:"chosen,omitempty"`
	Undecided []string     `json:"undecided,omitempty"` // kinds without a home
	Found     []InitFound  `json:"found,omitempty"`
	Advice    []InitAdvice `json:"advice,omitempty"`
	Accept    string       `json:"accept,omitempty"` // the command that records all of the advice
	Choose    string       `json:"choose,omitempty"` // the form of the command for another choice
}

type InitHome struct {
	Kind string `json:"kind"`
	Home string `json:"home"`
	Note string `json:"note,omitempty"` // what the home lacks for the kind
}

type InitFound struct {
	What  string `json:"what"`
	Where string `json:"where,omitempty"`
}

type InitAdvice struct {
	Kind string `json:"kind"`
	Home string `json:"home"`
	Fit  string `json:"fit"` // good, fair or poor
	Why  string `json:"why"`
}

type VersionResult struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Schema  int    `json:"schema"`
}
