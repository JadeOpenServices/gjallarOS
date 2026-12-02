package freshgpt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/JadeOpenServices/gjallarOS/internal/installer/diskplan"
	"github.com/JadeOpenServices/gjallarOS/internal/installer/roothelper"
	"github.com/JadeOpenServices/gjallarOS/internal/rootdisk"
)

type Input struct {
	Plan diskplan.Plan
	Out  io.Writer
}

type Result struct {
	DiskPath         string
	ESPPARTUUID      string
	RootPARTUUID     string
	RecoveryPARTUUID string
}

type commandRunner interface {
	Run(context.Context, string, ...string) error
	Output(context.Context, string, ...string) ([]byte, error)
}

type execRunner struct{}

func (execRunner) Run(
	ctx context.Context,
	name string,
	args ...string,
) error {
	return exec.CommandContext(ctx, name, args...).Run()
}

func (execRunner) Output(
	ctx context.Context,
	name string,
	args ...string,
) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).Output()
}

func Provision(ctx context.Context, input Input) (Result, error) {
	return provision(ctx, input, execRunner{}, RunDiskStep)
}

// partitioner runs the root step that erases and partitions the disk.
type partitioner func(context.Context, rootdisk.Request) error

// RunDiskStep runs gjallar-root-disk with req and checks that it answered
// for the same operation.
func RunDiskStep(ctx context.Context, req rootdisk.Request) error {
	var res rootdisk.Result
	if err := roothelper.Run(ctx, roothelper.Disk, req, &res); err != nil {
		return err
	}
	if res.Op != req.Op {
		return fmt.Errorf("the disk step answered for %q, not %q", res.Op, req.Op)
	}
	return nil
}

func provision(
	ctx context.Context,
	input Input,
	runner commandRunner,
	partition partitioner,
) (Result, error) {
	if input.Out == nil {
		return Result{}, fmt.Errorf("fresh GPT output writer is required")
	}
	if err := input.Plan.Validate(); err != nil {
		return Result{}, fmt.Errorf(
			"validate canonical disk plan: %w",
			err,
		)
	}

	p := input.Plan
	disk := strings.TrimSpace(p.TargetDisk.Path)
	if p.TargetDisk.DevNum == "" || p.TargetDisk.DiskSeq == 0 {
		return Result{}, fmt.Errorf(
			"the plan for %s has no device number and disk sequence number; nothing was changed",
			disk,
		)
	}

	fmt.Fprintf(
		input.Out,
		"STAGE: provisioning fresh canonical GPT on %s\n",
		disk,
	)

	// Destructive authority belongs to installconfirm. This package has no
	// prompt/bypass of its own and must only be called after that gate.
	//
	// One root step (gjallar-root-disk, L213) opens the disk once, checks
	// that it is the confirmed disk by device number, disk sequence number,
	// size, model and serial, erases old signatures on every partition and
	// the disk, writes the new table and checks the result, all on that one
	// open file. Nothing here names the disk by path to a root tool.
	if err := partition(ctx, partitionRequest(p)); err != nil {
		return Result{}, fmt.Errorf("partition %s: %w", disk, err)
	}

	if err := runner.Run(
		ctx,
		"sudo",
		"udevadm",
		"settle",
	); err != nil {
		return Result{}, fmt.Errorf("settle fresh GPT devices: %w", err)
	}

	if err := verify(ctx, runner, p); err != nil {
		return Result{}, err
	}

	result := Result{
		DiskPath:     disk,
		ESPPARTUUID:  p.ESP.PARTUUID,
		RootPARTUUID: p.Root.Partition.PARTUUID,
	}
	if p.Recovery != nil {
		result.RecoveryPARTUUID = p.Recovery.PARTUUID
	}

	fmt.Fprintln(
		input.Out,
		"PASS: canonical fresh GPT created and verified",
	)

	return result, nil
}

// DiskOf is the identity the root steps check before they touch the disk.
func DiskOf(d diskplan.Disk) rootdisk.Disk {
	return rootdisk.Disk{
		Path:    strings.TrimSpace(d.Path),
		DevNum:  d.DevNum,
		DiskSeq: d.DiskSeq,
		Size:    d.SizeBytes,
		Model:   d.Model,
		Serial:  d.Serial,
		WWN:     d.WWN,
	}
}

// ClearESPRequest asks the root step to zero this run's ESP, found by its
// number on the confirmed disk and checked by size and PARTUUID.
// FormatFATRequest asks the root step to format a planned partition of p as
// FAT32 and mount it on mount below the new root ("boot" or "recovery").
func FormatFATRequest(p diskplan.Plan, part diskplan.Partition, mount string) rootdisk.Request {
	return rootdisk.Request{
		Op:   rootdisk.OpFormatFAT,
		Disk: DiskOf(p.TargetDisk),
		FAT: &rootdisk.FAT{
			Partition: rootdisk.Partition{
				Number:   part.Number,
				Size:     part.SizeBytes,
				PartUUID: strings.ToLower(part.PARTUUID),
			},
			Label: strings.TrimSpace(part.Filesystem.Label),
			Mount: mount,
		},
	}
}

func ClearESPRequest(p diskplan.Plan) rootdisk.Request {
	return rootdisk.Request{
		Op:   rootdisk.OpClearESP,
		Disk: DiskOf(p.TargetDisk),
		ESP: &rootdisk.Partition{
			Number:   p.ESP.Number,
			Size:     p.ESP.SizeBytes,
			PartUUID: strings.ToLower(p.ESP.PARTUUID),
		},
	}
}

// partitionRequest lists the partitions in canonical order: ESP, root,
// then recovery. sgdisk places each at the next aligned free sector.
func partitionRequest(p diskplan.Plan) rootdisk.Request {
	parts := []diskplan.Partition{p.ESP, p.Root.Partition}
	if p.Recovery != nil {
		parts = append(parts, *p.Recovery)
	}
	req := rootdisk.Request{
		Op:       rootdisk.OpPartition,
		Disk:     DiskOf(p.TargetDisk),
		DiskGUID: strings.ToLower(p.TargetDisk.GPTDiskGUID),
	}
	for _, part := range parts {
		req.Partitions = append(req.Partitions, rootdisk.Partition{
			Number:   part.Number,
			Size:     part.SizeBytes,
			TypeGUID: strings.ToLower(part.TypeGUID),
			Label:    part.Label,
			PartUUID: strings.ToLower(part.PARTUUID),
		})
	}
	return req
}

type tree struct {
	BlockDevices []device `json:"blockdevices"`
}

type device struct {
	Path     string   `json:"path"`
	Type     string   `json:"type"`
	PTType   string   `json:"pttype"`
	PTUUID   string   `json:"ptuuid"`
	MajMin   string   `json:"maj:min"`
	DiskSeq  uint64   `json:"disk-seq"`
	Children []device `json:"children"`

	PartN     uint   `json:"partn"`
	PartLabel string `json:"partlabel"`
	PartType  string `json:"parttype"`
	PartUUID  string `json:"partuuid"`
	Size      uint64 `json:"size"`
	FSType    string `json:"fstype"`
}

func verify(
	ctx context.Context,
	runner commandRunner,
	plan diskplan.Plan,
) error {
	raw, err := runner.Output(
		ctx,
		"lsblk",
		"-J",
		"-b",
		"-p",
		"-o",
		"PATH,TYPE,MAJ:MIN,DISK-SEQ,SIZE,FSTYPE,PTTYPE,PTUUID,PARTN,PARTLABEL,PARTTYPE,PARTUUID",
		"--",
		plan.TargetDisk.Path,
	)
	if err != nil {
		return fmt.Errorf("verify fresh GPT with lsblk: %w", err)
	}

	var got tree
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&got); err != nil {
		return fmt.Errorf("decode fresh GPT verification: %w", err)
	}
	var disk *device
	for i := range got.BlockDevices {
		candidate := &got.BlockDevices[i]
		if candidate.Type != "disk" {
			continue
		}
		if strings.TrimSpace(candidate.Path) != strings.TrimSpace(plan.TargetDisk.Path) {
			continue
		}

		if disk != nil {
			return fmt.Errorf(
				"fresh GPT verification resolved target disk %q more than once",
				plan.TargetDisk.Path,
			)
		}
		disk = candidate
	}

	if disk == nil {
		return fmt.Errorf(
			"fresh GPT verification did not resolve target disk %q",
			plan.TargetDisk.Path,
		)
	}

	if disk.Type != "disk" {
		return fmt.Errorf(
			"fresh GPT target changed block type to %q",
			disk.Type,
		)
	}
	// The root step checked the disk on its open file. This read goes by
	// path again, so it must still be that disk (L213).
	if strings.TrimSpace(disk.MajMin) != plan.TargetDisk.DevNum ||
		disk.DiskSeq != plan.TargetDisk.DiskSeq {
		return fmt.Errorf(
			"%s is no longer the disk that was confirmed (device %s, disk sequence number %d; the plan says %s, %d)",
			plan.TargetDisk.Path,
			strings.TrimSpace(disk.MajMin),
			disk.DiskSeq,
			plan.TargetDisk.DevNum,
			plan.TargetDisk.DiskSeq,
		)
	}
	if !strings.EqualFold(disk.PTType, "gpt") {
		return fmt.Errorf(
			"fresh target partition-table type is %q",
			disk.PTType,
		)
	}
	if !strings.EqualFold(
		disk.PTUUID,
		plan.TargetDisk.GPTDiskGUID,
	) {
		return fmt.Errorf(
			"fresh GPT disk GUID mismatch: got=%q expected=%q",
			disk.PTUUID,
			plan.TargetDisk.GPTDiskGUID,
		)
	}

	expected := map[uint]diskplan.Partition{
		plan.ESP.Number:            plan.ESP,
		plan.Root.Partition.Number: plan.Root.Partition,
	}
	if plan.Recovery != nil {
		expected[plan.Recovery.Number] = *plan.Recovery
	}

	actual := map[uint]device{}

	addPartition := func(part device) error {
		if part.Type != "part" {
			return nil
		}
		if part.PartN == 0 {
			return fmt.Errorf(
				"fresh GPT verification found partition without partition number",
			)
		}
		if _, exists := actual[part.PartN]; exists {
			return fmt.Errorf(
				"fresh GPT verification resolved partition %d more than once",
				part.PartN,
			)
		}
		actual[part.PartN] = part
		return nil
	}

	for _, child := range disk.Children {
		if err := addPartition(child); err != nil {
			return err
		}
	}

	for _, top := range got.BlockDevices {
		if top.Type != "part" {
			continue
		}
		if err := addPartition(top); err != nil {
			return err
		}
	}

	if len(actual) != len(expected) {
		return fmt.Errorf(
			"fresh GPT partition count mismatch: got=%d expected=%d",
			len(actual),
			len(expected),
		)
	}

	for number, want := range expected {
		gotPart, ok := actual[number]
		if !ok {
			return fmt.Errorf(
				"canonical partition %d is missing",
				number,
			)
		}
		if gotPart.Size != want.SizeBytes {
			return fmt.Errorf(
				"partition %d size mismatch: got=%d expected=%d",
				number,
				gotPart.Size,
				want.SizeBytes,
			)
		}
		if gotPart.PartLabel != want.Label {
			return fmt.Errorf(
				"partition %d label mismatch: got=%q expected=%q",
				number,
				gotPart.PartLabel,
				want.Label,
			)
		}
		if !strings.EqualFold(
			gotPart.PartType,
			want.TypeGUID,
		) {
			return fmt.Errorf(
				"partition %d type GUID mismatch",
				number,
			)
		}
		if !strings.EqualFold(
			gotPart.PartUUID,
			want.PARTUUID,
		) {
			return fmt.Errorf(
				"partition %d PARTUUID mismatch",
				number,
			)
		}
		if strings.TrimSpace(gotPart.FSType) != "" {
			return fmt.Errorf(
				"fresh partition %d unexpectedly contains filesystem %q",
				number,
				gotPart.FSType,
			)
		}
	}

	return nil
}
