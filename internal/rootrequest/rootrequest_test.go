package rootrequest

import (
	"strings"
	"testing"
)

type request struct {
	Key  []byte
	Disk string
}

func TestRead(t *testing.T) {
	var req request
	if err := Read(strings.NewReader(`{"Key":"AQI=","Disk":"/dev/vda"}`), 64, &req); err != nil {
		t.Fatal(err)
	}
	if string(req.Key) != "\x01\x02" || req.Disk != "/dev/vda" {
		t.Fatalf("decoded %+v", req)
	}
}

func TestReadRefuses(t *testing.T) {
	for name, in := range map[string]string{
		"over the cap":  `{"Disk":"` + strings.Repeat("a", 64) + `"}`,
		"unknown field": `{"Disk":"/dev/vda","Path":"/mnt/x"}`,
		"two values":    `{"Disk":"/dev/vda"} {"Disk":"/dev/vdb"}`,
		"not json":      `Disk=/dev/vda`,
		"empty":         ``,
	} {
		var req request
		if err := Read(strings.NewReader(in), 64, &req); err == nil {
			t.Errorf("%s: accepted, got %+v", name, req)
		}
	}
}

// A request with a key and a second value is refused, but the key that was
// decoded stays in v so the caller can clear it.
func TestReadKeepsKeyOnError(t *testing.T) {
	var req request
	err := Read(strings.NewReader(`{"Key":"AQI="} {}`), 64, &req)
	if err == nil {
		t.Fatal("two values accepted")
	}
	if string(req.Key) != "\x01\x02" {
		t.Fatalf("key not kept for clearing: %q", req.Key)
	}
}
