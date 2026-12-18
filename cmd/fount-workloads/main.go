package main

import (
	"fmt"
	"os"

	"github.com/DoraTiger/fount-workloads/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "fount-workloads:", err)
		os.Exit(1)
	}
}
