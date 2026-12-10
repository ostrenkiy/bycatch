// Package client is how the command line reaches the core. There are two
// implementations with one behaviour: Local runs the core in this process against the
// SQLite file, and HTTP posts the same request to `serve`. Both carry arguments and
// results as JSON, so anything that works in one mode works in the other.
package client

import "context"

// Client runs operations.
type Client interface {
	// Call runs one operation. args is an api.*Args value and result points to the
	// matching api.*Result. A failure is always an *api.Error.
	Call(ctx context.Context, op string, args, result any) error

	// Close releases the store or the connection.
	Close() error
}
