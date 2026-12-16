package cache

import (
	"context"
	"sync"
	"time"
)

// Memory adalah Store di memori untuk test. Tidak dipakai di produksi karena
// isinya tidak dibagi antarinstance: invalidasi di satu instance tidak
// menghapus cache di instance lain.
type Memory struct {
	mu   sync.Mutex
	vals map[string]memEntry
	sets map[string]map[string]struct{}
	now  func() time.Time
	// Fail, bila diisi, dikembalikan oleh semua operasi untuk meniru Redis mati.
	Fail error
}

type memEntry struct {
	val []byte
	exp time.Time
}

func NewMemory() *Memory {
	return &Memory{vals: map[string]memEntry{}, sets: map[string]map[string]struct{}{}, now: time.Now}
}

// SetNow mengganti jam yang dipakai untuk kedaluwarsa, untuk test.
func (m *Memory) SetNow(now func() time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
}

// Has memeriksa apakah kunci ada dan belum kedaluwarsa.
func (m *Memory) Has(key string) bool {
	_, err := m.Get(context.Background(), key)
	return err == nil
}

func (m *Memory) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail != nil {
		return nil, m.Fail
	}
	e, ok := m.vals[key]
	if !ok || !m.now().Before(e.exp) {
		delete(m.vals, key)
		return nil, ErrMiss
	}
	return append([]byte(nil), e.val...), nil
}

func (m *Memory) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail != nil {
		return m.Fail
	}
	m.vals[key] = memEntry{val: append([]byte(nil), val...), exp: m.now().Add(ttl)}
	return nil
}

func (m *Memory) Del(_ context.Context, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail != nil {
		return m.Fail
	}
	for _, k := range keys {
		delete(m.vals, k)
	}
	return nil
}

func (m *Memory) AddToSet(_ context.Context, set, member string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail != nil {
		return m.Fail
	}
	if m.sets[set] == nil {
		m.sets[set] = map[string]struct{}{}
	}
	m.sets[set][member] = struct{}{}
	return nil
}

func (m *Memory) TakeSet(_ context.Context, set string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail != nil {
		return nil, m.Fail
	}
	var out []string
	for k := range m.sets[set] {
		out = append(out, k)
	}
	delete(m.sets, set)
	return out, nil
}
