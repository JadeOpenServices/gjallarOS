package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
)

// rootKeyCheckFile carries the fixate-volume-key= value for the encrypted
// root (L212). system/security/root-key-check.nix reads it and checks it
// again with the same pattern. Only fresh installs write it, so older
// installs keep booting as before.
const rootKeyCheckFile = "generated/root-key-check.json"

var rootKeyCheckPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type rootKeyCheck struct {
	KeyCheck string `json:"keyCheck"`
}

// writeRootKeyCheck writes the key check into the checkout the target
// builds from. An empty check (an unencrypted root) removes an old file, so
// a checkout reused from an earlier encrypted install cannot stop this boot.
// An old file is replaced, never followed, and a linked generated/ is
// refused.
func writeRootKeyCheck(repo, keyCheck string) error {
	path := filepath.Join(repo, rootKeyCheckFile)
	if keyCheck == "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("root key check: %w", err)
		}
		return nil
	}
	if !rootKeyCheckPattern.MatchString(keyCheck) {
		return fmt.Errorf("root key check is not 64 lowercase hex digits")
	}
	data, err := json.Marshal(rootKeyCheck{KeyCheck: keyCheck})
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.Mkdir(dir, 0o755); err != nil && !os.IsExist(err) {
		return fmt.Errorf("root key check: %w", err)
	}
	if info, err := os.Lstat(dir); err != nil {
		return fmt.Errorf("root key check: %w", err)
	} else if !info.IsDir() {
		return fmt.Errorf("root key check: %s is not a real folder", dir)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("root key check: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return fmt.Errorf("root key check: %w", err)
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		return fmt.Errorf("root key check: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return fmt.Errorf("root key check: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("root key check: %w", err)
	}
	return nil
}
