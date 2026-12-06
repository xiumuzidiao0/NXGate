package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestDebouncedWriterCoalescesBurstsAndFlushesOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")

	var mu sync.Mutex
	counter := 0
	writer := NewDebouncedWriter(path, 0600, 80*time.Millisecond, func() ([]byte, error) {
		mu.Lock()
		v := counter
		mu.Unlock()
		return []byte(fmt.Sprintf(`{"count":%d}`, v)), nil
	})

	// Trigger 25 rapid updates inside one debounce window.
	for i := 1; i <= 25; i++ {
		mu.Lock()
		counter = i
		mu.Unlock()
		writer.MarkDirty()
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	if flushes := writer.FlushCount(); flushes != 1 {
		t.Fatalf("expected burst of 25 writes to coalesce into 1 flush, got %d", flushes)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read persisted file: %v", err)
	}
	if string(raw) != `{"count":25}` {
		t.Fatalf("expected latest state {\"count\":25}, got %q", string(raw))
	}
}

func TestDebouncedWriterSynchronousWhenDelayZero(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sync.json")
	val := "first"
	writer := NewDebouncedWriter(path, 0600, 0, func() ([]byte, error) {
		return []byte(val), nil
	})

	writer.MarkDirty()
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "first" {
		t.Fatalf("expected immediate sync write 'first', got %q (err=%v)", string(raw), err)
	}

	val = "second"
	writer.SetDelay(50 * time.Millisecond)
	writer.MarkDirty()
	if err := writer.Flush(); err != nil {
		t.Fatalf("explicit flush: %v", err)
	}
	raw, err = os.ReadFile(path)
	if err != nil || string(raw) != "second" {
		t.Fatalf("expected flushed 'second', got %q (err=%v)", string(raw), err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestDebouncedWriterTimerFiresNaturally(t *testing.T) {
	path := filepath.Join(t.TempDir(), "timed.json")
	writer := NewDebouncedWriter(path, 0600, 30*time.Millisecond, func() ([]byte, error) {
		return []byte("ok"), nil
	})
	defer writer.Close()

	writer.MarkDirty()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if writer.FlushCount() > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if writer.FlushCount() != 1 {
		t.Fatalf("expected timer flush count 1, got %d", writer.FlushCount())
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "ok" {
		t.Fatalf("expected 'ok', got %q (err=%v)", string(raw), err)
	}
}
