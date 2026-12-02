// Package rootdisk is the root step that writes the partition table of a
// fresh install, formats and mounts its EFI and recovery partitions, and,
// after a failed install, clears its EFI partition (gjallar-root-disk, L213).
//
// The step opens the whole disk once and checks on that open file that it
// is the disk the user confirmed: device number, disk sequence number, size,
// and model and serial or WWN. Every later step works on that open file:
// the tools get it as /proc/self/fd/3, and the partitions are found through
// the kernel's view of the open disk, never by a name under /dev that can
// point to a new disk in between. While it works, the step holds the BSD
// lock on the whole disk that systemd's block device locking rules name, so
// udev does not read the half-written table.
package rootdisk

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/JadeOpenServices/gjallarOS/internal/blockdev"
	"github.com/JadeOpenServices/gjallarOS/internal/capped"
	"github.com/JadeOpenServices/gjallarOS/internal/installer/diskplan"
	"golang.org/x/sys/unix"
)

// The tools, set at build time to store paths (pkgs/gjallar-installer).
var (
	Wipefs = "/run/current-system/sw/bin/wipefs"
	Sgdisk = "/run/current-system/sw/bin/sgdisk"
	Lsblk  = "/run/current-system/sw/bin/lsblk"
	// Mkfsvfat formats the EFI and recovery partitions.
	Mkfsvfat = "/run/current-system/sw/bin/mkfs.vfat"
)

// TargetRoot is where the new root is mounted. OpFormatFAT mounts only in
// the folders FATMounts names below it. A variable for the tests.
var TargetRoot = "/mnt"

// toolEnv is the whole environment the tools start with.
var toolEnv = []string{"PATH=/run/current-system/sw/bin", "LC_ALL=C"}

// The operations.
const (
	OpPartition = "partition"
	OpClearESP  = "clear-esp"
	OpFormatFAT = "format-fat"
)

// FATMounts are the folders below TargetRoot that OpFormatFAT mounts on.
var FATMounts = []string{"boot", "recovery"}

const (
	// MaxRequest caps the request on stdin.
	MaxRequest = 4096
	maxStderr  = 4096
	maxLsblk   = 4096
	mib        = 1024 * 1024
	// maxPartitions caps the plan; a fresh install has three.
	maxPartitions = 8
)

var (
	devNumPattern = regexp.MustCompile(`^[0-9]{1,10}:[0-9]{1,10}$`)
	guidPattern   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	labelPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,36}$`)
	// fatLabelPattern is a FAT volume label: at most 11 characters, upper
	// case, as mkfs.vfat writes it without a warning, and no leading dash
	// that could read as an option. Empty means none.
	fatLabelPattern = regexp.MustCompile(`^([A-Z0-9_][A-Z0-9_-]{0,10})?$`)
	// identPattern is what a model, serial or WWN may hold: lsblk's own
	// text, without control characters.
	identPattern = regexp.MustCompile(`^[ -~]{0,128}$`)
)

// Request is the one JSON value the step reads on stdin.
type Request struct {
	Op   string `json:"op"`
	Disk Disk   `json:"disk"`
	// DiskGUID and Partitions are for OpPartition.
	DiskGUID   string      `json:"diskGUID,omitempty"`
	Partitions []Partition `json:"partitions,omitempty"`
	// ESP is for OpClearESP.
	ESP *Partition `json:"esp,omitempty"`
	// FAT is for OpFormatFAT.
	FAT *FAT `json:"fat,omitempty"`
}

// FAT asks for one planned partition to be formatted as FAT32 and mounted
// on TargetRoot/Mount.
type FAT struct {
	// Partition names the number, size and PARTUUID only.
	Partition Partition `json:"partition"`
	Label     string    `json:"label"`
	// Mount is one of FATMounts.
	Mount string `json:"mount"`
}

// Disk is the disk the user confirmed.
type Disk struct {
	Path    string `json:"path"`
	DevNum  string `json:"devnum"`
	DiskSeq uint64 `json:"diskseq"`
	Size    uint64 `json:"size"`
	Model   string `json:"model"`
	Serial  string `json:"serial"`
	WWN     string `json:"wwn"`
}

// Partition is one planned partition. OpClearESP needs only Number, Size and
// PartUUID.
type Partition struct {
	Number   uint   `json:"number"`
	Size     uint64 `json:"size"`
	TypeGUID string `json:"typeGUID,omitempty"`
	Label    string `json:"label,omitempty"`
	PartUUID string `json:"partUUID"`
}

// Result is the step's answer.
type Result struct {
	Op string `json:"op"`
}

// Run reads one request from in, runs it, and writes the result to out.
func Run(in io.Reader, out io.Writer) error {
	req, err := ReadRequest(in)
	if err != nil {
		return err
	}
	disk, err := openDisk(req.Disk)
	if err != nil {
		return err
	}
	defer disk.Close()

	switch req.Op {
	case OpPartition:
		err = partition(disk, req)
	case OpClearESP:
		err = clearESP(disk, req.Disk, *req.ESP)
	case OpFormatFAT:
		err = formatFAT(disk, req.Disk, *req.FAT)
	}
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(Result{Op: req.Op})
}

// ReadRequest reads and checks one request.
func ReadRequest(in io.Reader) (Request, error) {
	data, err := io.ReadAll(io.LimitReader(in, MaxRequest+1))
	if err != nil {
		return Request{}, fmt.Errorf("read the request: %w", err)
	}
	if len(data) > MaxRequest {
		return Request{}, fmt.Errorf("the request is over %d bytes", MaxRequest)
	}
	var req Request
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return Request{}, fmt.Errorf("read the request: %w", err)
	}
	if dec.More() {
		return Request{}, errors.New("the request has more than one value")
	}
	return req, req.check()
}

func (req Request) check() error {
	if err := req.Disk.check(); err != nil {
		return err
	}
	if req.Op != OpFormatFAT && req.FAT != nil {
		return errors.New("only a format-fat request has a FAT field")
	}
	switch req.Op {
	case OpPartition:
		if req.ESP != nil {
			return errors.New("a partition request has no ESP field")
		}
		if !guidPattern.MatchString(req.DiskGUID) {
			return errors.New("the request has no lower-case disk GUID")
		}
		if len(req.Partitions) == 0 || len(req.Partitions) > maxPartitions {
			return fmt.Errorf("the request must name 1 to %d partitions", maxPartitions)
		}
		var total uint64
		seen := map[uint]bool{}
		for _, p := range req.Partitions {
			if err := p.check(); err != nil {
				return err
			}
			if !guidPattern.MatchString(p.TypeGUID) || !labelPattern.MatchString(p.Label) {
				return fmt.Errorf("partition %d needs a lower-case type GUID and a plain label", p.Number)
			}
			if seen[p.Number] {
				return fmt.Errorf("partition %d is named twice", p.Number)
			}
			seen[p.Number] = true
			// Checked before the sum, so the sum cannot wrap around.
			if p.Size >= req.Disk.Size-total {
				return errors.New("the partitions do not fit on the disk")
			}
			total += p.Size
		}
	case OpClearESP:
		if req.DiskGUID != "" || len(req.Partitions) != 0 {
			return errors.New("a clear-esp request names only the disk and the ESP")
		}
		if req.ESP == nil {
			return errors.New("the request does not name the ESP")
		}
		if err := req.ESP.check(); err != nil {
			return err
		}
		if req.ESP.TypeGUID != "" || req.ESP.Label != "" {
			return errors.New("a clear-esp request names only the ESP's number, size and PARTUUID")
		}
	case OpFormatFAT:
		if req.DiskGUID != "" || len(req.Partitions) != 0 || req.ESP != nil {
			return errors.New("a format-fat request names only the disk and the FAT partition")
		}
		if req.FAT == nil {
			return errors.New("the request does not name the FAT partition")
		}
		f := req.FAT
		if err := f.Partition.check(); err != nil {
			return err
		}
		if f.Partition.TypeGUID != "" || f.Partition.Label != "" {
			return errors.New("a format-fat request names only the partition's number, size and PARTUUID")
		}
		if !fatLabelPattern.MatchString(f.Label) {
			return fmt.Errorf("%q is not a FAT label: at most 11 of A-Z, 0-9, _ and -, not starting with -", f.Label)
		}
		if !slices.Contains(FATMounts, f.Mount) {
			return fmt.Errorf("%q is not a folder the FAT partition may be mounted on", f.Mount)
		}
	default:
		return fmt.Errorf("unknown operation %q", req.Op)
	}
	return nil
}

func (d Disk) check() error {
	if !strings.HasPrefix(d.Path, "/dev/") || filepath.Clean(d.Path) != d.Path {
		return fmt.Errorf("%q is not a plain /dev path", d.Path)
	}
	if !devNumPattern.MatchString(d.DevNum) || d.DiskSeq == 0 || d.Size == 0 {
		return errors.New("the request does not name the confirmed disk")
	}
	for _, s := range []string{d.Model, d.Serial, d.WWN} {
		if !identPattern.MatchString(s) {
			return errors.New("the disk's model, serial or WWN holds characters lsblk does not write")
		}
	}
	if strings.TrimSpace(d.WWN) == "" && strings.TrimSpace(d.Serial) == "" {
		return errors.New("the request names neither a serial nor a WWN")
	}
	return nil
}

func (p Partition) check() error {
	if p.Number == 0 || p.Number > 128 {
		return fmt.Errorf("partition number %d is not 1 to 128", p.Number)
	}
	if p.Size == 0 || p.Size%mib != 0 {
		return fmt.Errorf("partition %d size %d is not a whole number of MiB", p.Number, p.Size)
	}
	if !guidPattern.MatchString(p.PartUUID) {
		return fmt.Errorf("partition %d has no lower-case PARTUUID", p.Number)
	}
	return nil
}

// openDisk opens the confirmed disk, takes its lock and checks that it is
// the disk the user confirmed. Each operation then checks what it needs
// unused: the whole disk for partition and clear-esp, one partition for
// format-fat, which runs while the new root is open and mounted.
func openDisk(want Disk) (blockdev.Device, error) {
	d, err := blockdev.Open(want.Path, unix.O_RDWR)
	if err != nil {
		return d, err
	}
	if err := checkDisk(d, want); err != nil {
		d.Close()
		return blockdev.Device{}, err
	}
	return d, nil
}

func checkDisk(d blockdev.Device, want Disk) error {
	// The lock comes first and stays until the disk is closed. udev skips
	// a disk while someone holds it; systemd-repart and other tools that
	// follow the rules wait or stop.
	if err := unix.Flock(int(d.File.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("lock %s: another program is working on it (%w)", d.File.Name(), err)
	}
	if err := d.CheckIdentity(want.DevNum, want.DiskSeq, want.Size); err != nil {
		return err
	}
	return checkLsblk(d, want)
}

// checkFree checks that nothing uses the disk or any of its partitions.
func checkFree(d blockdev.Device) error {
	if err := d.CheckUnused(); err != nil {
		return err
	}
	parts, err := partitions(d)
	if err != nil {
		return err
	}
	for _, p := range parts {
		if err := p.checkUnused(); err != nil {
			return err
		}
	}
	return d.ProbeExclusive()
}

type lsblkDisk struct {
	MajMin  string `json:"maj:min"`
	DiskSeq uint64 `json:"disk-seq"`
	Size    uint64 `json:"size"`
	Model   string `json:"model"`
	Serial  string `json:"serial"`
	WWN     string `json:"wwn"`
}

// checkLsblk compares the model, serial and WWN lsblk reports for the open
// disk with the plan, the same way the confirm step does.
func checkLsblk(d blockdev.Device, want Disk) error {
	out, err := tool(d, Lsblk, "-J", "-b", "-d", "-o", "MAJ:MIN,DISK-SEQ,SIZE,MODEL,SERIAL,WWN", "--", "/proc/self/fd/3")
	if err != nil {
		return err
	}
	var got struct {
		BlockDevices []lsblkDisk `json:"blockdevices"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		return fmt.Errorf("read lsblk's view of %s: %w", d.File.Name(), err)
	}
	if len(got.BlockDevices) != 1 {
		return fmt.Errorf("lsblk did not name %s once", d.File.Name())
	}
	return compareIdentity(got.BlockDevices[0], d, want)
}

func compareIdentity(got lsblkDisk, d blockdev.Device, want Disk) error {
	if got.MajMin != d.DevName() || got.DiskSeq != want.DiskSeq || got.Size != want.Size {
		return fmt.Errorf("lsblk sees %s as another disk", d.File.Name())
	}
	if strings.TrimSpace(got.Model) != strings.TrimSpace(want.Model) {
		return fmt.Errorf("%s has another model than the confirmed disk", d.File.Name())
	}
	if wwn := strings.TrimSpace(want.WWN); wwn != "" {
		if strings.TrimSpace(got.WWN) != wwn {
			return fmt.Errorf("%s has another WWN than the confirmed disk", d.File.Name())
		}
		return nil
	}
	if serial := strings.TrimSpace(want.Serial); serial == "" || strings.TrimSpace(got.Serial) != serial {
		return fmt.Errorf("%s has another serial than the confirmed disk", d.File.Name())
	}
	return nil
}

// part is one partition of the open disk as sysfs lists it.
type part struct {
	Name   string
	DevNum string
	Number uint
	// Start and Sectors are in 512-byte units, as sysfs writes them.
	Start, Sectors uint64
}

// partitions lists the partitions of the open disk from the disk's own
// folder in sysfs, which belongs to the open device number.
func partitions(d blockdev.Device) ([]part, error) {
	dir, err := filepath.EvalSymlinks(d.Sys())
	if err != nil {
		return nil, fmt.Errorf("find the partitions of %s: %w", d.File.Name(), err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("find the partitions of %s: %w", d.File.Name(), err)
	}
	var parts []part
	for _, e := range entries {
		// Partitions are real folders. The disk folder also holds plain
		// files and links (device, subsystem, bdi) that lead elsewhere.
		if !e.IsDir() {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		number, err := readUint(filepath.Join(sub, "partition"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		p := part{Name: e.Name(), Number: uint(number)}
		if p.DevNum, err = readText(filepath.Join(sub, "dev")); err != nil {
			return nil, err
		}
		if p.Start, err = readUint(filepath.Join(sub, "start")); err != nil {
			return nil, err
		}
		if p.Sectors, err = readUint(filepath.Join(sub, "size")); err != nil {
			return nil, err
		}
		if !devNumPattern.MatchString(p.DevNum) || !labelPattern.MatchString(p.Name) {
			return nil, fmt.Errorf("sysfs lists an odd partition %q", p.Name)
		}
		parts = append(parts, p)
	}
	return parts, nil
}

func (p part) checkUnused() error {
	holders, err := os.ReadDir(filepath.Join(blockdev.SysDevBlock, p.DevNum, "holders"))
	if err != nil {
		return fmt.Errorf("check what uses %s: %w", p.Name, err)
	}
	if len(holders) != 0 {
		return fmt.Errorf("%s is in use by %s", p.Name, holders[0].Name())
	}
	mounted, err := blockdev.IsMounted(p.DevNum)
	if err != nil {
		return err
	}
	if mounted {
		return fmt.Errorf("%s is mounted", p.Name)
	}
	return nil
}

// open opens the partition by its kernel name and checks that the node is
// the partition sysfs lists, on the confirmed disk.
func (p part) open(want Disk, mode int) (blockdev.Device, error) {
	d, err := blockdev.Open("/dev/"+p.Name, mode)
	if err != nil {
		return d, err
	}
	if d.DevName() != p.DevNum {
		d.Close()
		return blockdev.Device{}, fmt.Errorf("/dev/%s is device %s, not partition %s", p.Name, d.DevName(), p.DevNum)
	}
	if err := d.CheckOnDisk(want.DevNum, want.DiskSeq); err != nil {
		d.Close()
		return blockdev.Device{}, err
	}
	return d, nil
}

// partition clears the old signatures and writes the planned table.
func partition(disk blockdev.Device, req Request) error {
	if err := checkFree(disk); err != nil {
		return err
	}
	old, err := partitions(disk)
	if err != nil {
		return err
	}
	// sgdisk --zap-all removes only the tables. Old file system and LUKS
	// signatures at the offsets the new layout reuses would stay, so clear
	// them while the old partitions still exist.
	for _, p := range old {
		pd, err := p.open(req.Disk, unix.O_RDWR)
		if err != nil {
			return err
		}
		_, err = tool(pd, Wipefs, "--all", "--", "/proc/self/fd/3")
		pd.Close()
		if err != nil {
			return err
		}
	}
	steps := [][]string{
		{Wipefs, "--all", "--", "/proc/self/fd/3"},
		{Sgdisk, "--zap-all", "/proc/self/fd/3"},
		SgdiskArgs(req.DiskGUID, req.Partitions),
	}
	for _, s := range steps {
		if _, err := tool(disk, s[0], s[1:]...); err != nil {
			return err
		}
	}
	// No partition is open and udev keeps off while the lock is held, so
	// the kernel can read the new table now.
	if err := disk.RereadPartitions(); err != nil {
		return err
	}
	if err := checkSeqStill(disk, req.Disk); err != nil {
		return err
	}
	now, err := partitions(disk)
	if err != nil {
		return err
	}
	return checkLayout(now, req.Partitions)
}

// SgdiskArgs is the sgdisk call that writes the planned table, in plan
// order. Each partition starts at the next aligned free sector.
func SgdiskArgs(diskGUID string, parts []Partition) []string {
	args := []string{Sgdisk, "--disk-guid=" + diskGUID}
	for _, p := range parts {
		n := strconv.FormatUint(uint64(p.Number), 10)
		args = append(args,
			"--new="+n+":0:+"+strconv.FormatUint(p.Size/mib, 10)+"M",
			"--typecode="+n+":"+p.TypeGUID,
			"--change-name="+n+":"+p.Label,
			"--partition-guid="+n+":"+p.PartUUID,
		)
	}
	return append(args, "/proc/self/fd/3")
}

// checkLayout checks that the kernel sees exactly the planned partitions
// with the planned sizes.
func checkLayout(got []part, want []Partition) error {
	if len(got) != len(want) {
		return fmt.Errorf("the kernel sees %d partitions, the plan has %d", len(got), len(want))
	}
	byNumber := map[uint]part{}
	for _, p := range got {
		byNumber[p.Number] = p
	}
	for _, w := range want {
		p, ok := byNumber[w.Number]
		if !ok {
			return fmt.Errorf("the kernel does not see partition %d", w.Number)
		}
		if p.Sectors*512 != w.Size {
			return fmt.Errorf("partition %d has %d bytes, the plan says %d", w.Number, p.Sectors*512, w.Size)
		}
	}
	return nil
}

func checkSeqStill(d blockdev.Device, want Disk) error {
	seq, err := d.DiskSeq()
	if err != nil {
		return err
	}
	if seq != want.DiskSeq {
		return fmt.Errorf("%s changed while it was partitioned: its disk sequence number is now %d", d.File.Name(), seq)
	}
	return nil
}

// clearESP writes zeros over the EFI partition of a failed install. The
// partition must be the planned one: its number, size and place in sysfs,
// and its PARTUUID in the disk's own partition table.
func clearESP(disk blockdev.Device, want Disk, esp Partition) error {
	if err := checkFree(disk); err != nil {
		return err
	}
	pd, _, err := openPlanned(disk, want, esp, unix.O_RDWR|unix.O_EXCL)
	if err != nil {
		return err
	}
	defer pd.Close()
	return pd.ZeroOut(0, pd.Size)
}

// openPlanned finds a planned partition by its number, size and place in
// sysfs and its PARTUUID in the disk's own partition table, and opens it.
func openPlanned(disk blockdev.Device, want Disk, planned Partition, mode int) (blockdev.Device, part, error) {
	sector, err := disk.SectorSize()
	if err != nil {
		return blockdev.Device{}, part{}, err
	}
	entry, err := ReadEntry(disk.File, sector, planned.Number)
	if err != nil {
		return blockdev.Device{}, part{}, err
	}
	if entry.PartUUID != planned.PartUUID {
		return blockdev.Device{}, part{}, fmt.Errorf("partition %d of %s is not the one this install made", planned.Number, disk.File.Name())
	}
	parts, err := partitions(disk)
	if err != nil {
		return blockdev.Device{}, part{}, err
	}
	i := slices.IndexFunc(parts, func(p part) bool { return p.Number == planned.Number })
	if i < 0 {
		return blockdev.Device{}, part{}, fmt.Errorf("the kernel does not see partition %d of %s", planned.Number, disk.File.Name())
	}
	p := parts[i]
	if err := matchEntry(p, entry, sector, planned.Size); err != nil {
		return blockdev.Device{}, part{}, err
	}
	if err := p.checkUnused(); err != nil {
		return blockdev.Device{}, part{}, err
	}
	pd, err := p.open(want, mode)
	if err != nil {
		return blockdev.Device{}, part{}, err
	}
	if pd.Size != planned.Size {
		pd.Close()
		return blockdev.Device{}, part{}, fmt.Errorf("%s has %d bytes, the plan says %d", pd.File.Name(), pd.Size, planned.Size)
	}
	return pd, p, nil
}

// formatFAT formats a planned partition as FAT32 and mounts it on its
// folder below TargetRoot with diskplan.PrivateFATMasks. mkfs.vfat gets the
// open partition as /proc/self/fd/3. The mount names the partition by its
// kernel name; the open partition keeps that device number from being
// given to another disk, and the mounted folder must then be on that
// device number.
func formatFAT(disk blockdev.Device, want Disk, f FAT) error {
	// Not O_EXCL: mkfs.vfat opens the partition exclusively itself.
	pd, p, err := openPlanned(disk, want, f.Partition, unix.O_RDWR)
	if err != nil {
		return err
	}
	defer pd.Close()
	args := []string{"-F", "32"}
	if f.Label != "" {
		args = append(args, "-n", f.Label)
	}
	if _, err := tool(pd, Mkfsvfat, append(args, "/proc/self/fd/3")...); err != nil {
		return err
	}
	root, err := openOwnDir(unix.AT_FDCWD, TargetRoot)
	if err != nil {
		return err
	}
	defer unix.Close(root)
	if err := mountFAT(root, f.Mount, "/dev/"+p.Name, pd.Rdev); err != nil {
		return err
	}
	if err := checkSeqStill(disk, want); err != nil {
		unmountAt(root, f.Mount)
		return err
	}
	if err := pd.CheckOnDisk(want.DevNum, want.DiskSeq); err != nil {
		unmountAt(root, f.Mount)
		return err
	}
	return nil
}

// mountFAT makes the folder name in root and mounts source on it. Every
// step works on open folders and never follows a link. The folder must be
// root's, not writable by others and not a mount already. After the mount
// the folder must be on device rdev.
func mountFAT(root int, name, source string, rdev uint64) error {
	var rootSt unix.Stat_t
	if err := unix.Fstat(root, &rootSt); err != nil {
		return fmt.Errorf("check %s: %w", TargetRoot, err)
	}
	if err := unix.Mkdirat(root, name, 0o755); err != nil && !errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("make %s/%s: %w", TargetRoot, name, err)
	}
	dir, err := openOwnDir(root, name)
	if err != nil {
		return err
	}
	defer unix.Close(dir)
	var st unix.Stat_t
	if err := unix.Fstat(dir, &st); err != nil {
		return fmt.Errorf("check %s/%s: %w", TargetRoot, name, err)
	}
	if st.Dev != rootSt.Dev {
		return fmt.Errorf("%s/%s is a mount already", TargetRoot, name)
	}
	// Mounting on the open folder: nothing can put a link in its place.
	target := fmt.Sprintf("/proc/self/fd/%d", dir)
	if err := unix.Mount(source, target, "vfat", 0, diskplan.PrivateFATMasks); err != nil {
		return fmt.Errorf("mount %s on %s/%s: %w", source, TargetRoot, name, err)
	}
	mounted, err := openOwnDir(root, name)
	if err != nil {
		unmountAt(root, name)
		return err
	}
	defer unix.Close(mounted)
	if err := unix.Fstat(mounted, &st); err != nil {
		unmountAt(root, name)
		return fmt.Errorf("check %s/%s: %w", TargetRoot, name, err)
	}
	if st.Dev != rdev {
		unmountAt(root, name)
		return fmt.Errorf("%s/%s holds device %s after the mount, not %s", TargetRoot, name, blockdev.DevName(st.Dev), blockdev.DevName(rdev))
	}
	return nil
}

// openOwnDir opens name in dir without following a link and checks that it
// is a folder that belongs to root and that only root can write to.
func openOwnDir(dir int, name string) (int, error) {
	path := name
	if dir != unix.AT_FDCWD {
		path = TargetRoot + "/" + name
	}
	fd, err := unix.Openat(dir, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1, fmt.Errorf("open %s: %w", path, err)
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		unix.Close(fd)
		return -1, fmt.Errorf("check %s: %w", path, err)
	}
	if st.Uid != 0 || st.Mode&0o022 != 0 {
		unix.Close(fd)
		return -1, fmt.Errorf("%s is not root's alone", path)
	}
	return fd, nil
}

// unmountAt undoes a mount on name in root, found through the open folder.
func unmountAt(root int, name string) {
	fd, err := unix.Openat(root, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	defer unix.Close(fd)
	_ = unix.Unmount(fmt.Sprintf("/proc/self/fd/%d", fd), 0)
}

func matchEntry(p part, e Entry, sector, size uint64) error {
	units := sector / 512
	if e.FirstLBA*units != p.Start || (e.LastLBA-e.FirstLBA+1)*units != p.Sectors || p.Sectors*512 != size {
		return fmt.Errorf("partition %d is not where the partition table and the plan put it", p.Number)
	}
	return nil
}

// Entry is one GPT partition entry.
type Entry struct {
	PartUUID          string
	FirstLBA, LastLBA uint64
}

const (
	gptSignature = "EFI PART"
	maxEntries   = 1024
)

// ReadEntry reads entry number (1-based) of the primary GPT of dev.
func ReadEntry(dev io.ReaderAt, sector uint64, number uint) (Entry, error) {
	hdr := make([]byte, 92)
	if _, err := dev.ReadAt(hdr, int64(sector)); err != nil {
		return Entry{}, fmt.Errorf("read the partition table: %w", err)
	}
	if string(hdr[:8]) != gptSignature {
		return Entry{}, errors.New("the disk has no GPT partition table")
	}
	le := binary.LittleEndian
	entriesLBA := le.Uint64(hdr[72:80])
	count := le.Uint32(hdr[80:84])
	size := le.Uint32(hdr[84:88])
	if size < 128 || size > 4096 || size&(size-1) != 0 || count == 0 || count > maxEntries || entriesLBA < 2 {
		return Entry{}, errors.New("the GPT header is not one gjallarOS can read")
	}
	if number == 0 || uint64(number) > uint64(count) {
		return Entry{}, fmt.Errorf("the partition table has no entry %d", number)
	}
	raw := make([]byte, 128)
	off := entriesLBA*sector + uint64(number-1)*uint64(size)
	if _, err := dev.ReadAt(raw, int64(off)); err != nil {
		return Entry{}, fmt.Errorf("read partition entry %d: %w", number, err)
	}
	e := Entry{
		PartUUID: guidString(raw[16:32]),
		FirstLBA: le.Uint64(raw[32:40]),
		LastLBA:  le.Uint64(raw[40:48]),
	}
	if e.FirstLBA == 0 || e.LastLBA < e.FirstLBA {
		return Entry{}, fmt.Errorf("partition entry %d is empty", number)
	}
	return e, nil
}

// guidString writes a GPT GUID: the first three fields are little-endian.
func guidString(b []byte) string {
	le := binary.LittleEndian
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x", le.Uint32(b[0:4]), le.Uint16(b[4:6]), le.Uint16(b[6:8]), b[8:10], b[10:16])
}

// tool runs a tool on the open device, which it sees as /proc/self/fd/3.
func tool(d blockdev.Device, name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = toolEnv
	cmd.ExtraFiles = []*os.File{d.File}
	stdout := &capped.Writer{Max: maxLsblk}
	stderr := &capped.Writer{Max: maxStderr}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		step := filepath.Base(name)
		if text := blockdev.LastLine(stderr.String()); text != "" {
			return nil, fmt.Errorf("%s on %s: %s", step, d.File.Name(), text)
		}
		return nil, fmt.Errorf("%s on %s: %w", step, d.File.Name(), err)
	}
	if stdout.Over() {
		return nil, fmt.Errorf("%s wrote more than %d bytes", filepath.Base(name), maxLsblk)
	}
	return stdout.Bytes(), nil
}

func readText(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func readUint(path string) (uint64, error) {
	text, err := readText(path)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(text, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", path, err)
	}
	return n, nil
}
