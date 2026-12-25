package buffertest

import (
	"context"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// hold is one reservation of a Memory.
type hold struct {
	by    string
	until time.Time
}

// open returns an item that is in the buffer and that the holder may change.
func (m *Memory) open(id int64, holder string) (*buffer.Item, error) {
	it, err := m.at(id)
	if err != nil {
		return nil, err
	}
	if !it.Open() {
		return nil, &buffer.SortedError{Item: *it}
	}
	if h, ok := m.held[id]; ok && h.by != holder && time.Now().Before(h.until) {
		return nil, &buffer.ReservedError{Item: *it, Until: h.until}
	}
	return it, nil
}

// Reserve implements buffer.Buffer.
func (m *Memory) Reserve(_ context.Context, id int64, holder string, d time.Duration) (buffer.Item, error) {
	if holder == "" {
		return buffer.Item{}, buffer.ErrHolder
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	it, err := m.open(id, holder)
	if err != nil {
		return buffer.Item{}, err
	}
	m.held[id] = hold{by: holder, until: time.Now().Add(d)}
	return *it, nil
}

// Release implements buffer.Buffer.
func (m *Memory) Release(_ context.Context, id int64, holder string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.held[id].by == holder {
		delete(m.held, id)
	}
	return nil
}
