package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// WriteFileAtomic writes data to path via a unique sibling temporary file and atomic rename.
// Using os.CreateTemp prevents races when multiple writers or goroutines flush concurrently.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	if path == "" {
		return fmt.Errorf("empty target path")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// DebouncedWriter coalesces rapid bursts of state mutations into atomic file writes.
// When delay <= 0 (default), MarkDirty flushes synchronously for immediate durability and
// zero background timers in unit tests. Enable debouncing via SetDelay at runtime and call
// Flush/Close during graceful shutdown.
type DebouncedWriter struct {
	path   string
	perm   os.FileMode
	encode func() ([]byte, error)

	mu       sync.Mutex
	flushMu  sync.Mutex
	delay    time.Duration
	dirty    bool
	closed   bool
	timer    *time.Timer
	flushes  int64
	inFlight sync.WaitGroup
}

func NewDebouncedWriter(path string, perm os.FileMode, delay time.Duration, encode func() ([]byte, error)) *DebouncedWriter {
	return &DebouncedWriter{
		path:   path,
		perm:   perm,
		delay:  delay,
		encode: encode,
	}
}

// IsDebounced reports whether writes are currently coalesced asynchronously.
func (w *DebouncedWriter) IsDebounced() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.delay > 0 && !w.closed
}

// WriteDirect writes already-serialized bytes atomically without invoking encode.
// Used by callers that already hold their own state mutex when debouncing is disabled.
func (w *DebouncedWriter) WriteDirect(data []byte) error {
	w.flushMu.Lock()
	defer w.flushMu.Unlock()

	if err := WriteFileAtomic(w.path, data, w.perm); err != nil {
		return err
	}
	w.mu.Lock()
	w.dirty = false
	w.flushes++
	w.mu.Unlock()
	return nil
}

// SetDelay configures the write-coalescing window. Setting delay <= 0 switches back
// to immediate synchronous writes and flushes any pending dirty state.
func (w *DebouncedWriter) SetDelay(delay time.Duration) {
	if delay <= 0 {
		_ = w.Flush()
	}
	w.mu.Lock()
	w.delay = delay
	if delay <= 0 && w.timer != nil {
		if w.timer.Stop() {
			w.inFlight.Done()
		}
		w.timer = nil
	}
	w.mu.Unlock()
}

// MarkDirty records that state changed. When delay <= 0 it writes immediately;
// otherwise it schedules a single coalesced write after delay.
func (w *DebouncedWriter) MarkDirty() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.dirty = true
	delay := w.delay
	if delay <= 0 {
		w.mu.Unlock()
		_ = w.Flush()
		return
	}
	if w.timer == nil {
		w.inFlight.Add(1)
		w.timer = time.AfterFunc(delay, func() {
			defer w.inFlight.Done()
			w.mu.Lock()
			w.timer = nil
			w.mu.Unlock()
			_ = w.Flush()
		})
	}
	w.mu.Unlock()
}

// Flush immediately persists pending dirty state to disk. Safe for concurrent callers.
func (w *DebouncedWriter) Flush() error {
	w.flushMu.Lock()
	defer w.flushMu.Unlock()

	w.mu.Lock()
	if !w.dirty {
		w.mu.Unlock()
		return nil
	}
	if w.timer != nil {
		if w.timer.Stop() {
			w.inFlight.Done()
		}
		w.timer = nil
	}
	w.dirty = false
	w.mu.Unlock()

	if w.encode == nil {
		return nil
	}
	data, err := w.encode()
	if err != nil {
		return err
	}
	if err := WriteFileAtomic(w.path, data, w.perm); err != nil {
		// Restore dirty flag so a subsequent Flush can retry.
		w.mu.Lock()
		w.dirty = true
		w.mu.Unlock()
		return err
	}
	w.mu.Lock()
	w.flushes++
	w.mu.Unlock()
	return nil
}

// Close stops future debounced scheduling, flushes any pending dirty state,
// and waits for any scheduled timer callback to exit cleanly.
func (w *DebouncedWriter) Close() error {
	w.mu.Lock()
	w.closed = true
	if w.timer != nil {
		if w.timer.Stop() {
			w.inFlight.Done()
		}
		w.timer = nil
	}
	w.mu.Unlock()

	err := w.Flush()
	w.inFlight.Wait()
	return err
}

// FlushCount returns how many physical atomic writes have completed.
func (w *DebouncedWriter) FlushCount() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.flushes
}
