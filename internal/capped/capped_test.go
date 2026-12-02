package capped

import "testing"

func TestWriterKeepsFirstBytes(t *testing.T) {
	w := &Writer{Max: 4}
	for _, s := range []string{"ab", "cdef", "g"} {
		if n, err := w.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatalf("Write(%q) = %d, %v", s, n, err)
		}
	}
	if w.String() != "abcd" || !w.Over() {
		t.Fatalf("kept %q, over %v", w.String(), w.Over())
	}
	exact := &Writer{Max: 2}
	exact.Write([]byte("ab"))
	if exact.Over() {
		t.Fatal("exactly Max bytes counted as over")
	}
}
