package rootdisk

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/JadeOpenServices/gjallarOS/internal/blockdev"
	"golang.org/x/sys/unix"
)

// Made-up values, not from any machine.
const (
	diskGUID = "0b6d1c3e-5a7f-4c21-9e08-3f2a6b4d8c10"
	espUUID  = "c12a7328-f81f-11d2-ba4b-00a0c93ec93b"
	rootUUID = "4f68bce3-e8cd-4db1-96e7-fbcaf984b709"
	espType  = "c12a7328-f81f-11d2-ba4b-00a0c93ec93b"
)

func goodDisk() Disk {
	return Disk{Path: "/dev/vdb", DevNum: "253:16", DiskSeq: 9, Size: 64 << 30, Model: "Example Disk", Serial: "EX-0001"}
}

func goodPartition() Request {
	return Request{
		Op:       OpPartition,
		Disk:     goodDisk(),
		DiskGUID: diskGUID,
		Partitions: []Partition{
			{Number: 1, Size: 1024 * mib, TypeGUID: espType, Label: "GJALLAR-ESP", PartUUID: espUUID},
			{Number: 2, Size: 32768 * mib, TypeGUID: "4f68bce3-e8cd-4db1-96e7-fbcaf984b709", Label: "GJALLAR-ROOT", PartUUID: rootUUID},
		},
	}
}

func encode(t *testing.T, v any) *bytes.Reader {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(data)
}

func TestReadRequest(t *testing.T) {
	if _, err := ReadRequest(encode(t, goodPartition())); err != nil {
		t.Fatalf("good partition request: %v", err)
	}
	esp := Request{Op: OpClearESP, Disk: goodDisk(), ESP: &Partition{Number: 1, Size: 1024 * mib, PartUUID: espUUID}}
	if _, err := ReadRequest(encode(t, esp)); err != nil {
		t.Fatalf("good clear-esp request: %v", err)
	}

	bad := map[string]func(*Request){
		"unknown op":        func(r *Request) { r.Op = "wipe" },
		"relative path":     func(r *Request) { r.Disk.Path = "vdb" },
		"dot-dot path":      func(r *Request) { r.Disk.Path = "/dev/../tmp/vdb" },
		"path outside /dev": func(r *Request) { r.Disk.Path = "/tmp/vdb" },
		"no devnum":         func(r *Request) { r.Disk.DevNum = "" },
		"odd devnum":        func(r *Request) { r.Disk.DevNum = "253:16\n" },
		"no diskseq":        func(r *Request) { r.Disk.DiskSeq = 0 },
		"no size":           func(r *Request) { r.Disk.Size = 0 },
		"no serial or wwn":  func(r *Request) { r.Disk.Serial = "" },
		"control in model":  func(r *Request) { r.Disk.Model = "Ex\x1b[2Jample" },
		"upper-case guid":   func(r *Request) { r.DiskGUID = strings.ToUpper(diskGUID) },
		"no partitions":     func(r *Request) { r.Partitions = nil },
		"partition zero":    func(r *Request) { r.Partitions[0].Number = 0 },
		"same number twice": func(r *Request) { r.Partitions[1].Number = 1 },
		"not whole MiB":     func(r *Request) { r.Partitions[0].Size++ },
		"label with space":  func(r *Request) { r.Partitions[0].Label = "GJALLAR ESP" },
		"label with colon":  func(r *Request) { r.Partitions[0].Label = "A:B" },
		"too big":           func(r *Request) { r.Partitions[1].Size = 64 << 30 },
		"sum wraps around":  func(r *Request) { r.Partitions[0].Size, r.Partitions[1].Size = 1<<63, 1<<63 },
		"esp on partition":  func(r *Request) { r.ESP = &Partition{Number: 1, Size: mib, PartUUID: espUUID} },
	}
	for name, change := range bad {
		req := goodPartition()
		req.Partitions = slices.Clone(req.Partitions)
		change(&req)
		if _, err := ReadRequest(encode(t, req)); err == nil {
			t.Errorf("%s: request accepted", name)
		}
	}

	badESP := map[string]func(*Request){
		"no esp":          func(r *Request) { r.ESP = nil },
		"esp with label":  func(r *Request) { r.ESP.Label = "GJALLAR-ESP" },
		"with partitions": func(r *Request) { r.Partitions = goodPartition().Partitions },
		"with disk guid":  func(r *Request) { r.DiskGUID = diskGUID },
		"no partuuid":     func(r *Request) { r.ESP.PartUUID = "" },
	}
	for name, change := range badESP {
		req := Request{Op: OpClearESP, Disk: goodDisk(), ESP: &Partition{Number: 1, Size: 1024 * mib, PartUUID: espUUID}}
		change(&req)
		if _, err := ReadRequest(encode(t, req)); err == nil {
			t.Errorf("clear-esp %s: request accepted", name)
		}
	}

	for name, text := range map[string]string{
		"unknown field": `{"op":"partition","disk":{},"extra":1}`,
		"two values":    `{"op":"x"} {"op":"y"}`,
		"too long":      `{"op":"` + strings.Repeat("a", MaxRequest) + `"}`,
	} {
		if _, err := ReadRequest(strings.NewReader(text)); err == nil {
			t.Errorf("%s: request accepted", name)
		}
	}
}

func TestOpenDiskRefusesPlantedFiles(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain")
	fifo := filepath.Join(dir, "fifo")
	linkToFile := filepath.Join(dir, "link-file")
	linkToDev := filepath.Join(dir, "link-dev")
	if err := os.WriteFile(plain, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(plain, linkToFile); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/null", linkToDev); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{plain, fifo, linkToFile, linkToDev, "/dev/null"} {
		want := goodDisk()
		want.Path = path
		d, err := openDisk(want)
		if err == nil {
			d.Close()
			t.Errorf("%s: opened as the disk", path)
		}
	}
}

func goodFAT() Request {
	return Request{Op: OpFormatFAT, Disk: goodDisk(), FAT: &FAT{
		Partition: Partition{Number: 1, Size: 1024 * mib, PartUUID: espUUID},
		Label:     "EFI",
		Mount:     "boot",
	}}
}

func TestReadFormatFATRequest(t *testing.T) {
	for _, label := range []string{"EFI", "GJALLAR-REC", ""} {
		req := goodFAT()
		req.FAT.Label = label
		if _, err := ReadRequest(encode(t, req)); err != nil {
			t.Fatalf("good format-fat request with label %q: %v", label, err)
		}
	}
	bad := map[string]func(*Request){
		"no fat":             func(r *Request) { r.FAT = nil },
		"with esp":           func(r *Request) { r.ESP = &r.FAT.Partition },
		"with partitions":    func(r *Request) { r.Partitions = goodPartition().Partitions },
		"with disk guid":     func(r *Request) { r.DiskGUID = diskGUID },
		"with type":          func(r *Request) { r.FAT.Partition.TypeGUID = espType },
		"with gpt label":     func(r *Request) { r.FAT.Partition.Label = "EFI" },
		"no partuuid":        func(r *Request) { r.FAT.Partition.PartUUID = "" },
		"partition zero":     func(r *Request) { r.FAT.Partition.Number = 0 },
		"label too long":     func(r *Request) { r.FAT.Label = "GJALLAR-RECO" },
		"lower-case label":   func(r *Request) { r.FAT.Label = "efi" },
		"label with space":   func(r *Request) { r.FAT.Label = "MY EFI" },
		"label as option":    func(r *Request) { r.FAT.Label = "-I" },
		"mount outside list": func(r *Request) { r.FAT.Mount = "etc" },
		"mount with slash":   func(r *Request) { r.FAT.Mount = "boot/efi" },
		"mount dot-dot":      func(r *Request) { r.FAT.Mount = "../boot" },
		"mount absolute":     func(r *Request) { r.FAT.Mount = "/mnt/boot" },
		"no mount":           func(r *Request) { r.FAT.Mount = "" },
	}
	for name, change := range bad {
		req := goodFAT()
		change(&req)
		if _, err := ReadRequest(encode(t, req)); err == nil {
			t.Errorf("format-fat %s: request accepted", name)
		}
	}
	part := goodPartition()
	part.FAT = goodFAT().FAT
	if _, err := ReadRequest(encode(t, part)); err == nil {
		t.Errorf("partition request with a FAT field accepted")
	}
}

// The mount folder below TargetRoot is opened without following links and
// must be a folder only root can write to. Planted links, FIFOs, files and
// user-owned folders are refused before anything is mounted.
func TestMountFATRefusesPlantedFolders(t *testing.T) {
	if unix.Geteuid() == 0 {
		t.Skip("the user-owned cases need a normal user")
	}
	dir := t.TempDir()
	old := TargetRoot
	TargetRoot = dir
	t.Cleanup(func() { TargetRoot = old })

	if err := os.Symlink("/", filepath.Join(dir, "link-root")); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(filepath.Join(dir, "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "own"), 0o700); err != nil {
		t.Fatal(err)
	}

	root, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(root)
	// "new" is made by mountFAT itself and is then the user's.
	for _, name := range []string{"link-root", "fifo", "file", "own", "new"} {
		if err := mountFAT(root, name, "/dev/null", 0); err == nil {
			t.Errorf("%s: mounted on", name)
		}
	}
	if fi, err := os.Lstat(filepath.Join(dir, "link-root")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("planted link changed: %v", err)
	}

	// TargetRoot itself as a link to a root-owned folder.
	TargetRoot = filepath.Join(dir, "link-root")
	if fd, err := openOwnDir(unix.AT_FDCWD, TargetRoot); err == nil {
		unix.Close(fd)
		t.Errorf("TargetRoot opened through a link")
	}
}

func TestSgdiskArgs(t *testing.T) {
	req := goodPartition()
	got := SgdiskArgs(req.DiskGUID, req.Partitions)
	want := []string{
		Sgdisk, "--disk-guid=" + diskGUID,
		"--new=1:0:+1024M", "--typecode=1:" + espType, "--change-name=1:GJALLAR-ESP", "--partition-guid=1:" + espUUID,
		"--new=2:0:+32768M", "--typecode=2:4f68bce3-e8cd-4db1-96e7-fbcaf984b709", "--change-name=2:GJALLAR-ROOT", "--partition-guid=2:" + rootUUID,
		"/proc/self/fd/3",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestCheckLayout(t *testing.T) {
	want := goodPartition().Partitions
	good := []part{{Number: 1, Sectors: 1024 * mib / 512}, {Number: 2, Sectors: 32768 * mib / 512}}
	if err := checkLayout(good, want); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string][]part{
		"one missing":  good[:1],
		"extra":        append(slices.Clone(good), part{Number: 3, Sectors: 2048}),
		"wrong size":   {good[0], {Number: 2, Sectors: 2048}},
		"wrong number": {good[0], {Number: 3, Sectors: good[1].Sectors}},
	} {
		if err := checkLayout(got, want); err == nil {
			t.Errorf("%s: layout accepted", name)
		}
	}
}

func TestCompareIdentity(t *testing.T) {
	d := blockdev.Device{File: os.NewFile(0, "/dev/vdb"), Rdev: unix.Mkdev(253, 16)}
	want := goodDisk()
	good := lsblkDisk{MajMin: "253:16", DiskSeq: 9, Size: want.Size, Model: "Example Disk  ", Serial: " EX-0001"}
	if err := compareIdentity(good, d, want); err != nil {
		t.Fatal(err)
	}
	withWWN := want
	withWWN.WWN = "0x5000000000000001"
	goodWWN := good
	goodWWN.WWN = "0x5000000000000001"
	goodWWN.Serial = "other"
	if err := compareIdentity(goodWWN, d, withWWN); err != nil {
		t.Fatalf("WWN match: %v", err)
	}
	for name, change := range map[string]func(*lsblkDisk){
		"devnum":  func(g *lsblkDisk) { g.MajMin = "253:32" },
		"diskseq": func(g *lsblkDisk) { g.DiskSeq = 10 },
		"size":    func(g *lsblkDisk) { g.Size-- },
		"model":   func(g *lsblkDisk) { g.Model = "Other Disk" },
		"serial":  func(g *lsblkDisk) { g.Serial = "EX-0002" },
	} {
		got := good
		change(&got)
		if err := compareIdentity(got, d, want); err == nil {
			t.Errorf("%s: other disk accepted", name)
		}
	}
	if err := compareIdentity(good, d, withWWN); err == nil {
		t.Error("missing WWN accepted")
	}
}

// gptImage builds a disk image with a primary GPT header at LBA 1 and its
// entries at LBA 2.
func gptImage(sector uint64, number uint, guid []byte, first, last uint64) []byte {
	img := make([]byte, sector*40)
	le := binary.LittleEndian
	hdr := img[sector:]
	copy(hdr, gptSignature)
	le.PutUint64(hdr[72:], 2)
	le.PutUint32(hdr[80:], 128)
	le.PutUint32(hdr[84:], 128)
	e := img[2*sector+uint64(number-1)*128:]
	copy(e[0:16], guid) // type GUID, not read
	copy(e[16:32], guid)
	le.PutUint64(e[32:], first)
	le.PutUint64(e[40:], last)
	return img
}

func TestReadEntry(t *testing.T) {
	// espUUID as GPT stores it: the first three fields little-endian.
	raw := []byte{0x28, 0x73, 0x2a, 0xc1, 0x1f, 0xf8, 0xd2, 0x11, 0xba, 0x4b, 0x00, 0xa0, 0xc9, 0x3e, 0xc9, 0x3b}
	for _, sector := range []uint64{512, 4096} {
		img := gptImage(sector, 3, raw, 2048, 4095)
		e, err := ReadEntry(bytes.NewReader(img), sector, 3)
		if err != nil {
			t.Fatalf("sector %d: %v", sector, err)
		}
		if e.PartUUID != espUUID || e.FirstLBA != 2048 || e.LastLBA != 4095 {
			t.Fatalf("sector %d: got %+v", sector, e)
		}
		if _, err := ReadEntry(bytes.NewReader(img), sector, 2); err == nil {
			t.Errorf("sector %d: empty entry accepted", sector)
		}
		if _, err := ReadEntry(bytes.NewReader(img), sector, 129); err == nil {
			t.Errorf("sector %d: entry past the table accepted", sector)
		}
	}
	img := gptImage(512, 1, raw, 2048, 4095)
	copy(img[512:], "NOT GPT!")
	if _, err := ReadEntry(bytes.NewReader(img), 512, 1); err == nil {
		t.Error("image without GPT accepted")
	}
	img = gptImage(512, 1, raw, 2048, 4095)
	binary.LittleEndian.PutUint32(img[512+84:], 100)
	if _, err := ReadEntry(bytes.NewReader(img), 512, 1); err == nil {
		t.Error("odd entry size accepted")
	}
}

func TestMatchEntry(t *testing.T) {
	e := Entry{FirstLBA: 256, LastLBA: 511}
	// 4096-byte sectors: 256 sectors = 2048 units of 512 bytes = 1 MiB.
	p := part{Number: 1, Start: 2048, Sectors: 2048}
	if err := matchEntry(p, e, 4096, mib); err != nil {
		t.Fatal(err)
	}
	if err := matchEntry(p, e, 512, mib); err == nil {
		t.Error("wrong sector size accepted")
	}
	if err := matchEntry(p, e, 4096, 2*mib); err == nil {
		t.Error("wrong plan size accepted")
	}
	moved := p
	moved.Start += 8
	if err := matchEntry(moved, e, 4096, mib); err == nil {
		t.Error("moved partition accepted")
	}
}

func TestPartitionsFromSysfs(t *testing.T) {
	sys := t.TempDir()
	old := blockdev.SysDevBlock
	blockdev.SysDevBlock = sys
	t.Cleanup(func() { blockdev.SysDevBlock = old })

	real := filepath.Join(sys, "devices", "vdb")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(real, "dev"), "253:16")
	write(filepath.Join(real, "vdb1", "partition"), "1")
	write(filepath.Join(real, "vdb1", "dev"), "253:17")
	write(filepath.Join(real, "vdb1", "start"), "2048")
	write(filepath.Join(real, "vdb1", "size"), "2097152")
	write(filepath.Join(real, "queue", "rotational"), "0")
	// A link like sysfs "device" that leads to a folder with a partition
	// file must not count.
	write(filepath.Join(sys, "elsewhere", "partition"), "7")
	if err := os.Symlink(filepath.Join(sys, "elsewhere"), filepath.Join(real, "device")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(sys, "253:16")); err != nil {
		t.Fatal(err)
	}
	d := blockdev.Device{File: os.NewFile(0, "/dev/vdb"), Rdev: unix.Mkdev(253, 16)}
	parts, err := partitions(d)
	if err != nil {
		t.Fatal(err)
	}
	want := []part{{Name: "vdb1", DevNum: "253:17", Number: 1, Start: 2048, Sectors: 2097152}}
	if !slices.Equal(parts, want) {
		t.Fatalf("got %+v", parts)
	}

	write(filepath.Join(real, "evil", "partition"), "2")
	write(filepath.Join(real, "evil", "dev"), "253:18\n../../x")
	write(filepath.Join(real, "evil", "start"), "1")
	write(filepath.Join(real, "evil", "size"), "1")
	if _, err := partitions(d); err == nil {
		t.Error("odd partition entry accepted")
	}
}
