package rootprovision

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
	"github.com/JadeOpenServices/gjallarOS/internal/rootformat"
)

// formatter runs the root step that formats, checks and opens the root
// container (gjallar-root-format, L212).
type formatter interface {
	Format(context.Context, rootformat.Request) (rootformat.Result, error)
}

// FormatHelper is gjallar-root-format in the installer's own store path,
// set at build time (pkgs/gjallar-installer).
var FormatHelper string

// sudo is the setuid wrapper, by absolute path and never through PATH.
const sudo = "/run/wrappers/bin/sudo"

// formatEnv is the whole environment sudo starts with. Nothing comes from
// the installer's session.
var formatEnv = []string{"PATH=/run/current-system/sw/bin", "LC_ALL=C"}

const (
	maxFormatResult = 4096
	maxFormatStderr = 4096
)

type execFormatter struct{}

func (execFormatter) Format(ctx context.Context, req rootformat.Request) (rootformat.Result, error) {
	if !strings.HasPrefix(FormatHelper, "/nix/store/") || filepath.Clean(FormatHelper) != FormatHelper {
		return rootformat.Result{}, fmt.Errorf(
			"root format step %q is not a store path: this installer was built without it",
			FormatHelper,
		)
	}
	data, err := json.Marshal(req)
	if err != nil {
		return rootformat.Result{}, err
	}
	defer clear(data)

	cmd := exec.CommandContext(ctx, sudo, "--", FormatHelper)
	cmd.Env = formatEnv
	stdout := &capped.Writer{Max: maxFormatResult}
	stderr := &capped.Writer{Max: maxFormatStderr}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(data), stdout, stderr
	if err := cmd.Run(); err != nil {
		if text := formatError(stderr.String()); text != "" {
			return rootformat.Result{}, errors.New(text)
		}
		return rootformat.Result{}, err
	}
	if stdout.Over() {
		return rootformat.Result{}, fmt.Errorf("answer is over %d bytes", maxFormatResult)
	}
	var result rootformat.Result
	dec := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&result); err != nil {
		return rootformat.Result{}, fmt.Errorf("read the answer: %w", err)
	}
	if err := result.Check(); err != nil {
		return rootformat.Result{}, err
	}
	return result, nil
}

// formatError is the last line the step wrote to stderr, as plain text of
// at most 200 characters.
func formatError(stderr string) string {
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
