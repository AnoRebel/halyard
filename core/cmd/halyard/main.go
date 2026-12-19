// Command halyard is the Halyard CLI and daemon.
package main

import (
	"fmt"
	"os"

	"github.com/AnoRebel/halyard/core/pkg/version"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version.Version)
		return
	}
	fmt.Fprintln(os.Stderr, "halyard: no commands implemented yet")
	os.Exit(2)
}
