// Package roothelper starts the installer's small root steps
// (gjallar-root-format, gjallar-root-disk) through sudo. Each step is one
// program from the installer's own store path. It gets one JSON request on
// stdin, so nothing it needs comes from a path or a file the installer
// session could change, and answers with one JSON value on stdout.
package roothelper

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/JadeOpenServices/gjallarOS/internal/capped"
	"github.com/JadeOpenServices/gjallarOS/internal/installer/installlog"
)

// The steps in the installer's own store path, set at build time
// (pkgs/gjallar-installer).
var (
	// Format is gjallar-root-format (L212).
	Format string
	// Disk is gjallar-root-disk (L213).
	Disk string
)

// sudo is the setuid wrapper, by absolute path and never through PATH.
const sudo = "/run/wrappers/bin/sudo"

// env is the whole environment sudo starts with. Nothing comes from the
// installer's session.
var env = []string{"PATH=/run/current-system/sw/bin", "LC_ALL=C"}

const (
	maxAnswer = 4096
	maxStderr = 4096
)

// Run starts helper as root with req as JSON on stdin and decodes its
// answer into res. The request may hold a passphrase: its JSON copy is
// cleared after the step ends. The caller checks the answer's content.
func Run(ctx context.Context, helper string, req, res any) error {
	if !strings.HasPrefix(helper, "/nix/store/") || filepath.Clean(helper) != helper {
		return fmt.Errorf("root step %q is not a store path: this installer was built without it", helper)
	}
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	defer clear(data)

	cmd := exec.CommandContext(ctx, sudo, "--", helper)
	cmd.Env = env
	stdout := &capped.Writer{Max: maxAnswer}
	stderr := &capped.Writer{Max: maxStderr}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(data), stdout, stderr
	if err := cmd.Run(); err != nil {
		if text := ErrorText(stderr.String()); text != "" {
			return errors.New(text)
		}
		return err
	}
	if stdout.Over() {
		return fmt.Errorf("answer is over %d bytes", maxAnswer)
	}
	dec := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(res); err != nil {
		return fmt.Errorf("read the answer: %w", err)
	}
	if dec.More() {
		return errors.New("the answer has more than one value")
	}
	return nil
}

// ErrorText is the last line a step wrote to stderr, as plain text of at
// most 200 characters: it can quote text read from the old disk, so
// terminal codes and other control characters are dropped.
func ErrorText(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	var b strings.Builder
	for _, r := range installlog.Clean(lines[len(lines)-1]) {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
		}
	}
	text := []rune(strings.TrimSpace(b.String()))
	if len(text) > 200 {
		text = append(text[:200], '…')
	}
	return string(text)
}
