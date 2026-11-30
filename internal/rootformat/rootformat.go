// Package rootformat is the root step that makes the encrypted root of a
// fresh install (L212, Q346, Q347). One request does all of it: format the
// partition, read the volume key back, compute the key check for
// fixate-volume-key= and open the new container as cryptroot.
//
// The partition is opened once. cryptsetup gets that open file as
// /proc/self/fd/3 for every step and never the path again: libcryptsetup
// opens the path it is given several times and puts it into the device
// mapper table, so a /dev node swapped between steps could otherwise make
// the steps act on different disks. The LUKS UUID is read from that file
// before the key dump, the dump must name the same UUID, and the new
// mapping must sit on the same major:minor.
//
// The volume key never leaves this process: only the key check, a one-way
// HMAC of it, goes out. The passphrase comes on stdin and goes to cryptsetup
// on stdin, never on a command line or in a file.
package rootformat

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/JadeOpenServices/gjallarOS/internal/capped"
)

// Mapping is the name of the open root container. The key check covers it,
// so the installed system must open the disk under the same name
// (freshdiskplan, boot.initrd.luks.devices.cryptroot).
const Mapping = "cryptroot"

const (
	// MaxRequest caps the JSON read from stdin.
	MaxRequest = 4 << 10
	// maxKey caps the passphrase.
	maxKey = 1024
	// maxDump caps what luksDump may write: a header summary and one key.
	maxDump = 8 << 10
	// maxStderr caps what is kept of a tool's errors.
	maxStderr = 4096
	// childFD is the number the partition gets in cryptsetup.
	childFD = 3
)

// Cryptsetup is run by absolute path, never through PATH (L114). The
// installer package sets its store path.
var Cryptsetup = "/run/current-system/sw/bin/cryptsetup"

// toolEnv is the whole environment of cryptsetup: libdevmapper and
// libcryptsetup read variables such as DM_DEV_DIR.
var toolEnv = []string{"PATH=/run/current-system/sw/bin", "LC_ALL=C"}

// The kernel's views of block devices and of device mapper names.
const (
	sysDevBlock = "/sys/dev/block"
	devMapper   = "/dev/mapper"
)

// Request is the one request the step takes.
type Request struct {
	// Partition is the root partition, a /dev path that is not a link.
	Partition string `json:"partition"`
	// Size is the partition size in bytes from the disk plan.
	Size uint64 `json:"size"`
	// Key is the passphrase for the first key slot, exactly these bytes.
	Key []byte `json:"key"`
}

// Result is the answer. Neither field is secret.
type Result struct {
	LUKSUUID string `json:"luksUUID"`
	KeyCheck string `json:"keyCheck"`
}

var (
	uuidPattern     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	keyCheckPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Check refuses an answer that is not what this step writes: the caller
// puts both values into the new system's configuration.
func (r Result) Check() error {
	if !uuidPattern.MatchString(r.LUKSUUID) {
		return fmt.Errorf("LUKS UUID %q is not a lowercase UUID", r.LUKSUUID)
	}
	if !keyCheckPattern.MatchString(r.KeyCheck) {
		return errors.New("key check is not 64 lowercase hex digits")
	}
	return nil
}

// Run reads one request from in, does the step and writes the result to
// out. A failure after the container was opened closes it again.
func Run(in io.Reader, out io.Writer) error {
	req, err := readRequest(in)
	defer clear(req.Key)
	if err != nil {
		return err
	}
	part, err := openPartition(req.Partition, req.Size)
	if err != nil {
		return err
	}
	defer part.Close()

	res, err := formatAndOpen(part, req.Key)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(res)
}

func readRequest(in io.Reader) (Request, error) {
	data, err := io.ReadAll(io.LimitReader(in, MaxRequest+1))
	defer clear(data)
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
		return req, fmt.Errorf("read the request: %w", err)
	}
	if dec.More() {
		return req, errors.New("the request has more than one value")
	}
	if !strings.HasPrefix(req.Partition, "/dev/") || filepath.Clean(req.Partition) != req.Partition {
		return req, fmt.Errorf("%q is not a plain /dev path", req.Partition)
	}
	if req.Size == 0 {
		return req, errors.New("the request has no partition size")
	}
	if len(req.Key) == 0 || len(req.Key) > maxKey {
		return req, fmt.Errorf("the passphrase must be 1 to %d bytes", maxKey)
	}
	return req, nil
}

// partition is the root partition, opened once.
type partition struct {
	file *os.File
	rdev uint64
}

func (p partition) Close() error { return p.file.Close() }

// devName is the partition's major:minor as the kernel writes it.
func (p partition) devName() string {
	return fmt.Sprintf("%d:%d", unix.Major(p.rdev), unix.Minor(p.rdev))
}

// openPartition opens path without following a link and checks that it is
// a partition of the planned size that nothing uses: no holder (a mapping,
// RAID or LVM on it) and no mount.
func openPartition(path string, size uint64) (partition, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	if err != nil {
		return partition{}, fmt.Errorf("open %s: %w", path, err)
	}
	p := partition{file: os.NewFile(uintptr(fd), path)}
	fail := func(err error) (partition, error) {
		p.file.Close()
		return partition{}, err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fail(fmt.Errorf("check %s: %w", path, err))
	}
	if st.Mode&unix.S_IFMT != unix.S_IFBLK {
		return fail(fmt.Errorf("%s is not a disk", path))
	}
	p.rdev = st.Rdev
	// The end of a block device is its size, as BLKGETSIZE64 gives it.
	end, err := unix.Seek(fd, 0, io.SeekEnd)
	if err != nil {
		return fail(fmt.Errorf("read the size of %s: %w", path, err))
	}
	if got := uint64(end); got != size {
		return fail(fmt.Errorf("%s has %d bytes, the plan says %d", path, end, size))
	}
	sys := filepath.Join(sysDevBlock, p.devName())
	if _, err := os.Stat(filepath.Join(sys, "partition")); err != nil {
		return fail(fmt.Errorf("%s is not a partition", path))
	}
	holders, err := os.ReadDir(filepath.Join(sys, "holders"))
	if err != nil {
		return fail(fmt.Errorf("check what uses %s: %w", path, err))
	}
	if len(holders) != 0 {
		return fail(fmt.Errorf("%s is in use by %s", path, holders[0].Name()))
	}
	if mounted, err := isMounted(p.devName()); err != nil {
		return fail(err)
	} else if mounted {
		return fail(fmt.Errorf("%s is mounted", path))
	}
	if _, err := os.Lstat(filepath.Join(devMapper, Mapping)); err == nil {
		return fail(fmt.Errorf("%s is already open", Mapping))
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	return p, nil
}

// isMounted reports whether a mount in this namespace comes from dev.
func isMounted(dev string) (bool, error) {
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

func formatAndOpen(part partition, key []byte) (Result, error) {
	self := fmt.Sprintf("/proc/self/fd/%d", childFD)

	if err := cryptsetup(part, key, "luksFormat", "--type", "luks2", "--batch-mode", "--key-file=-", "--", self); err != nil {
		return Result{}, fmt.Errorf("create the encrypted root: %w", err)
	}

	uuid, err := HeaderUUID(part.file)
	if err != nil {
		return Result{}, err
	}

	dump, err := dumpKey(part, key, self)
	defer clear(dump)
	if err != nil {
		return Result{}, fmt.Errorf("read back the new key: %w", err)
	}
	dumpUUID, volumeKey, err := ParseDump(dump)
	defer clear(volumeKey)
	if err != nil {
		return Result{}, err
	}
	if dumpUUID != uuid {
		return Result{}, errors.New("the key dump names another LUKS UUID than the header just written")
	}
	check := KeyCheck(volumeKey, Mapping, uuid)

	if err := cryptsetup(part, key, "open", "--type", "luks2", "--disable-external-tokens", "--key-file=-", "--", self, Mapping); err != nil {
		return Result{}, fmt.Errorf("open the encrypted root: %w", err)
	}
	if err := checkMapping(part); err != nil {
		if left := cryptsetup(part, nil, "close", "--", Mapping); left != nil {
			err = errors.Join(err, fmt.Errorf("close %s again: %w", Mapping, left))
		}
		return Result{}, err
	}
	return Result{LUKSUUID: uuid, KeyCheck: check}, nil
}

// cryptsetup runs one cryptsetup command with the partition as fd 3 and key
// on stdin. A bytes.Reader hands the key to the pipe without a copy.
func cryptsetup(part partition, key []byte, args ...string) error {
	cmd, stderr, err := command(part, key, args...)
	if err != nil {
		return err
	}
	return finish(cmd.Run(), stderr, args[0])
}

func command(part partition, key []byte, args ...string) (*exec.Cmd, *capped.Writer, error) {
	if !filepath.IsAbs(Cryptsetup) {
		return nil, nil, fmt.Errorf("%q is not an absolute path, so it is not run as root", Cryptsetup)
	}
	cmd := exec.Command(Cryptsetup, args...)
	cmd.Env = toolEnv
	cmd.ExtraFiles = []*os.File{part.file}
	stderr := &capped.Writer{Max: maxStderr}
	cmd.Stdin = bytes.NewReader(key)
	cmd.Stderr = stderr
	return cmd, stderr, nil
}

func finish(err error, stderr *capped.Writer, step string) error {
	if err == nil {
		return nil
	}
	if text := lastLine(stderr.String()); text != "" {
		return fmt.Errorf("cryptsetup %s: %s", step, text)
	}
	return fmt.Errorf("cryptsetup %s: %w", step, err)
}

// dumpKey runs luksDump --dump-volume-key and returns its output, which the
// caller clears. The output is read straight into one buffer of fixed size,
// so no copy of the volume key is left in a buffer nobody clears.
func dumpKey(part partition, key []byte, dev string) ([]byte, error) {
	cmd, stderr, err := command(part, key, "luksDump", "--dump-volume-key", "--batch-mode", "--key-file=-", "--", dev)
	if err != nil {
		return nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	cmd.Stdout = w
	if err := cmd.Start(); err != nil {
		w.Close()
		return nil, finish(err, stderr, "luksDump")
	}
	w.Close()
	buf := make([]byte, maxDump+1)
	n, readErr := io.ReadFull(r, buf)
	if readErr == nil {
		// More than maxDump: drain so cryptsetup can end, keep nothing.
		_, _ = io.Copy(io.Discard, r)
	}
	err = finish(cmd.Wait(), stderr, "luksDump")
	switch {
	case err != nil:
	case readErr == nil:
		err = errors.New("cryptsetup wrote more than expected")
	case !errors.Is(readErr, io.ErrUnexpectedEOF) && !errors.Is(readErr, io.EOF):
		err = readErr
	}
	if err != nil {
		clear(buf)
		return nil, err
	}
	return buf[:n], nil
}

// checkMapping checks that the open Mapping sits on the partition and on
// nothing else.
func checkMapping(part partition) error {
	var st unix.Stat_t
	if err := unix.Stat(filepath.Join(devMapper, Mapping), &st); err != nil {
		return fmt.Errorf("find the open %s: %w", Mapping, err)
	}
	sys := filepath.Join(sysDevBlock, fmt.Sprintf("%d:%d", unix.Major(st.Rdev), unix.Minor(st.Rdev)))
	name, err := os.ReadFile(filepath.Join(sys, "dm", "name"))
	if err != nil || strings.TrimSpace(string(name)) != Mapping {
		return fmt.Errorf("%s/%s is not the mapping cryptsetup just made", devMapper, Mapping)
	}
	slaves, err := os.ReadDir(filepath.Join(sys, "slaves"))
	if err != nil {
		return fmt.Errorf("check what %s sits on: %w", Mapping, err)
	}
	if len(slaves) != 1 {
		return fmt.Errorf("%s sits on %d devices, not one", Mapping, len(slaves))
	}
	dev, err := os.ReadFile(filepath.Join(sys, "slaves", slaves[0].Name(), "dev"))
	if err != nil {
		return fmt.Errorf("check what %s sits on: %w", Mapping, err)
	}
	if strings.TrimSpace(string(dev)) != part.devName() {
		return fmt.Errorf("%s sits on another device than the partition", Mapping)
	}
	return nil
}

// LUKS2 binary header: magic at 0, version at 6, UUID at 168 (40 bytes,
// NUL padded). See cryptsetup's docs/on-disk-format-luks2.pdf.
const (
	headerUUIDOffset = 168
	headerUUIDSize   = 40
)

var luksMagic = []byte{'L', 'U', 'K', 'S', 0xba, 0xbe}

// HeaderUUID reads the LUKS UUID from the primary LUKS2 header of dev.
func HeaderUUID(dev io.ReaderAt) (string, error) {
	buf := make([]byte, headerUUIDOffset+headerUUIDSize)
	if _, err := dev.ReadAt(buf, 0); err != nil {
		return "", fmt.Errorf("read the new header: %w", err)
	}
	if !bytes.Equal(buf[:6], luksMagic) || buf[6] != 0 || buf[7] != 2 {
		return "", errors.New("the partition has no LUKS2 header after the format")
	}
	raw := buf[headerUUIDOffset:]
	if i := bytes.IndexByte(raw, 0); i >= 0 {
		raw = raw[:i]
	}
	uuid := string(raw)
	if !uuidPattern.MatchString(uuid) {
		return "", errors.New("the new header has no valid LUKS UUID")
	}
	return uuid, nil
}

// ParseDump reads the UUID and the volume key from the output of
// cryptsetup luksDump --dump-volume-key --batch-mode (cryptsetup 2.x,
// LC_ALL=C): "UUID:" and "MK bits:" lines, then "MK dump:" followed by the
// key as lowercase hex byte pairs over several lines. The returned key is
// a new slice the caller clears.
func ParseDump(dump []byte) (string, []byte, error) {
	text := string(dump)
	const keyLabel = "MK dump:"
	at := strings.Index(text, keyLabel)
	if at < 0 {
		return "", nil, errors.New("the key dump has no key")
	}
	head, keyText := text[:at], text[at+len(keyLabel):]

	var uuid string
	bits := -1
	for line := range strings.Lines(head) {
		label, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch label {
		case "UUID":
			uuid = value
		case "MK bits":
			n, err := strconv.Atoi(value)
			if err != nil {
				return "", nil, errors.New("the key dump has no valid key size")
			}
			bits = n
		}
	}
	if !uuidPattern.MatchString(uuid) {
		return "", nil, errors.New("the key dump has no valid LUKS UUID")
	}
	if bits <= 0 || bits%8 != 0 || bits > 4096 {
		return "", nil, errors.New("the key dump has no valid key size")
	}

	key := make([]byte, 0, bits/8)
	for _, pair := range strings.Fields(keyText) {
		if len(pair) != 2 || len(key) == bits/8 {
			clear(key[:cap(key)])
			return "", nil, errors.New("the key dump has an unexpected key")
		}
		var b [1]byte
		if _, err := hex.Decode(b[:], []byte(pair)); err != nil {
			clear(key[:cap(key)])
			return "", nil, errors.New("the key dump has an unexpected key")
		}
		key = append(key, b[0])
	}
	if len(key) != bits/8 {
		clear(key[:cap(key)])
		return "", nil, errors.New("the key dump has a key of the wrong size")
	}
	return uuid, key, nil
}

// KeyCheck is the value systemd-cryptsetup compares against
// fixate-volume-key= (systemd 260, src/cryptsetup/cryptsetup.c): the hex
// HMAC-SHA256 of "cryptsetup:<volume>:<LUKS UUID>" keyed with the volume
// key. Volume names here never need systemd's escaping: Mapping is plain.
func KeyCheck(volumeKey []byte, volume, uuid string) string {
	mac := hmac.New(sha256.New, volumeKey)
	mac.Write([]byte("cryptsetup:" + volume + ":" + uuid))
	return hex.EncodeToString(mac.Sum(nil))
}

// lastLine is the last line of a tool's errors, printable characters only,
// at most 200 of them.
func lastLine(stderr string) string {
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
