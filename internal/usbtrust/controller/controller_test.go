package controller

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JadeOpenServices/gjallarOS/internal/usbtrust"
	"github.com/JadeOpenServices/gjallarOS/internal/usbtrust/broker"
	"github.com/JadeOpenServices/gjallarOS/internal/usbtrust/oddcsource"
	"github.com/JadeOpenServices/gjallarOS/internal/usbtrust/readmodel"
	"github.com/JadeOpenServices/gjallarOS/internal/usbtrust/roothub"
)

type sources struct {
	resolved   map[string]any
	observed   []usbtrust.ObservedDevice
	doc        *usbtrust.Document
	trustError error
	observeErr error
}

func (s *sources) Resolved(context.Context) (map[string]any, error) { return s.resolved, nil }
func (s *sources) Observed(context.Context) ([]usbtrust.ObservedDevice, error) {
	return s.observed, s.observeErr
}
func (s *sources) Trusted(context.Context) (*usbtrust.Document, error) { return s.doc, s.trustError }

func fixture() (*Controller, *sources) {
	s := &sources{observed: []usbtrust.ObservedDevice{{RuntimeID: "12", Identity: usbtrust.Identity{VIDPID: "1234:5678", Hash: "synthetic", Port: "1-2", Interfaces: []string{"08:06:50"}}}}}
	c := &Controller{Reader: readmodel.Reader{Resolved: s, Observations: s, Trust: s}, MachineID: "machine", ModelID: "model/test"}
	c.Commit = func(_ context.Context, doc usbtrust.Document) error { s.doc = &doc; return nil }
	c.SetPersistenceReady(true)
	return c, s
}

func TestPolicyHidesPersistentActionsUntilSignerReady(t *testing.T) {
	c, _ := fixture()
	c.SetPersistenceReady(false)

	policy, _, err := c.Policy(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(policy) != 1 {
		t.Fatalf("unexpected policy: %+v", policy)
	}
	for _, action := range policy[0].Actions {
		switch action {
		case usbtrust.ActionTrustPermanent,
			usbtrust.ActionEnrollInternal,
			usbtrust.ActionAcceptReplacement:
			t.Fatalf("persistent action %q exposed before TPM readiness", action)
		}
	}

	portable := false
	_, err = c.Mutate(context.Background(), broker.Request{
		Action:     broker.ActionTrustPermanent,
		RuntimeID:  policy[0].RuntimeID,
		Connection: policy[0].Connection,
		Portable:   &portable,
	})
	if err == nil {
		t.Fatal("persistent mutation accepted before TPM readiness")
	}
}

func TestProvisionEnablesPersistentActions(t *testing.T) {
	c, _ := fixture()
	c.SetPersistenceReady(false)
	c.Provision = func(context.Context) error { return nil }

	if _, err := c.Mutate(context.Background(), broker.Request{Action: broker.ActionProvisionKey}); err != nil {
		t.Fatal(err)
	}

	status, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !status.PermanentTrustReady {
		t.Fatal("successful TPM provisioning did not mark permanent trust ready")
	}

	policy, _, err := c.Policy(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, action := range policy[0].Actions {
		if action == usbtrust.ActionTrustPermanent {
			found = true
		}
	}
	if !found {
		t.Fatal("permanent trust action remained hidden after TPM provisioning")
	}
}

func TestPermanentTrustForgetAndMachineBinding(t *testing.T) {
	c, s := fixture()
	ctx := context.Background()
	policy, _, err := c.Policy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	portable := false
	r := broker.Request{Action: broker.ActionTrustPermanent, RuntimeID: "12", Connection: policy[0].Connection, Portable: &portable}
	if _, err := c.Mutate(ctx, r); err != nil {
		t.Fatal(err)
	}
	policy, _, err = c.Policy(ctx)
	if err != nil || policy[0].Target != usbtrust.TargetAllow {
		t.Fatalf("%v %v", policy, err)
	}
	c.MachineID = "other"
	if _, _, err := c.Policy(ctx); err == nil {
		t.Fatal("cross-machine trust accepted")
	}
	c.MachineID = "machine"
	if _, err := c.Mutate(ctx, broker.Request{Action: broker.ActionForget, TrustedID: s.doc.Devices[0].ID}); err != nil {
		t.Fatal(err)
	}
	policy, _, _ = c.Policy(ctx)
	if policy[0].Target != usbtrust.TargetBlock {
		t.Fatal("forgotten device still allowed")
	}
}

func TestFailedSigningNeverAppliesApproval(t *testing.T) {
	c, _ := fixture()
	ctx := context.Background()
	policy, _, _ := c.Policy(ctx)
	c.Commit = func(context.Context, usbtrust.Document) error { return errors.New("TPM unavailable") }
	c.Apply = func(context.Context, []usbtrust.Decision) error {
		t.Fatal("failed signing reached enforcement")
		return nil
	}
	portable := true
	if _, err := c.Mutate(ctx, broker.Request{Action: broker.ActionTrustPermanent, RuntimeID: "12", Connection: policy[0].Connection, Portable: &portable}); err == nil {
		t.Fatal("failed signing became success")
	}
}

func TestTransientDisconnectAndCorruptState(t *testing.T) {
	c, s := fixture()
	ctx := context.Background()
	policy, _, _ := c.Policy(ctx)
	r := broker.Request{Action: broker.ActionAllowOnce, RuntimeID: "12", Connection: policy[0].Connection}
	if _, err := c.Mutate(ctx, r); err != nil {
		t.Fatal(err)
	}
	if s.doc != nil {
		t.Fatal("allow once persisted")
	}
	saved := s.observed
	s.observed = nil
	if err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	s.observed = saved
	if _, err := c.Mutate(ctx, r); err == nil {
		t.Fatal("reconnected device accepted stale review")
	}
	s.trustError = errors.New("invalid signature")
	if _, _, err := c.Policy(ctx); err == nil {
		t.Fatal("corrupt state treated as empty")
	}
}

func TestSurplusTrustedIDCannotOverwriteRecord(t *testing.T) {
	c, _ := fixture()
	ctx := context.Background()
	policy, _, _ := c.Policy(ctx)
	portable := true
	_, err := c.Mutate(ctx, broker.Request{Action: broker.ActionTrustPermanent, RuntimeID: "12", Connection: policy[0].Connection, TrustedID: "victim", Portable: &portable})
	if err == nil {
		t.Fatal("surplus trusted ID accepted")
	}
}

func TestPermanentChangePreservesUnrelatedAllowOnce(t *testing.T) {
	c, s := fixture()
	s.observed = append(s.observed, usbtrust.ObservedDevice{RuntimeID: "13", Identity: usbtrust.Identity{VIDPID: "1234:0001", Hash: "keyboard", Port: "1-3", Interfaces: []string{"03:01:01"}}})
	ctx := context.Background()
	policy, _, _ := c.Policy(ctx)
	if _, err := c.Mutate(ctx, broker.Request{Action: broker.ActionAllowOnce, RuntimeID: "13", Connection: policy[1].Connection}); err != nil {
		t.Fatal(err)
	}
	portable := false
	if _, err := c.Mutate(ctx, broker.Request{Action: broker.ActionTrustPermanent, RuntimeID: "12", Connection: policy[0].Connection, Portable: &portable}); err != nil {
		t.Fatal(err)
	}
	policy, _, err := c.Policy(ctx)
	if err != nil || policy[1].Reason != "allowed-for-connection" {
		t.Fatalf("keyboard grant lost: %v %v", policy, err)
	}
}

func TestInternalEnrollmentAndReplacementRequireCurrentODDCRole(t *testing.T) {
	c, s := fixture()
	s.resolved = map[string]any{"hardware": map[string]any{"input": map[string]any{"bus": "usb", "attachment": "internal", "deviceId": "1234:5678"}}}
	ctx := context.Background()
	policy, _, err := c.Policy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if policy[0].Reason != "internal-unvalidated" {
		t.Fatal(policy)
	}
	r := broker.Request{Action: broker.ActionEnrollInternal, RuntimeID: "12", Connection: policy[0].Connection, Role: "hardware.wrong"}
	if _, err := c.Mutate(ctx, r); err == nil {
		t.Fatal("unrelated ODDC role accepted")
	}
	r.Role = "hardware.input"
	if _, err := c.Mutate(ctx, r); err != nil {
		t.Fatal(err)
	}
	accepted := s.doc.Devices[0]
	if accepted.Class != usbtrust.ClassInternal || !accepted.ExpectedByODDC || accepted.Portable {
		t.Fatal(accepted)
	}
	s.observed[0].Identity.Hash = "replacement"
	policy, _, err = c.Policy(ctx)
	if err != nil || policy[0].Target != usbtrust.TargetBlock {
		t.Fatalf("changed internal identity: %v %v", policy, err)
	}
	r = broker.Request{Action: broker.ActionAcceptReplacement, RuntimeID: "12", Connection: policy[0].Connection, TrustedID: accepted.ID}
	if _, err := c.Mutate(ctx, r); err != nil {
		t.Fatal(err)
	}
	if s.doc.Devices[0].ID != accepted.ID || s.doc.Devices[0].Identity.Hash != "replacement" {
		t.Fatal(s.doc)
	}
}

func TestAmbiguousInternalDevicesCannotBecomePermanentExternalTrust(t *testing.T) {
	c, s := fixture()
	s.resolved = map[string]any{"hardware": map[string]any{"input": map[string]any{"bus": "usb", "attachment": "internal", "deviceId": "1234:5678"}}}
	duplicate := s.observed[0]
	duplicate.RuntimeID = "13"
	duplicate.Identity.Port = "1-3"
	s.observed = append(s.observed, duplicate)
	ctx := context.Background()
	policy, _, err := c.Policy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	portable := true
	for _, d := range policy {
		if d.Reason != "internal-ambiguous" || d.Target != usbtrust.TargetBlock {
			t.Fatal(d)
		}
		for _, r := range []broker.Request{
			{Action: broker.ActionTrustPermanent, RuntimeID: d.RuntimeID, Connection: d.Connection, Portable: &portable},
			{Action: broker.ActionEnrollInternal, RuntimeID: d.RuntimeID, Connection: d.Connection, Role: d.Role},
		} {
			if _, err := c.Mutate(ctx, r); err == nil {
				t.Fatalf("ambiguous device accepted: %v", r)
			}
		}
	}
}

func TestMutateRejectsActionsPolicyDidNotOffer(t *testing.T) {
	c, _ := fixture()
	ctx := context.Background()
	policy, _, err := c.Policy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Mutate(ctx, broker.Request{Action: broker.ActionEnrollInternal, RuntimeID: "12", Connection: policy[0].Connection, Role: "hardware.camera.front"})
	if err == nil || !strings.Contains(err.Error(), "not offered") {
		t.Fatalf("unoffered enrollment: %v", err)
	}
	if _, err := c.Mutate(ctx, broker.Request{Action: broker.ActionKeepBlocked, RuntimeID: "12", Connection: policy[0].Connection}); err != nil {
		t.Fatalf("keep blocked must always work: %v", err)
	}
}

type portDevices struct{ expected []usbtrust.ExpectedDevice }

func (p portDevices) Devices(context.Context) (oddcsource.Devices, error) {
	return oddcsource.Devices{Model: "model/test", Expected: p.expected}, nil
}

type oneHub struct{}

func (oneHub) RootHubs(context.Context) ([]roothub.RootHub, error) {
	// SYNTHETIC: one USB 2 root hub on bus 1.
	return []roothub.RootHub{{Bus: "1", Controller: "8086:9d2f", Hub: "usb2"}}, nil
}

func TestReconcileStoresPortMatchOnceStoreIsReady(t *testing.T) {
	c, s := fixture()
	c.SetPersistenceReady(false)
	ctx := context.Background()
	c.Reader.Devices = portDevices{expected: []usbtrust.ExpectedDevice{{
		Role:        "hardware.camera.front",
		VIDPID:      "1234:5678",
		ConnectType: "hardwired",
		Required:    true,
		Port:        &usbtrust.ExpectedPort{Controller: "8086:9d2f", Hub: "usb2", RootPort: 2, Attachment: "internal", Serial: usbtrust.SerialPlaceholder},
	}}}
	c.Reader.RootHubs = oneHub{}

	if err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if s.doc != nil {
		t.Fatal("stored before the store was ready")
	}
	policy, _, err := c.Policy(ctx)
	if err != nil || policy[0].Target != usbtrust.TargetAllow || policy[0].Reason != string(usbtrust.CodeInternalPortMatch) {
		t.Fatalf("not allowed for this boot: %+v %v", policy, err)
	}

	c.SetPersistenceReady(true)
	if err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if s.doc == nil || len(s.doc.Devices) != 1 || s.doc.Devices[0].Role != "hardware.camera.front" || s.doc.Devices[0].Class != usbtrust.ClassInternal {
		t.Fatalf("port match not stored: %+v", s.doc)
	}
	policy, _, err = c.Policy(ctx)
	if err != nil || policy[0].Reason != string(usbtrust.CodeInternalMatch) {
		t.Fatalf("stored part not matched: %+v %v", policy, err)
	}

	revision := s.doc.Revision
	if err := c.Reconcile(ctx); err != nil || s.doc.Revision != revision {
		t.Fatalf("second reconcile wrote again: %v", err)
	}
}

func TestLapsedTrustAsksOnReconnectAndRenewKeepsRecord(t *testing.T) {
	c, s := fixture()
	ctx := context.Background()
	policy, _, err := c.Policy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	portable := false
	if _, err := c.Mutate(ctx, broker.Request{Action: broker.ActionTrustPermanent, RuntimeID: "12", Connection: policy[0].Connection, Portable: &portable}); err != nil {
		t.Fatal(err)
	}
	accepted := s.doc.Devices[0]
	if accepted.LastUsed == "" {
		t.Fatal("new trust has no lastUsed")
	}
	// SYNTHETIC: pretend the device was last used 40 days ago.
	s.doc.Devices[0].LastUsed = time.Now().UTC().Add(-40 * 24 * time.Hour).Format(time.RFC3339)
	c.Reader.LapseAfter = 30 * 24 * time.Hour
	policy, _, _ = c.Policy(ctx)
	if policy[0].Target != usbtrust.TargetAllow {
		t.Fatal("lapse cut off the connected device")
	}
	s.observed[0].RuntimeID = "13"
	policy, _, err = c.Policy(ctx)
	if err != nil || policy[0].Target != usbtrust.TargetBlock || policy[0].Reason != string(usbtrust.CodeTrustedExternalLapsed) {
		t.Fatalf("lapsed device on reconnect: %v %v", policy, err)
	}
	renew := broker.Request{Action: broker.ActionAcceptReplacement, RuntimeID: "13", Connection: policy[0].Connection, TrustedID: "synthetic-other"}
	if _, err := c.Mutate(ctx, renew); err == nil {
		t.Fatal("renew accepted for another record")
	}
	renew.TrustedID = accepted.ID
	if _, err := c.Mutate(ctx, renew); err != nil {
		t.Fatal(err)
	}
	renewed := s.doc.Devices[0]
	if len(s.doc.Devices) != 1 || renewed.ID != accepted.ID || renewed.FirstAccepted != accepted.FirstAccepted {
		t.Fatalf("renew changed the record: %+v", s.doc.Devices)
	}
	if used, ok := usbtrust.LastUsed(renewed); !ok || time.Since(used) > time.Hour {
		t.Fatalf("renew left lastUsed at %q", renewed.LastUsed)
	}
	policy, _, _ = c.Policy(ctx)
	if policy[0].Target != usbtrust.TargetAllow {
		t.Fatal("renewed device still blocked")
	}
}

func TestStatusListsWhenTrustLapses(t *testing.T) {
	c, s := fixture()
	ctx := context.Background()
	policy, _, _ := c.Policy(ctx)
	portable := false
	if _, err := c.Mutate(ctx, broker.Request{Action: broker.ActionTrustPermanent, RuntimeID: "12", Connection: policy[0].Connection, Portable: &portable}); err != nil {
		t.Fatal(err)
	}
	status, _ := c.Status(ctx)
	if status.LapseDays != 0 || status.Lapses != nil {
		t.Fatalf("lapse shown while off: %+v", status)
	}
	c.Reader.LapseAfter = 30 * 24 * time.Hour
	status, err := c.Status(ctx)
	if err != nil || status.LapseDays != 30 || len(status.Lapses) != 1 || status.Lapses[0].TrustedID != s.doc.Devices[0].ID || status.Lapses[0].Lapsed {
		t.Fatalf("status lapse: %+v %v", status, err)
	}
	at, err := time.Parse(time.RFC3339, status.Lapses[0].LapsesAt)
	if err != nil || time.Until(at) < 29*24*time.Hour {
		t.Fatalf("lapses at %q", status.Lapses[0].LapsesAt)
	}
}

func TestLapseClockStartsWhenSwitchedOn(t *testing.T) {
	c, s := fixture()
	ctx := context.Background()
	policy, _, _ := c.Policy(ctx)
	portable := false
	if _, err := c.Mutate(ctx, broker.Request{Action: broker.ActionTrustPermanent, RuntimeID: "12", Connection: policy[0].Connection, Portable: &portable}); err != nil {
		t.Fatal(err)
	}
	// SYNTHETIC: last used 40 days ago, while lapsing was off.
	s.doc.Devices[0].LastUsed = time.Now().UTC().Add(-40 * 24 * time.Hour).Format(time.RFC3339)
	s.observed = nil
	if err := c.Reconcile(ctx); err != nil || s.doc.LapseSince != "" {
		t.Fatalf("start marked while off: %q %v", s.doc.LapseSince, err)
	}
	c.Reader.LapseAfter = 30 * 24 * time.Hour
	if err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if since, err := time.Parse(time.RFC3339, s.doc.LapseSince); err != nil || time.Since(since) > time.Hour {
		t.Fatalf("start %q", s.doc.LapseSince)
	}
	status, err := c.Status(ctx)
	if err != nil || len(status.Lapses) != 1 || status.Lapses[0].Lapsed {
		t.Fatalf("lapsed when switched on: %+v %v", status.Lapses, err)
	}
	revision := s.doc.Revision
	if err := c.Reconcile(ctx); err != nil || s.doc.Revision != revision {
		t.Fatalf("start marked again: %v", err)
	}
	c.Reader.LapseAfter = 0
	if err := c.Reconcile(ctx); err != nil || s.doc.LapseSince != "" {
		t.Fatalf("start kept while off: %q %v", s.doc.LapseSince, err)
	}
}

func TestRenewOnlyBeforeTrustLapses(t *testing.T) {
	c, s := fixture()
	ctx := context.Background()
	policy, _, _ := c.Policy(ctx)
	portable := false
	if _, err := c.Mutate(ctx, broker.Request{Action: broker.ActionTrustPermanent, RuntimeID: "12", Connection: policy[0].Connection, Portable: &portable}); err != nil {
		t.Fatal(err)
	}
	id := s.doc.Devices[0].ID
	c.Reader.LapseAfter = 30 * 24 * time.Hour
	// SYNTHETIC: last used 28 days ago but plugged in now; it renews itself.
	s.doc.Devices[0].LastUsed = time.Now().UTC().Add(-28 * 24 * time.Hour).Format(time.RFC3339)
	if renewals, _ := c.Renewals(ctx); len(renewals) != 0 {
		t.Fatalf("connected device offered for renewal: %+v", renewals)
	}
	s.doc.Devices[0].LastUsed = time.Now().UTC().Format(time.RFC3339)
	s.observed = nil
	renew := broker.Request{Action: broker.ActionRenew, TrustedID: id}
	if renewals, _ := c.Renewals(ctx); len(renewals) != 0 {
		t.Fatalf("fresh trust offered for renewal: %+v", renewals)
	}
	if _, err := c.Mutate(ctx, renew); err == nil {
		t.Fatal("renewed fresh trust")
	}
	// SYNTHETIC: last used 28 days ago, two days before the lapse.
	s.doc.Devices[0].LastUsed = time.Now().UTC().Add(-28 * 24 * time.Hour).Format(time.RFC3339)
	renewals, err := c.Renewals(ctx)
	if err != nil || len(renewals) != 1 || renewals[0].TrustedID != id {
		t.Fatalf("renewals: %+v %v", renewals, err)
	}
	if _, err := c.Mutate(ctx, renew); err != nil {
		t.Fatal(err)
	}
	if used, _ := usbtrust.LastUsed(s.doc.Devices[0]); time.Since(used) > time.Hour {
		t.Fatalf("renew left lastUsed at %q", s.doc.Devices[0].LastUsed)
	}
	// SYNTHETIC: last used 31 days ago, already lapsed.
	s.doc.Devices[0].LastUsed = time.Now().UTC().Add(-31 * 24 * time.Hour).Format(time.RFC3339)
	if _, err := c.Mutate(ctx, renew); err == nil {
		t.Fatal("renewed lapsed trust without the device")
	}
	c.SetPersistenceReady(false)
	if renewals, _ := c.Renewals(ctx); renewals != nil {
		t.Fatal("renewal offered without the signing key")
	}
}
