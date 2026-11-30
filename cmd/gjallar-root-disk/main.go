// Command gjallar-root-disk writes the partition table of a fresh install
// and clears the EFI partition after a failed install (L213). It reads one
// request as JSON on stdin and works only on the disk the user confirmed.
// See internal/rootdisk.
package main

import (
	"log"
	"os"

	"github.com/JadeOpenServices/gjallarOS/internal/rootdisk"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 1 {
		log.Fatal("Usage: gjallar-root-disk < request.json")
	}
	if os.Geteuid() != 0 {
		log.Fatal("gjallar-root-disk runs as root")
	}
	// The caller's environment is not trusted: start from a fixed one. The
	// tools get their own fixed list too. LOCK_BLOCK_DEVICE stays unset, so
	// wipefs and sgdisk do not try to take the lock this program holds.
	os.Clearenv()
	os.Setenv("PATH", "/run/current-system/sw/bin")
	os.Setenv("LC_ALL", "C")
	if err := rootdisk.Run(os.Stdin, os.Stdout); err != nil {
		log.Fatal(err)
	}
}
