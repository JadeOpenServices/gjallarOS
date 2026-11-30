package rootformat

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/JadeOpenServices/gjallarOS/internal/blockdev"
)

// testdata/luks2-dump.txt and luks2-header.bin come from cryptsetup 2.8.6
// run on a throwaway 32 MiB file image with a throwaway passphrase:
//
//	luksFormat --type luks2 --batch-mode --pbkdf pbkdf2 --pbkdf-force-iterations 1000 --key-file=- img
//	luksDump --dump-volume-key --batch-mode --key-file=- img > luks2-dump.txt
//	head -c 4096 img > luks2-header.bin
//
// The key check was computed apart from this code with
//
//	printf 'cryptsetup:cryptroot:<uuid>' | openssl dgst -sha256 -mac HMAC -macopt hexkey:<key>
const (
	testUUID     = "cc95410d-7a38-4b79-8933-5f1d17694e25"
	testKeyCheck = "2d87b51188d34bd68af9140706c0b69b31e41feaababfd7794a3ae51c75ab12e"
)

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseDumpAndKeyCheck(t *testing.T) {
	uuid, key, err := ParseDump(readTestdata(t, "luks2-dump.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if uuid != testUUID {
		t.Fatalf("uuid = %q", uuid)
	}
	if len(key) != 64 {
		t.Fatalf("key has %d bytes, want 64", len(key))
	}
	if got := KeyCheck(key, Mapping, uuid); got != testKeyCheck {
		t.Fatalf("key check = %s, want %s", got, testKeyCheck)
	}
}

func TestParseDumpRefusesOddOutput(t *testing.T) {
	good := string(readTestdata(t, "luks2-dump.txt"))
	cases := map[string]string{
		"no key":         good[:strings.Index(good, "MK dump:")],
		"short key":      strings.TrimSpace(good)[:len(strings.TrimSpace(good))-3],
		"long key":       good + "\t\taa \n",
		"not hex":        strings.Replace(good, "83 c8", "83 zz", 1),
		"joined pairs":   strings.Replace(good, "83 c8", "83c8", 1),
		"no uuid":        strings.Replace(good, "UUID:", "UID:", 1),
		"bad uuid":       strings.Replace(good, testUUID, strings.ToUpper(testUUID), 1),
		"no key size":    strings.Replace(good, "MK bits:", "MK bit:", 1),
		"odd key size":   strings.Replace(good, "512", "511", 1),
		"huge key size":  strings.Replace(good, "512", "65536", 1),
		"empty":          "",
		"label in value": "UUID: x\nMK dump:\t",
	}
	for name, dump := range cases {
		if _, key, err := ParseDump([]byte(dump)); err == nil {
			t.Errorf("%s: parsed, key %d bytes", name, len(key))
		}
	}
}

func TestHeaderUUID(t *testing.T) {
	header := readTestdata(t, "luks2-header.bin")
	uuid, err := HeaderUUID(bytes.NewReader(header))
	if err != nil {
		t.Fatal(err)
	}
	if uuid != testUUID {
		t.Fatalf("uuid = %q", uuid)
	}

	luks1 := bytes.Clone(header)
	luks1[7] = 1
	if _, err := HeaderUUID(bytes.NewReader(luks1)); err == nil {
		t.Error("a LUKS1 header passed")
	}
	noMagic := bytes.Clone(header)
	noMagic[0] = 'X'
	if _, err := HeaderUUID(bytes.NewReader(noMagic)); err == nil {
		t.Error("a header without the magic passed")
	}
	badUUID := bytes.Clone(header)
	badUUID[headerUUIDOffset] = 'Z'
	if _, err := HeaderUUID(bytes.NewReader(badUUID)); err == nil {
		t.Error("a header with a broken UUID passed")
	}
	if _, err := HeaderUUID(bytes.NewReader(header[:100])); err == nil {
		t.Error("a short header passed")
	}
}

func request(partition string, size uint64, key []byte) string {
	return `{"partition":"` + partition + `","size":` + itoa(size) + `,"diskDevNum":"259:0","diskSeq":7,"key":"` + base64.StdEncoding.EncodeToString(key) + `"}`
}

func itoa(n uint64) string {
	var b [20]byte
	i := len(b)
	for {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
		if n == 0 {
			return string(b[i:])
		}
	}
}

func TestReadRequest(t *testing.T) {
	req, err := readRequest(strings.NewReader(request("/dev/vda2", 1<<30, []byte("pass"))))
	if err != nil {
		t.Fatal(err)
	}
	if req.Partition != "/dev/vda2" || req.Size != 1<<30 || string(req.Key) != "pass" ||
		req.DiskDevNum != "259:0" || req.DiskSeq != 7 {
		t.Fatalf("request = %+v", req)
	}

	bad := map[string]string{
		"not /dev":       request("/tmp/x", 1, []byte("k")),
		"dot dot":        request("/dev/../tmp/x", 1, []byte("k")),
		"trailing slash": request("/dev/vda2/", 1, []byte("k")),
		"relative":       request("dev/vda2", 1, []byte("k")),
		"no size":        request("/dev/vda2", 0, []byte("k")),
		"no key":         request("/dev/vda2", 1, nil),
		"long key":       request("/dev/vda2", 1, bytes.Repeat([]byte("k"), maxKey+1)),
		"unknown field":  `{"partition":"/dev/vda2","size":1,"key":"aw==","mapping":"other"}`,
		"two values":     request("/dev/vda2", 1, []byte("k")) + request("/dev/vda2", 1, []byte("k")),
		"too big":        `{"partition":"/dev/vda2","size":1,"key":"aw==","x":"` + strings.Repeat("a", MaxRequest) + `"}`,
		"not json":       "partition=/dev/vda2",
		"no disk":        `{"partition":"/dev/vda2","size":1,"key":"aw=="}`,
		"no disk seq":    `{"partition":"/dev/vda2","size":1,"diskDevNum":"259:0","key":"aw=="}`,
		"zero disk seq":  `{"partition":"/dev/vda2","size":1,"diskDevNum":"259:0","diskSeq":0,"key":"aw=="}`,
		"bad devnum":     `{"partition":"/dev/vda2","size":1,"diskDevNum":"/dev/vda","diskSeq":7,"key":"aw=="}`,
		"devnum space":   `{"partition":"/dev/vda2","size":1,"diskDevNum":"259:0 ","diskSeq":7,"key":"aw=="}`,
	}
	for name, in := range bad {
		if _, err := readRequest(strings.NewReader(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// openPartition is the only place a path from the caller is opened. A link,
// a FIFO or a plain file planted where the partition should be must never be
// opened as the partition (root-access loophole pass).
func TestOpenPartitionRefusesPlantedFiles(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "plain")
	if err := os.WriteFile(plain, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "fifo")
	if err := unix.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	linkToFile := filepath.Join(dir, "link-file")
	if err := os.Symlink(plain, linkToFile); err != nil {
		t.Fatal(err)
	}
	// A link to a real disk node: the kernel's null device is a character
	// device every system has, and it is never followed anyway.
	linkToDev := filepath.Join(dir, "link-dev")
	if err := os.Symlink("/dev/null", linkToDev); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{plain, fifo, linkToFile, linkToDev, "/dev/null", filepath.Join(dir, "missing")} {
		req := Request{Partition: path, Size: 4096, DiskDevNum: "259:0", DiskSeq: 7}
		if p, err := openPartition(req); err == nil {
			p.Close()
			t.Errorf("%s: opened as the partition", path)
		}
	}
}

func TestCryptsetupNeedsAbsolutePath(t *testing.T) {
	old := Cryptsetup
	t.Cleanup(func() { Cryptsetup = old })
	Cryptsetup = "cryptsetup"
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := cryptsetup(partition{blockdev.Device{File: f}}, []byte("k"), "close", "--", Mapping); err == nil ||
		!strings.Contains(err.Error(), "not an absolute path") {
		t.Fatalf("err = %v", err)
	}
}
