// Package client is the line to a server: it posts one operation of an inbox at a time, as JSON,
// and gives back the result or the error. Without a server the inbox is a file on this computer
// (package buffer), and nothing here is used.
package client

import "context"

// Client runs operations on a server.
type Client interface {
	// Call runs one operation. args and result are read and written as JSON. A failure is
	// always an *api.Error.
	Call(ctx context.Context, op string, args, result any) error

	// Close releases the connection.
	Close() error
}
