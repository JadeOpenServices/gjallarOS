package usbguardsource

import (
	"context"
	"fmt"
	"os"
	"regexp"
)

// InvocationLink is where systemd names the current run of usbguard.service.
// PID 1 writes it as root in a folder only root can change.
const InvocationLink = "/run/systemd/units/invocation:usbguard.service"

var invocationIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Instance names the running USBGuard daemon by its systemd invocation ID.
// USBGuard numbers devices again from the start after every restart, so a
// runtime ID means the same device only while this ID stays the same.
type Instance struct {
	// Link is InvocationLink; tests point it elsewhere.
	Link string
}

func (i Instance) Instance(context.Context) (string, error) {
	id, err := os.Readlink(i.Link)
	if err != nil {
		return "", fmt.Errorf("read the USBGuard run ID: %w", err)
	}
	if !invocationIDPattern.MatchString(id) {
		return "", fmt.Errorf("the USBGuard run ID is malformed")
	}
	return id, nil
}
