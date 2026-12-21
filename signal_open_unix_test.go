//go:build unix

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

func TestAwaitSignalRejectsFIFOWithoutBlocking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signal")
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := awaitSignal(context.Background(), path)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, errInvite) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		// Release a regressed blocking open before failing the test.
		if fd, err := unix.Open(path, unix.O_WRONLY|unix.O_NONBLOCK, 0); err == nil {
			_ = unix.Close(fd)
		}
		t.Fatal("FIFO blocked signal validation")
	}
}

func TestAwaitSignalRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, completeSignal(), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "signal")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := awaitSignal(context.Background(), path); err == nil {
		t.Fatal("symlink signal accepted")
	}
}

func TestAwaitSignalReadsRegularFile(t *testing.T) {
	want := completeSignal()
	path := filepath.Join(t.TempDir(), "signal")
	if err := os.WriteFile(path, want, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := awaitSignal(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("regular signal changed")
	}
}

func completeSignal() []byte {
	b := make([]byte, mldsa.MLDSA44SignatureSize+1)
	b[len(b)-1] = '}'
	return b
}
