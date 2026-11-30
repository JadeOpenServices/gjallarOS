package usbguardsource

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/JadeOpenServices/gjallarOS/internal/usbtrust"
)

// stalledRunner times out on list-devices and records every other call.
type stalledRunner struct{ actions [][]string }

func (r *stalledRunner) Output(_ context.Context, _ string, args ...string) ([]byte, error) {
	if args[0] == "list-devices" {
		return nil, context.DeadlineExceeded
	}
	r.actions = append(r.actions, append([]string(nil), args...))
	return nil, nil
}

// L214, Q350: a list-devices timeout must not issue block-device.
func TestStalledListIssuesNoDeviceAction(t *testing.T) {
	r := &stalledRunner{}
	s := LiveSource{Runner: r, Binary: "usbguard"}
	for _, target := range []usbtrust.Target{usbtrust.TargetBlock, usbtrust.TargetAllow} {
		err := s.Apply(context.Background(), planFor(t, stickLine, target))
		if !errors.Is(err, usbtrust.ErrListUnreadable) {
			t.Fatalf("%s plan: stalled list not marked unreadable: %v", target, err)
		}
	}
	if _, err := s.Observed(context.Background()); !errors.Is(err, usbtrust.ErrListUnreadable) {
		t.Fatalf("stalled list in Observed not marked unreadable: %v", err)
	}
	if len(r.actions) != 0 {
		t.Fatalf("device action during a stalled list: %v", r.actions)
	}
}

func TestUnparsableListIsNotUnreadable(t *testing.T) {
	r := &scriptedRunner{listings: []string{"9: block hash \"no-id\""}}
	s := LiveSource{Runner: r, Binary: "usbguard"}
	if _, err := s.Observed(context.Background()); err == nil || errors.Is(err, usbtrust.ErrListUnreadable) {
		t.Fatalf("unparsable list: %v", err)
	}
}

func TestInstanceReadsRunID(t *testing.T) {
	const id = "0123456789abcdef0123456789abcdef"
	dir := t.TempDir()
	link := filepath.Join(dir, "invocation:usbguard.service")
	if err := os.Symlink(id, link); err != nil {
		t.Fatal(err)
	}
	got, err := (Instance{Link: link}).Instance(context.Background())
	if err != nil || got != id {
		t.Fatalf("run ID %q, %v", got, err)
	}
}

func TestInstanceRefusesOtherFiles(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]func(string) error{
		"missing": func(string) error { return nil },
		"upper case": func(p string) error {
			return os.Symlink("0123456789ABCDEF0123456789ABCDEF", p)
		},
		"short": func(p string) error { return os.Symlink("0123456789abcdef", p) },
		"newline": func(p string) error {
			return os.Symlink("0123456789abcdef0123456789abcdef\n", p)
		},
		"path": func(p string) error {
			return os.Symlink("/run/0123456789abcdef0123456789abcdef", p)
		},
		"plain file": func(p string) error {
			return os.WriteFile(p, []byte("0123456789abcdef0123456789abcdef"), 0o644)
		},
		"fifo":   func(p string) error { return syscall.Mkfifo(p, 0o644) },
		"folder": func(p string) error { return os.Mkdir(p, 0o755) },
	}
	for name, plant := range cases {
		link := filepath.Join(dir, name)
		if err := plant(link); err != nil {
			t.Fatal(err)
		}
		if id, err := (Instance{Link: link}).Instance(context.Background()); err == nil {
			t.Errorf("%s accepted as run ID %q", name, id)
		}
	}
}
