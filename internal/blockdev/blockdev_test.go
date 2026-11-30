package blockdev

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// Open is where a root step opens a path from its caller. A link, a FIFO,
// a plain file or a character device planted at that path must never be
// opened as a disk (root-access loophole pass, L212/L213).
func TestOpenRefusesPlantedFiles(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "fifo")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	linkToFile := filepath.Join(dir, "link-file")
	if err := os.Symlink(plain, linkToFile); err != nil {
		t.Fatal(err)
	}
	linkToDev := filepath.Join(dir, "link-dev")
	if err := os.Symlink("/dev/null", linkToDev); err != nil {
		t.Fatal(err)
	}
	paths := []string{plain, fifo, linkToFile, linkToDev, "/dev/null", filepath.Join(dir, "missing")}
	for _, mode := range []int{unix.O_RDONLY, unix.O_RDWR} {
		for _, path := range paths {
			if d, err := Open(path, mode); err == nil {
				d.Close()
				t.Errorf("%s (mode %d): opened as a disk", path, mode)
			}
		}
	}
}

// The disk of a partition is found through the partition's sysfs link and
// "..". filepath.Join would drop the ".." before the kernel follows the
// link and so read the wrong folder.
func TestParentDevNameFollowsTheLinkFirst(t *testing.T) {
	root := t.TempDir()
	old := SysDevBlock
	t.Cleanup(func() { SysDevBlock = old })
	SysDevBlock = filepath.Join(root, "dev", "block")

	disk := filepath.Join(root, "devices", "pci", "block", "vda")
	part := filepath.Join(disk, "vda2")
	for _, dir := range []string{SysDevBlock, part} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(disk, "dev"), "253:0\n")
	write(filepath.Join(part, "dev"), "253:2\n")
	write(filepath.Join(part, "partition"), "2\n")
	// A decoy where a lexical ".." would land.
	write(filepath.Join(SysDevBlock, "dev"), "8:0\n")
	if err := os.Symlink("../../devices/pci/block/vda/vda2", filepath.Join(SysDevBlock, "253:2")); err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d := Device{File: f, Rdev: unix.Mkdev(253, 2)}
	if !d.IsPartition() {
		t.Fatal("the partition is not seen as one")
	}
	got, err := d.ParentDevName()
	if err != nil {
		t.Fatal(err)
	}
	if got != "253:0" {
		t.Fatalf("parent = %q, want 253:0", got)
	}
}

func TestLastLineDropsControlCharacters(t *testing.T) {
	got := LastLine("first\nDevice \x1b[31mbusy\x07\n")
	if got != "Device [31mbusy" {
		t.Fatalf("got %q", got)
	}
	if long := LastLine(strings.Repeat("a", 300)); len([]rune(long)) != 201 {
		t.Fatalf("long line kept %d runes", len([]rune(long)))
	}
}
