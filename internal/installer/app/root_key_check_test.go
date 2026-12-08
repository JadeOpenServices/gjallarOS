package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

const testRootKeyCheck = "2d87b51188d34bd68af9140706c0b69b31e41feaababfd7794a3ae51c75ab12e"

func TestWriteRootKeyCheck(t *testing.T) {
	repo := t.TempDir()
	if err := writeRootKeyCheck(repo, testRootKeyCheck); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(repo, rootKeyCheckFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"keyCheck":"`+testRootKeyCheck+`"}`+"\n" {
		t.Fatalf("file = %q", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %v", info.Mode())
	}

	// A rerun replaces the old value.
	other := strings.Repeat("ab", 32)
	if err := writeRootKeyCheck(repo, other); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), other) {
		t.Fatalf("file = %q", data)
	}

	// An unencrypted root removes it.
	if err := writeRootKeyCheck(repo, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("file left after an unencrypted install: %v", err)
	}
	if err := writeRootKeyCheck(repo, ""); err != nil {
		t.Fatalf("no file to remove: %v", err)
	}
}

func TestWriteRootKeyCheckRefusesBadValues(t *testing.T) {
	for _, value := range []string{
		strings.ToUpper(testRootKeyCheck),
		testRootKeyCheck[:63],
		testRootKeyCheck + "0",
		testRootKeyCheck[:62] + "\n0",
		`0"}` + testRootKeyCheck[:61],
	} {
		repo := t.TempDir()
		if err := writeRootKeyCheck(repo, value); err == nil {
			t.Errorf("%q: written", value)
		}
		if _, err := os.Lstat(filepath.Join(repo, rootKeyCheckFile)); !os.IsNotExist(err) {
			t.Errorf("%q: file exists", value)
		}
	}
}

// A link or FIFO planted at the file is replaced, never written through,
// and a linked generated/ folder is refused (root-access loophole pass).
func TestWriteRootKeyCheckPlantedFiles(t *testing.T) {
	outside := t.TempDir()
	victim := filepath.Join(outside, "victim")
	if err := os.WriteFile(victim, []byte("keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, "generated"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(repo, rootKeyCheckFile)
	if err := os.Symlink(victim, path); err != nil {
		t.Fatal(err)
	}
	if err := writeRootKeyCheck(repo, testRootKeyCheck); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("planted link not replaced: %v %v", info, err)
	}
	if data, _ := os.ReadFile(victim); string(data) != "keep\n" {
		t.Fatalf("written through the link: %q", data)
	}

	// An empty check removes the link itself, not its target.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, path); err != nil {
		t.Fatal(err)
	}
	if err := writeRootKeyCheck(repo, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(victim); err != nil {
		t.Fatalf("link target removed: %v", err)
	}

	fifoRepo := t.TempDir()
	if err := os.Mkdir(filepath.Join(fifoRepo, "generated"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(filepath.Join(fifoRepo, rootKeyCheckFile), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeRootKeyCheck(fifoRepo, testRootKeyCheck); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(filepath.Join(fifoRepo, rootKeyCheckFile)); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("planted FIFO not replaced: %v %v", info, err)
	}

	linkedRepo := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linkedRepo, "generated")); err != nil {
		t.Fatal(err)
	}
	if err := writeRootKeyCheck(linkedRepo, testRootKeyCheck); err == nil {
		t.Fatal("wrote into a linked generated/")
	}
	if _, err := os.Lstat(filepath.Join(outside, "root-key-check.json")); !os.IsNotExist(err) {
		t.Fatalf("file created through the linked folder: %v", err)
	}
}
