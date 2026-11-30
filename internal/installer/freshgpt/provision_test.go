package freshgpt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/JadeOpenServices/gjallarOS/internal/installer/diskplan"
	"github.com/JadeOpenServices/gjallarOS/internal/rootdisk"
)

type fakeRunner struct {
	calls   [][]string
	outputs map[string][]byte
}

func key(name string, args ...string) string {
	return strings.Join(append([]string{name}, args...), "\x00")
}

func (r *fakeRunner) Run(
	_ context.Context,
	name string,
	args ...string,
) error {
	r.calls = append(
		r.calls,
		append([]string{name}, args...),
	)
	return nil
}

func (r *fakeRunner) Output(
	_ context.Context,
	name string,
	args ...string,
) ([]byte, error) {
	call := append([]string{name}, args...)
	r.calls = append(r.calls, call)

	out, ok := r.outputs[key(name, args...)]
	if !ok {
		return nil, fmt.Errorf("unexpected command: %v", call)
	}
	return out, nil
}

func plan() diskplan.Plan {
	recovery := &diskplan.Partition{
		Role:      diskplan.RoleRecovery,
		Number:    3,
		Label:     "GJALLAR-RECOVERY",
		TypeGUID:  "bc13c2ff-59e6-4262-a352-b275fd6f7172",
		PARTUUID:  "99999999-8888-7777-6666-555555555555",
		SizeBytes: 12 * 1024 * 1024 * 1024,
		Filesystem: diskplan.Filesystem{
			Type:  "vfat",
			Label: "GJALLAR-REC",
		},
		MountPoint: "/recovery",
	}

	return diskplan.Plan{
		SchemaVersion: diskplan.SchemaVersion,
		TargetDisk: diskplan.Disk{
			Path:        "/dev/nvme1n1",
			Model:       "Test NVMe",
			Serial:      "SERIAL",
			WWN:         "eui.0011223344556677",
			SizeBytes:   32 * 1024 * 1024 * 1024,
			GPTDiskGUID: "11111111-2222-4333-8444-555555555555",
			DevNum:      "259:4",
			DiskSeq:     17,
		},
		ESP: diskplan.Partition{
			Role:      diskplan.RoleESP,
			Number:    1,
			Label:     "EFI",
			TypeGUID:  "c12a7328-f81f-11d2-ba4b-00a0c93ec93b",
			PARTUUID:  "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
			SizeBytes: 1024 * 1024 * 1024,
			Filesystem: diskplan.Filesystem{
				Type:  "vfat",
				Label: "EFI",
			},
			MountPoint: "/boot",
		},
		Root: diskplan.Root{
			Partition: diskplan.Partition{
				Role:      diskplan.RoleRoot,
				Number:    2,
				Label:     "GJALLAROS",
				TypeGUID:  "ca7d7ccb-63ed-4c53-861c-1742536059cc",
				PARTUUID:  "11111111-aaaa-4bbb-8ccc-222222222222",
				SizeBytes: 6 * 1024 * 1024 * 1024,
				Filesystem: diskplan.Filesystem{
					Type:  "btrfs",
					Label: "GJALLAROS",
				},
				MountPoint: "/",
			},
			Encryption: diskplan.Encryption{
				Type:        diskplan.EncryptionLUKS2,
				MappingName: "cryptroot",
			},
		},
		Recovery: recovery,
	}
}

// fakeDisk stands in for the root step and records what it was asked.
type fakeDisk struct {
	reqs []rootdisk.Request
	err  error
}

func (f *fakeDisk) partition(_ context.Context, req rootdisk.Request) error {
	f.reqs = append(f.reqs, req)
	return f.err
}

func verifyKey(p diskplan.Plan) string {
	return key(
		"lsblk",
		"-J",
		"-b",
		"-p",
		"-o",
		"PATH,TYPE,MAJ:MIN,DISK-SEQ,SIZE,FSTYPE,PTTYPE,PTUUID,PARTN,PARTLABEL,PARTTYPE,PARTUUID",
		"--",
		p.TargetDisk.Path,
	)
}

// verifyJSON is what lsblk reports after a good run. espFS is the ESP's
// file system ("null" for none), majMin and seq the disk's identity.
func verifyJSON(p diskplan.Plan, espFS, majMin string, seq uint64) []byte {
	part := func(path string, part diskplan.Partition, fs string) string {
		return fmt.Sprintf(`{"path":%q,"type":"part","size":%d,"fstype":%s,"partn":%d,"partlabel":%q,"parttype":%q,"partuuid":%q}`,
			path, part.SizeBytes, fs, part.Number, part.Label, part.TypeGUID, part.PARTUUID)
	}
	return []byte(fmt.Sprintf(`{"blockdevices":[{"path":%q,"type":"disk","maj:min":%q,"disk-seq":%d,"size":%d,"fstype":null,"pttype":"gpt","ptuuid":%q,"children":[%s,%s,%s]}]}`,
		p.TargetDisk.Path, majMin, seq, p.TargetDisk.SizeBytes, p.TargetDisk.GPTDiskGUID,
		part("/dev/nvme1n1p1", p.ESP, espFS),
		part("/dev/nvme1n1p2", p.Root.Partition, "null"),
		part("/dev/nvme1n1p3", *p.Recovery, "null"),
	))
}

func run(p diskplan.Plan, lsblk []byte, disk *fakeDisk) (*fakeRunner, Result, error) {
	r := &fakeRunner{outputs: map[string][]byte{verifyKey(p): lsblk}}
	var out strings.Builder
	res, err := provision(context.Background(), Input{Plan: p, Out: &out}, r, disk.partition)
	return r, res, err
}

func TestProvisionAsksTheRootStepForTheCanonicalLayout(t *testing.T) {
	p := plan()
	disk := &fakeDisk{}
	r, result, err := run(p, verifyJSON(p, "null", "259:4", 17), disk)
	if err != nil {
		t.Fatal(err)
	}
	if result.RootPARTUUID != p.Root.Partition.PARTUUID {
		t.Fatalf("unexpected result: %#v", result)
	}

	if len(disk.reqs) != 1 {
		t.Fatalf("root step ran %d times", len(disk.reqs))
	}
	req := disk.reqs[0]
	want := rootdisk.Disk{
		Path: "/dev/nvme1n1", DevNum: "259:4", DiskSeq: 17,
		Size: p.TargetDisk.SizeBytes, Model: "Test NVMe", Serial: "SERIAL",
		WWN: "eui.0011223344556677",
	}
	if req.Op != rootdisk.OpPartition || req.Disk != want ||
		req.DiskGUID != p.TargetDisk.GPTDiskGUID || req.ESP != nil {
		t.Fatalf("unexpected request: %#v", req)
	}
	order := []diskplan.Partition{p.ESP, p.Root.Partition, *p.Recovery}
	if len(req.Partitions) != len(order) {
		t.Fatalf("request has %d partitions", len(req.Partitions))
	}
	for i, part := range order {
		got := req.Partitions[i]
		if got.Number != part.Number || got.Size != part.SizeBytes ||
			got.TypeGUID != strings.ToLower(part.TypeGUID) ||
			got.Label != part.Label || got.PartUUID != strings.ToLower(part.PARTUUID) {
			t.Fatalf("partition %d: got %#v, plan %#v", i, got, part)
		}
	}
	// The request must pass the root step's own checks.
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rootdisk.ReadRequest(bytes.NewReader(data)); err != nil {
		t.Fatalf("root step refuses the request: %v", err)
	}

	// Nothing by path goes to a root tool from here any more.
	for _, call := range r.calls {
		joined := strings.Join(call, " ")
		if call[0] == "sudo" && joined != "sudo udevadm settle" {
			t.Fatalf("unexpected root call %q", joined)
		}
	}
}

func TestProvisionRejectsFilesystemAlreadyPresent(t *testing.T) {
	p := plan()
	if _, _, err := run(p, verifyJSON(p, `"vfat"`, "259:4", 17), &fakeDisk{}); err == nil {
		t.Fatal("verification accepted unexpected filesystem")
	}
}

// Swap point 2 (L213): a different disk under the same name after the
// root step has let go.
func TestProvisionRejectsSwapAfterPartitioning(t *testing.T) {
	p := plan()
	for _, tc := range []struct {
		majMin string
		seq    uint64
	}{{"259:4", 18}, {"259:6", 17}, {"", 0}} {
		_, _, err := run(p, verifyJSON(p, "null", tc.majMin, tc.seq), &fakeDisk{})
		if err == nil || !strings.Contains(err.Error(), "no longer the disk") {
			t.Fatalf("%s/%d: got %v", tc.majMin, tc.seq, err)
		}
	}
}

func TestProvisionStopsWhenTheRootStepFails(t *testing.T) {
	p := plan()
	disk := &fakeDisk{err: errors.New("not the disk that was confirmed")}
	r, _, err := run(p, verifyJSON(p, "null", "259:4", 17), disk)
	if err == nil || !strings.Contains(err.Error(), "not the disk that was confirmed") {
		t.Fatalf("got %v", err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("ran %v after the root step failed", r.calls)
	}
}

func TestProvisionNeedsTheDiskIdentity(t *testing.T) {
	p := plan()
	p.TargetDisk.DevNum, p.TargetDisk.DiskSeq = "", 0
	disk := &fakeDisk{}
	if _, _, err := run(p, nil, disk); err == nil {
		t.Fatal("plan without device number and disk sequence number was accepted")
	}
	if len(disk.reqs) != 0 {
		t.Fatal("root step ran without the disk identity")
	}
}

// The clean-up request after a failed install carries the confirmed disk and
// only the ESP's number, size and PARTUUID, and the root step accepts it.
func TestClearESPRequestIsAccepted(t *testing.T) {
	p := plan()
	req := ClearESPRequest(p)
	if req.Op != rootdisk.OpClearESP || req.Disk != DiskOf(p.TargetDisk) || req.Partitions != nil || req.DiskGUID != "" {
		t.Fatalf("request %+v", req)
	}
	want := rootdisk.Partition{Number: p.ESP.Number, Size: p.ESP.SizeBytes, PartUUID: strings.ToLower(p.ESP.PARTUUID)}
	if req.ESP == nil || *req.ESP != want {
		t.Fatalf("ESP %+v, want %+v", req.ESP, want)
	}
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rootdisk.ReadRequest(bytes.NewReader(data)); err != nil {
		t.Fatalf("root step refuses the request: %v", err)
	}
}
