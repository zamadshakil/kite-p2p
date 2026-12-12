package main

import (
	"fmt"
	kite "github.com/zamadshakil/kite-p2p"
	"os"
)

func main() {
	if err := kite.Run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
