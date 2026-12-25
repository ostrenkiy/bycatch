// Package bench measures the latency the spec asks for: on a store of 10,000 tasks the
// commands prime, ready and claim --next, run as processes, each stay under 100 ms at the
// median. It drives the built binary through internal/bintest.
package bench

import (
	"testing"

	"github.com/ostrenkiy/bycatch/internal/bintest"
)

func TestMain(m *testing.M) { bintest.Main(m) }
