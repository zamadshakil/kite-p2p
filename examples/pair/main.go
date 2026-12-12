// A local application using the same public API as two independent processes.
package main

import (
	"context"
	"fmt"
	kite "github.com/zamadshakil/kite-p2p"
	"log"
	"net/netip"
	"os"
	"time"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: pair ALICE_PIN BOB_PIN (alice and bob files in current directory)")
	}
	if e := example(); e != nil {
		log.Fatal(e)
	}
}
func example() error {
	a, e := kite.Load("alice", "bob.crt", os.Args[2], kite.Reconnect)
	if e != nil {
		return e
	}
	b, e := kite.Load("bob", "alice.crt", os.Args[1], kite.Reconnect)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	listener, e := b.Listen(netip.MustParseAddrPort("127.0.0.1:0"))
	if e != nil {
		return e
	}
	defer listener.Close()
	for range 2 {
		done := make(chan error, 1)
		go func() {
			r, err := listener.Accept(ctx)
			if err == nil {
				err = r.Receive(ctx, func(s kite.Snapshot) { fmt.Printf("displayed %q, saved %q\n", s.Value, s.Saved) })
			}
			done <- err
		}()
		w, err := a.Dial(ctx, listener.Addr())
		if err != nil {
			return err
		}
		fmt.Println("Resumed", w.Resumed())
		_, err = w.Preview(ctx, []byte("drag"))
		if err == nil {
			_, err = w.Commit(ctx, []byte("drop"))
		}
		w.Close()
		if err != nil {
			return err
		}
		if err = <-done; err != nil {
			return err
		}
	}
	return nil
}
