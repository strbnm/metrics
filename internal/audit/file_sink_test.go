package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFileSink_WritesEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")

	sink, err := NewFileSink(path)
	require.NoError(t, err)

	ev1 := NewEvent([]string{"Alloc"}, "192.168.0.42")
	ev2 := NewEvent([]string{"PollCount", "Frees"}, "10.0.0.1")

	require.NoError(t, sink.Sink(ev1))
	require.NoError(t, sink.Sink(ev2))
	require.NoError(t, sink.Close())

	// Каждое событие — отдельная строка JSONL
	data, err := os.ReadFile(path)
	require.NoError(t, err)

	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	require.Len(t, lines, 2)

	var got Event
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &got))
	assert.Equal(t, ev1, got)

	require.NoError(t, json.Unmarshal([]byte(lines[1]), &got))
	assert.Equal(t, ev2, got)
}

func TestFileSink_AppendsToExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")

	sink, err := NewFileSink(path)
	require.NoError(t, err)
	ev := NewEvent([]string{"Alloc"}, "192.168.0.42")
	require.NoError(t, sink.Sink(ev))
	require.NoError(t, sink.Close())

	// Повторное открытие дозаписывает в конец, а не перезаписывает файл
	sink, err = NewFileSink(path)
	require.NoError(t, err)
	require.NoError(t, sink.Sink(ev))
	require.NoError(t, sink.Close())

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Len(t, strings.Split(strings.TrimSpace(string(data)), "\n"), 2)
}

func TestFileSink_ConcurrentWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")

	sink, err := NewFileSink(path)
	require.NoError(t, err)

	const n = 50
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// assert (не require): FailNow из неглавной горутины запрещён
			assert.NoError(t, sink.Sink(NewEvent([]string{"Alloc"}, "127.0.0.1")))
		}()
	}
	wg.Wait()
	require.NoError(t, sink.Close())

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Len(t, strings.Split(strings.TrimSpace(string(data)), "\n"), n)
}

func TestFileSink_InvalidPath(t *testing.T) {
	_, err := NewFileSink(filepath.Join(t.TempDir(), "no-such-dir", "audit.jsonl"))
	require.Error(t, err)
}
