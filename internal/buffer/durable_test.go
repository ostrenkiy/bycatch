package buffer_test

import (
	"context"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/buffer/buffertest"
)

// What a note costs, which waits until it is on the disk:
//
//	go test ./internal/buffer -run '^$' -bench Note -benchtime 200x
func BenchmarkNote(b *testing.B) {
	buf := buffer.Open(newPath(b))
	defer buf.Close()
	n := buffer.Note{Title: "Fix the flaky login test", Why: "It failed 3 of 20 runs today", Actor: "a", Session: "s", At: buffertest.Start}
	if _, err := buf.Add(context.Background(), n); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := buf.Add(context.Background(), n); err != nil {
			b.Fatal(err)
		}
	}
}
