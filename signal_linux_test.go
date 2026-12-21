//go:build linux

package kite

import (
	"bytes"
	"context"
	"crypto/mldsa"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func awaitSignalWithin(t *testing.T, path string) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	type result struct {
		b   []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		b, err := awaitSignal(ctx, path)
		done <- result{b: b, err: err}
	}()
	select {
	case r := <-done:
		return r.b, r.err
	case <-ctx.Done():
		t.Fatalf("signal open did not observe the deadline: %v", ctx.Err())
		return nil, ctx.Err()
	}
}

func TestAwaitSignalRejectsSpecialFiles(t *testing.T) {
	t.Run("fifo", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "signal")
		if err := unix.Mkfifo(path, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := awaitSignalWithin(t, path); !errors.Is(err, errInvite) {
			t.Fatalf("FIFO was not rejected as an invalid invitation: %v", err)
		}
	})
	t.Run("symlink", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "target")
		link := filepath.Join(dir, "signal")
		if err := os.WriteFile(target, []byte("regular"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if _, err := awaitSignalWithin(t, link); !errors.Is(err, errInvite) {
			t.Fatalf("symlink was not rejected as an invalid invitation: %v", err)
		}
	})
}

func TestAwaitSignalReadsRegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signal")
	want := bytes.Repeat([]byte{'x'}, mldsa.MLDSA44SignatureSize+1)
	want[len(want)-1] = '}'
	if err := os.WriteFile(path, want, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := awaitSignalWithin(t, path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("regular signal changed: %v", err)
	}
}
