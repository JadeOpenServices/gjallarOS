package controller

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/JadeOpenServices/gjallarOS/internal/usbtrust"
	"github.com/JadeOpenServices/gjallarOS/internal/usbtrust/broker"
)

const (
	runA = "0123456789abcdef0123456789abcdef"
	runB = "fedcba9876543210fedcba9876543210"
)

// runs returns the queued USBGuard run names one per call, then the last
// one forever.
type runs struct {
	ids []string
	err error
}

func (r *runs) Instance(context.Context) (string, error) {
	if r.err != nil {
		return "", r.err
	}
	id := r.ids[0]
	if len(r.ids) > 1 {
		r.ids = r.ids[1:]
	}
	return id, nil
}

var stalled = fmt.Errorf("list USBGuard devices: %w: context deadline exceeded", usbtrust.ErrListUnreadable)

// heldFixture is an armed broker with the stick on runtime ID 13 allowed
// once, under USBGuard run runA.
func heldFixture(t *testing.T) (*Controller, *sources, *runs, *[]usbtrust.Target, broker.Request) {
	t.Helper()
	c, s, implicit := armedFixture(t)
	r := &runs{ids: []string{runA}}
	c.Reader.Instance = r
	ctx := context.Background()
	if err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	policy, _, err := c.Policy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	request := broker.Request{Action: broker.ActionAllowOnce, RuntimeID: "13"}
	for _, d := range policy {
		if d.RuntimeID == "13" {
			request.Connection = d.Connection
		}
	}
	if _, err := c.Mutate(ctx, request); err != nil {
		t.Fatal(err)
	}
	if got := targets(t, c)["13"]; got != usbtrust.TargetAllow {
		t.Fatalf("stick not allowed once: %s", got)
	}
	return c, s, r, implicit, request
}

func TestStalledListKeepsAllowedDevices(t *testing.T) {
	c, s, _, _, _ := heldFixture(t)
	ctx := context.Background()
	var applied int
	c.Apply = func(context.Context, []usbtrust.Decision) error { applied++; return nil }
	s.observeErr = stalled
	for range 3 {
		if err := c.Reconcile(ctx); !errors.Is(err, ErrHeld) {
			t.Fatalf("stalled list not held: %v", err)
		}
	}
	if applied != 0 {
		t.Fatal("a held round changed devices")
	}
	s.observeErr = nil
	if got := targets(t, c)["13"]; got != usbtrust.TargetAllow {
		t.Fatalf("allow once lost after a stalled list: %s", got)
	}
}

func TestRestartedUSBGuardDropsChoices(t *testing.T) {
	c, _, r, implicit, _ := heldFixture(t)
	ctx := context.Background()
	*implicit = nil
	r.ids = []string{runB}
	if err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if got := targets(t, c)["13"]; got != usbtrust.TargetBlock {
		t.Fatalf("allow once carried over to a new USBGuard run: %s", got)
	}
	if len(*implicit) == 0 || (*implicit)[len(*implicit)-1] != usbtrust.TargetBlock {
		t.Fatalf("fallback not set again on the new run: %v", *implicit)
	}
}

func TestRestartedUSBGuardDuringStallIsNotHeld(t *testing.T) {
	c, s, r, _, _ := heldFixture(t)
	s.observeErr = stalled
	r.ids = []string{runB}
	if err := c.Reconcile(context.Background()); err == nil || errors.Is(err, ErrHeld) {
		t.Fatalf("stall on a new USBGuard run held: %v", err)
	}
	s.observeErr = nil
	if got := targets(t, c)["13"]; got != usbtrust.TargetBlock {
		t.Fatalf("allow once survived a restart: %s", got)
	}
}

func TestRestartBetweenRunReadsFails(t *testing.T) {
	c, s, r, _, _ := heldFixture(t)
	for _, observeErr := range []error{nil, stalled} {
		s.observeErr = observeErr
		r.ids = []string{runA, runB}
		if err := c.Reconcile(context.Background()); err == nil || errors.Is(err, ErrHeld) {
			t.Fatalf("restart during the list read accepted (list error %v): %v", observeErr, err)
		}
		r.ids = []string{runA}
	}
	s.observeErr = nil
	if got := targets(t, c)["13"]; got != usbtrust.TargetBlock {
		t.Fatalf("allow once survived a restart: %s", got)
	}
}

func TestTrustFailureDuringStallIsNotHeld(t *testing.T) {
	c, s, _, _, _ := heldFixture(t)
	s.observeErr = stalled
	s.trustError = errors.New("invalid signature")
	if err := c.Reconcile(context.Background()); err == nil || errors.Is(err, ErrHeld) {
		t.Fatalf("trust failure held: %v", err)
	}
}

func TestUnreadableRunIsNotHeld(t *testing.T) {
	c, s, r, _, _ := heldFixture(t)
	s.observeErr = stalled
	r.err = errors.New("no such file")
	if err := c.Reconcile(context.Background()); err == nil || errors.Is(err, ErrHeld) {
		t.Fatalf("stall without a readable USBGuard run held: %v", err)
	}
	s.observeErr, r.err = nil, nil
	if got := targets(t, c)["13"]; got != usbtrust.TargetBlock {
		t.Fatalf("allow once kept although the run was unknown: %s", got)
	}
}

func TestOtherListErrorsAreNotHeld(t *testing.T) {
	c, s, _, _, _ := heldFixture(t)
	s.observeErr = errors.New("parse USBGuard device list: bad rule")
	if err := c.Reconcile(context.Background()); err == nil || errors.Is(err, ErrHeld) {
		t.Fatalf("unparsable list held: %v", err)
	}
}

func TestStalledListInApply(t *testing.T) {
	c, _, _, _, _ := heldFixture(t)
	ctx := context.Background()
	c.Apply = func(context.Context, []usbtrust.Decision) error { return stalled }
	if err := c.Reconcile(ctx); !errors.Is(err, ErrHeld) {
		t.Fatalf("stalled list in Apply not held: %v", err)
	}
	c.Apply = func(context.Context, []usbtrust.Decision) error { return errors.New("allow-device 13: refused") }
	if err := c.Reconcile(ctx); err == nil || errors.Is(err, ErrHeld) {
		t.Fatalf("refused action held: %v", err)
	}
}

func TestStallWithoutBlockingFallbackIsNotHeld(t *testing.T) {
	c, s := fixture()
	c.Reader.Instance = &runs{ids: []string{runA}}
	ctx := context.Background()
	if err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	s.observeErr = stalled
	if err := c.Reconcile(ctx); err == nil || errors.Is(err, ErrHeld) {
		t.Fatalf("stall held while USBGuard allows unknown devices: %v", err)
	}
}
