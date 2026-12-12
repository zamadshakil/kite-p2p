// A separate executable demonstrating the independently encoded TCP writer.
package main

import (
	"context"
	"fmt"
	"github.com/zamadshakil/kite-p2p/examples/tlswriter"
	"os"
	"time"
)

func main() {
	if len(os.Args) != 5 {
		fmt.Fprintln(os.Stderr, "usage: send IP:PORT LOCAL_PREFIX PEER.crt VERIFIED_DER_SHA256")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := tlswriter.Push(ctx, os.Args[1], os.Args[2], os.Args[3], os.Args[4], []byte("cursor 4,1"), []byte("cursor 4,2")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Preview 1 and commit 2 acknowledged.")
}
