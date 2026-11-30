// Package blockdev holds the checks the installer's root steps make on a
// disk or partition they hold open (gjallar-root-format,
// gjallar-root-disk). Each check reads the kernel's view of the open file,
// never a path that can change under it.
//
// The device number of an open block device stays with it until the last
// opener closes it: the driver frees the number (and the sdX, nvmeXnY or
// vdX name) only then. The disk sequence number (Linux 5.15+) is new for
// every disk and every media change and is never reused while the system
// runs. Together they say that an open file is the disk the user confirmed
// (L213).
package blockdev

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// SysDevBlock is the kernel's list of block devices by device number.
var SysDevBlock = "/sys/dev/block"

// OpenFlags never follow a link and never wait on a device.
const OpenFlags = unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_NOCTTY

// Device is one block device, opened once.
type Device struct {
	File *os.File
	Rdev uint64
	Size uint64
}

// Open opens path with mode (unix.O_RDONLY or unix.O_RDWR, plus
// unix.O_EXCL if wanted) and checks that it is a block device and not a
// link, a FIFO or a plain file.
func Open(path string, mode int) (Device, error) {
	fd, err := unix.Open(path, mode|OpenFlags, 0)
	if err != nil {
		return Device{}, fmt.Errorf("open %s: %w", path, err)
	}
	d := Device{File: os.NewFile(uintptr(fd), path)}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		d.File.Close()
		return Device{}, fmt.Errorf("check %s: %w", path, err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFBLK {
		d.File.Close()
		return Device{}, fmt.Errorf("%s is not a disk", path)
	}
	d.Rdev = st.Rdev
	// The end of a block device is its size, as BLKGETSIZE64 gives it.
	end, err := unix.Seek(fd, 0, io.SeekEnd)
	if err != nil {
		d.File.Close()
		return Device{}, fmt.Errorf("read the size of %s: %w", path, err)
	}
	d.Size = uint64(end)
	return d, nil
}

// Close closes the device.
func (d Device) Close() error { return d.File.Close() }

// DevName is the device number as the kernel writes it, "major:minor".
func (d Device) DevName() string { return DevName(d.Rdev) }

// DevName writes a device number as "major:minor".
func DevName(rdev uint64) string {
	return fmt.Sprintf("%d:%d", unix.Major(rdev), unix.Minor(rdev))
}

// Sys is the device's folder in sysfs.
func (d Device) Sys() string { return filepath.Join(SysDevBlock, d.DevName()) }

// IsPartition reports whether the device is a partition.
func (d Device) IsPartition() bool {
	_, err := os.Stat(filepath.Join(d.Sys(), "partition"))
	return err == nil
}

// DiskSeq is the disk sequence number of the open device. A partition
// reports the number of the disk it is on.
func (d Device) DiskSeq() (uint64, error) {
	var seq uint64
	if err := ioctlPtr(d.File, unix.BLKGETDISKSEQ, unsafe.Pointer(&seq)); err != nil {
		return 0, fmt.Errorf("read the disk sequence number of %s: %w", d.File.Name(), err)
	}
	if seq == 0 {
		return 0, fmt.Errorf("%s has no disk sequence number", d.File.Name())
	}
	return seq, nil
}

// ioctlPtr runs an ioctl that reads or writes through a pointer. x/sys has
// no helper for 64-bit values.
func ioctlPtr(f *os.File, req uintptr, arg unsafe.Pointer) error {
	conn, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var errno unix.Errno
	if err := conn.Control(func(fd uintptr) {
		_, _, errno = unix.Syscall(unix.SYS_IOCTL, fd, req, uintptr(arg))
	}); err != nil {
		return err
	}
	if errno != 0 {
		return errno
	}
	return nil
}

// RereadPartitions asks the kernel to read the partition table of the open
// disk again. It fails while a partition is open or the disk is held.
func (d Device) RereadPartitions() error {
	if err := ioctlPtr(d.File, unix.BLKRRPART, nil); err != nil {
		return fmt.Errorf("make the kernel read the new partitions of %s: %w", d.File.Name(), err)
	}
	return nil
}

// SectorSize is the logical sector size of the open disk.
func (d Device) SectorSize() (uint64, error) {
	var size int32
	if err := ioctlPtr(d.File, unix.BLKSSZGET, unsafe.Pointer(&size)); err != nil {
		return 0, fmt.Errorf("read the sector size of %s: %w", d.File.Name(), err)
	}
	if size < 512 || size&(size-1) != 0 {
		return 0, fmt.Errorf("%s reports a sector size of %d", d.File.Name(), size)
	}
	return uint64(size), nil
}

// ZeroOut writes zeros over [start, start+length) of the open device.
func (d Device) ZeroOut(start, length uint64) error {
	r := [2]uint64{start, length}
	if err := ioctlPtr(d.File, unix.BLKZEROOUT, unsafe.Pointer(&r)); err != nil {
		return fmt.Errorf("clear %s: %w", d.File.Name(), err)
	}
	return nil
}

// ParentDevName is the device number of the disk a partition sits on.
func (d Device) ParentDevName() (string, error) {
	// No filepath.Join: it would drop ".." before the kernel follows the
	// link, and the kernel must resolve ".." from the partition's real folder.
	data, err := os.ReadFile(d.Sys() + "/../dev")
	if err != nil {
		return "", fmt.Errorf("find the disk of %s: %w", d.File.Name(), err)
	}
	return strings.TrimSpace(string(data)), nil
}

// CheckIdentity checks that the open whole disk has the planned device
// number, disk sequence number and size.
func (d Device) CheckIdentity(devNum string, diskSeq, size uint64) error {
	if d.IsPartition() {
		return fmt.Errorf("%s is a partition, not a whole disk", d.File.Name())
	}
	if d.DevName() != devNum {
		return fmt.Errorf("%s is device %s, the plan says %s", d.File.Name(), d.DevName(), devNum)
	}
	if d.Size != size {
		return fmt.Errorf("%s has %d bytes, the plan says %d", d.File.Name(), d.Size, size)
	}
	return d.checkSeq(diskSeq)
}

// CheckOnDisk checks that the open partition sits on the planned disk.
func (d Device) CheckOnDisk(devNum string, diskSeq uint64) error {
	if !d.IsPartition() {
		return fmt.Errorf("%s is not a partition", d.File.Name())
	}
	parent, err := d.ParentDevName()
	if err != nil {
		return err
	}
	if parent != devNum {
		return fmt.Errorf("%s sits on device %s, the plan says %s", d.File.Name(), parent, devNum)
	}
	return d.checkSeq(diskSeq)
}

func (d Device) checkSeq(diskSeq uint64) error {
	seq, err := d.DiskSeq()
	if err != nil {
		return err
	}
	if seq != diskSeq {
		return fmt.Errorf(
			"%s is not the disk that was confirmed: its disk sequence number is %d, the plan says %d; it was swapped or changed",
			d.File.Name(), seq, diskSeq,
		)
	}
	return nil
}

// Holders lists what sits on the device (a crypt mapping, RAID, LVM).
func (d Device) Holders() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(d.Sys(), "holders"))
	if err != nil {
		return nil, fmt.Errorf("check what uses %s: %w", d.File.Name(), err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names, nil
}

// IsMounted reports whether a mount in this namespace comes from the
// device number dev ("major:minor").
func IsMounted(dev string) (bool, error) {
	data, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return false, fmt.Errorf("read the mounts: %w", err)
	}
	for line := range strings.Lines(string(data)) {
		fields := strings.Fields(line)
		if len(fields) > 2 && fields[2] == dev {
			return true, nil
		}
	}
	return false, nil
}

// CheckUnused checks that nothing sits on the device and that it is not
// mounted.
func (d Device) CheckUnused() error {
	holders, err := d.Holders()
	if err != nil {
		return err
	}
	if len(holders) != 0 {
		return fmt.Errorf("%s is in use by %s", d.File.Name(), holders[0])
	}
	mounted, err := IsMounted(d.DevName())
	if err != nil {
		return err
	}
	if mounted {
		return fmt.Errorf("%s is mounted", d.File.Name())
	}
	return nil
}

// ErrNotExclusive means another user holds the device or one of its
// partitions: a mount, a mapping, swap or another program.
var ErrNotExclusive = errors.New("in use by another program or mount")

// ProbeExclusive opens the device once more with O_EXCL through the open
// file and closes it again. The kernel refuses that while anything holds
// the device, or for a disk, any of its partitions.
func (d Device) ProbeExclusive() error {
	fd, err := unix.Open(fmt.Sprintf("/proc/self/fd/%d", d.File.Fd()), unix.O_RDONLY|unix.O_EXCL|OpenFlags&^unix.O_NOFOLLOW, 0)
	if errors.Is(err, unix.EBUSY) {
		return fmt.Errorf("%s is %w", d.File.Name(), ErrNotExclusive)
	}
	if err != nil {
		return fmt.Errorf("check that nothing else uses %s: %w", d.File.Name(), err)
	}
	return unix.Close(fd)
}

// LastLine is the last line of a tool's errors, printable ASCII only, at
// most 200 characters.
func LastLine(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	var b strings.Builder
	for _, r := range lines[len(lines)-1] {
		if r >= 0x20 && r != 0x7f && r < 0x80 {
			b.WriteRune(r)
		}
	}
	text := strings.TrimSpace(b.String())
	if len(text) > 200 {
		text = text[:200] + "…"
	}
	return text
}
