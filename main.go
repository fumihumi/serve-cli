package main

import (
	"fmt"
	"os"

	"github.com/fumihumi/serve/internal/serve"
)

func main() {
	if err := serve.Run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "serve:", err)
		os.Exit(1)
	}
}
