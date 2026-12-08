// Command gjallar-root-format makes the encrypted root of a fresh install
// (L212). It reads one request as JSON on stdin and writes the LUKS UUID and
// the key check for fixate-volume-key= as JSON on stdout. See
// internal/rootformat.
package main

import (
	"log"
	"os"

	"github.com/JadeOpenServices/gjallarOS/internal/rootformat"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 1 {
		log.Fatal("Usage: gjallar-root-format < request.json")
	}
	if os.Geteuid() != 0 {
		log.Fatal("gjallar-root-format runs as root")
	}
	// The caller's environment is not trusted: start from a fixed one, as
	// gjallar-move-helper does. cryptsetup gets its own fixed list too.
	os.Clearenv()
	os.Setenv("PATH", "/run/current-system/sw/bin")
	os.Setenv("LC_ALL", "C")
	if err := rootformat.Run(os.Stdin, os.Stdout); err != nil {
		log.Fatal(err)
	}
}
