// Package rootprovision creates the encrypted gjallarOS root filesystem.
//
// One root step, gjallar-root-format, formats, checks and opens the root
// container (L212). The passphrase reaches it only through stdin, and only
// the LUKS UUID and the volume key check come back. Secrets are never part
// of the canonical disk plan, command-line arguments, generated Nix
// configuration, or package output.
package rootprovision

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/JadeOpenServices/gjallarOS/internal/installer/diskplan"
	"github.com/JadeOpenServices/gjallarOS/internal/rootformat"
)

const mountPoint = "/mnt"

// SnapshotsSubvolume holds the read-only snapshots of @home and @config. It
// is in no fstab: only the snapshot units mount it, in their own mount
// namespace, so the running system never shows it.
const SnapshotsSubvolume = "@snapshots"

// Subvolume is one btrfs subvolume of a new install and where it is mounted.
type Subvolume struct {
	Name string
	Path string
}

// Subvolumes is the layout of a new install, parents before children (ROADMAP
// section 15). Only @home and @config are ever snapshotted: the system comes
// back from NixOS generations, and / and /var/lib, where the secrets live,
// never go into a snapshot. @config is the system checkout with
// user.config.json and generated/; /etc/gjallar itself stays on @ because
// NixOS writes its own links there.
var Subvolumes = []Subvolume{
	{Name: "@", Path: "/"},
	{Name: "@home", Path: "/home"},
	{Name: "@nix", Path: "/nix"},
	{Name: "@config", Path: "/etc/gjallar/system"},
}

type Input struct {
	Plan       diskplan.Plan
	Passphrase []byte
	Out        io.Writer
}

type Result struct {
	PartitionPath string
	MapperPath    string
	MountPoint    string
	Filesystem    string
	LUKSUUID      string
	StableDevice  string
	// KeyCheck is the fixate-volume-key= value for /etc/crypttab: systemd
	// stops the boot when the disk opens with any other volume key.
	KeyCheck string
}

type commandRunner interface {
	Run(context.Context, string, ...string) error
	RunInput(context.Context, []byte, string, ...string) error
	Output(context.Context, string, ...string) ([]byte, error)
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, args ...string) error {
	return exec.CommandContext(ctx, name, args...).Run()
}

func (execRunner) RunInput(
	ctx context.Context,
	input []byte,
	name string,
	args ...string,
) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = bytes.NewReader(input)
	return cmd.Run()
}

func (execRunner) Output(
	ctx context.Context,
	name string,
	args ...string,
) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).Output()
}

func Provision(ctx context.Context, input Input) (Result, error) {
	return provision(ctx, input, execRunner{}, execFormatter{})
}

func provision(
	ctx context.Context,
	input Input,
	runner commandRunner,
	fmtr formatter,
) (Result, error) {
	if input.Out == nil {
		return Result{}, fmt.Errorf("root provisioning output writer is required")
	}
	if err := input.Plan.Validate(); err != nil {
		return Result{}, fmt.Errorf("validate canonical disk plan: %w", err)
	}
	if len(input.Passphrase) == 0 {
		return Result{}, fmt.Errorf("LUKS passphrase is required")
	}

	secret := append([]byte(nil), input.Passphrase...)
	defer func() {
		for i := range secret {
			secret[i] = 0
		}
	}()

	root := input.Plan.Root
	part := root.Partition
	// The key check is bound to the mapping name, and the root step opens
	// only this one.
	if root.Encryption.MappingName != rootformat.Mapping {
		return Result{}, fmt.Errorf(
			"root mapping name %q is not %q",
			root.Encryption.MappingName,
			rootformat.Mapping,
		)
	}

	stablePart := "/dev/disk/by-partuuid/" + strings.ToLower(part.PARTUUID)
	raw, err := runner.Output(ctx, "readlink", "-f", stablePart)
	if err != nil {
		return Result{}, fmt.Errorf(
			"resolve canonical root partition %s: %w",
			stablePart,
			err,
		)
	}
	partition := strings.TrimSpace(string(raw))
	if !filepath.IsAbs(partition) {
		return Result{}, fmt.Errorf(
			"canonical root partition resolved to invalid path %q",
			partition,
		)
	}

	observed, err := inspectPartition(ctx, runner, partition)
	if err != nil {
		return Result{}, err
	}
	if err := validatePartition(part, observed); err != nil {
		return Result{}, err
	}

	if err := checkTarget(); err != nil {
		return Result{}, err
	}
	if mounted, err := exactMountExists(ctx, runner, mountPoint); err != nil {
		return Result{}, err
	} else if mounted {
		return Result{}, fmt.Errorf("%s is already a mount point", mountPoint)
	}

	fs := strings.ToLower(strings.TrimSpace(part.Filesystem.Type))
	if fs != "btrfs" {
		return Result{}, fmt.Errorf(
			"fresh gjallarOS root provisioning requires Btrfs; requested filesystem %q",
			part.Filesystem.Type,
		)
	}

	mapperPath := "/dev/mapper/" + root.Encryption.MappingName

	fmt.Fprintf(
		input.Out,
		"PROVISION: LUKS2 root %s -> %s -> %s (%s)\n",
		partition,
		mapperPath,
		mountPoint,
		fs,
	)

	// Human passphrase becomes the initial LUKS2 keyslot. No TPM enrollment
	// happens here; later diskcrypto/systemd tooling can enroll TPM2 while
	// retaining this recovery-capable human credential. The root step also
	// opens the container, on the same partition it formatted.
	formatted, err := fmtr.Format(ctx, rootformat.Request{
		Partition:  partition,
		Size:       part.SizeBytes,
		DiskDevNum: input.Plan.TargetDisk.DevNum,
		DiskSeq:    input.Plan.TargetDisk.DiskSeq,
		Key:        secret,
	})
	if err != nil {
		return Result{}, fmt.Errorf("create and open LUKS2 root container: %w", err)
	}

	// The root step left the container open.
	opened := true
	mounted := false

	// The cleanup must also run once an interrupt cancelled ctx.
	cleanupCtx := context.WithoutCancel(ctx)
	cleanup := func() {
		if mounted {
			_ = runner.Run(cleanupCtx, "sudo", "umount", "-R", mountPoint)
		}
		if opened {
			_ = runner.Run(
				cleanupCtx,
				"sudo",
				"cryptsetup",
				"close",
				root.Encryption.MappingName,
			)
		}
	}

	if err := formatted.Check(); err != nil {
		cleanup()
		return Result{}, fmt.Errorf("create and open LUKS2 root container: %w", err)
	}

	label := strings.TrimSpace(part.Filesystem.Label)

	args := []string{"mkfs.btrfs", "-f"}
	if label != "" {
		args = append(args, "-L", label)
	}
	args = append(args, mapperPath)
	if err := privilegedRun(ctx, runner, args...); err != nil {
		cleanup()
		return Result{}, fmt.Errorf("format btrfs root filesystem: %w", err)
	}

	if err := privilegedRun(ctx, runner, "mkdir", "-p", mountPoint); err != nil {
		cleanup()
		return Result{}, fmt.Errorf("create root mount point: %w", err)
	}

	if err := makeSubvolumes(ctx, runner, mapperPath); err != nil {
		cleanup()
		return Result{}, err
	}

	for _, sub := range Subvolumes {
		target := filepath.Join(mountPoint, sub.Path)
		if sub.Path != "/" {
			if err := privilegedRun(ctx, runner, "mkdir", "-p", target); err != nil {
				cleanup()
				return Result{}, fmt.Errorf("create mount point %s: %w", target, err)
			}
		}
		if err := privilegedRun(ctx, runner, "mount", "-o", "subvol="+sub.Name, mapperPath, target); err != nil {
			cleanup()
			return Result{}, fmt.Errorf("mount subvolume %s at %s: %w", sub.Name, target, err)
		}
		mounted = true
		if err := verifySubvolume(ctx, runner, target, mapperPath, sub.Name); err != nil {
			cleanup()
			return Result{}, err
		}
	}

	// A plain mount of the root, as recovery tools do, gets @ and not the
	// top level.
	if err := privilegedRun(ctx, runner, "btrfs", "subvolume", "set-default", mountPoint); err != nil {
		cleanup()
		return Result{}, fmt.Errorf("make @ the default subvolume: %w", err)
	}

	fmt.Fprintf(
		input.Out,
		"PASS: encrypted root mounted at %s; LUKS2 identity ready for future TPM enrollment\n",
		mountPoint,
	)

	return Result{
		PartitionPath: partition,
		MapperPath:    mapperPath,
		MountPoint:    mountPoint,
		Filesystem:    fs,
		LUKSUUID:      formatted.LUKSUUID,
		StableDevice:  "/dev/disk/by-uuid/" + formatted.LUKSUUID,
		KeyCheck:      formatted.KeyCheck,
	}, nil
}

// makeSubvolumes creates every subvolume and SnapshotsSubvolume at the top
// level of the new file
// system, mounted at mountPoint only for that.
func makeSubvolumes(ctx context.Context, runner commandRunner, mapperPath string) error {
	if err := privilegedRun(ctx, runner, "mount", "-o", "subvolid=5", mapperPath, mountPoint); err != nil {
		return fmt.Errorf("mount new btrfs top level at %s: %w", mountPoint, err)
	}
	for _, sub := range Subvolumes {
		if err := privilegedRun(ctx, runner, "btrfs", "subvolume", "create", filepath.Join(mountPoint, sub.Name)); err != nil {
			_ = privilegedRun(ctx, runner, "umount", mountPoint)
			return fmt.Errorf("create subvolume %s: %w", sub.Name, err)
		}
	}
	// Only root may look into the snapshots: a snapshot keeps the modes
	// files had when it was taken.
	snapshots := filepath.Join(mountPoint, SnapshotsSubvolume)
	for _, args := range [][]string{{"btrfs", "subvolume", "create", snapshots}, {"chmod", "0700", snapshots}} {
		if err := privilegedRun(ctx, runner, args...); err != nil {
			_ = privilegedRun(ctx, runner, "umount", mountPoint)
			return fmt.Errorf("create subvolume %s: %w", SnapshotsSubvolume, err)
		}
	}
	if err := privilegedRun(ctx, runner, "umount", mountPoint); err != nil {
		return fmt.Errorf("unmount new btrfs top level: %w", err)
	}
	return nil
}

// verifySubvolume checks that target is the encrypted root's subvolume name.
func verifySubvolume(ctx context.Context, runner commandRunner, target, mapperPath, name string) error {
	raw, err := runner.Output(ctx, "findmnt", "-nvro", "SOURCE,FSROOT", "--mountpoint", target)
	if err != nil {
		return fmt.Errorf("verify mount %s: %w", target, err)
	}
	fields := strings.Fields(string(raw))
	if len(fields) != 2 || fields[0] != mapperPath || fields[1] != "/"+name {
		return fmt.Errorf(
			"mount %s mismatch: expected %s /%s, got %q",
			target, mapperPath, name, strings.TrimSpace(string(raw)),
		)
	}
	return nil
}

func privilegedRun(
	ctx context.Context,
	runner commandRunner,
	args ...string,
) error {
	return runner.Run(ctx, "sudo", args...)
}

func exactMountExists(
	ctx context.Context,
	runner commandRunner,
	path string,
) (bool, error) {
	_, err := runner.Output(
		ctx,
		"findmnt",
		"-n",
		"--mountpoint",
		path,
	)
	if err == nil {
		return true, nil
	}

	type exitCoder interface {
		ExitCode() int
	}

	status, ok := err.(exitCoder)
	if !ok || status.ExitCode() != 1 {
		return false, fmt.Errorf(
			"inspect mount point %s: %w",
			path,
			err,
		)
	}

	return false, nil
}

type partitionTree struct {
	BlockDevices []partitionDevice `json:"blockdevices"`
}

type partitionDevice struct {
	Path        string   `json:"path"`
	Type        string   `json:"type"`
	Size        uint64   `json:"size"`
	FSType      string   `json:"fstype"`
	PartUUID    string   `json:"partuuid"`
	MountPoints []string `json:"mountpoints"`
}

func inspectPartition(
	ctx context.Context,
	runner commandRunner,
	partition string,
) (partitionDevice, error) {
	raw, err := runner.Output(
		ctx,
		"lsblk",
		"-J",
		"-b",
		"-p",
		// Without NAME among the columns, lsblk -J lists children (partitions,
		// crypt mappings) as flat siblings; --tree keeps them nested.
		"--tree",
		"-o",
		"PATH,TYPE,SIZE,FSTYPE,PARTUUID,MOUNTPOINTS",
		"--",
		partition,
	)
	if err != nil {
		return partitionDevice{}, fmt.Errorf("inspect root partition: %w", err)
	}

	var tree partitionTree
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&tree); err != nil {
		return partitionDevice{}, fmt.Errorf("decode root partition metadata: %w", err)
	}
	if len(tree.BlockDevices) != 1 {
		return partitionDevice{}, fmt.Errorf(
			"root partition resolved to %d block devices",
			len(tree.BlockDevices),
		)
	}

	return tree.BlockDevices[0], nil
}

func validatePartition(
	expected diskplan.Partition,
	actual partitionDevice,
) error {
	if strings.TrimSpace(actual.Type) != "part" {
		return fmt.Errorf("canonical root target is not a partition")
	}
	if !strings.EqualFold(
		strings.TrimSpace(actual.PartUUID),
		expected.PARTUUID,
	) {
		return fmt.Errorf("canonical root PARTUUID changed")
	}
	if actual.Size != expected.SizeBytes {
		return fmt.Errorf(
			"canonical root partition size changed: expected %d, got %d",
			expected.SizeBytes,
			actual.Size,
		)
	}
	if strings.TrimSpace(actual.FSType) != "" {
		return fmt.Errorf(
			"canonical root partition already contains filesystem/signature %q",
			actual.FSType,
		)
	}
	for _, mount := range actual.MountPoints {
		if strings.TrimSpace(mount) != "" {
			return fmt.Errorf(
				"canonical root partition is already mounted at %s",
				mount,
			)
		}
	}
	return nil
}
