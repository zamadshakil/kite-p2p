package main

import (
	"fmt"
	"github.com/zamadshakil/kite-p2p/internal/lab"
	"os"
)

func main() {
	if err := lab.Run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
