// Package capped keeps a bounded part of what a child process writes.
package capped

import "bytes"

// Writer keeps the first Max bytes written to it and notes when more came.
// Writes never fail, so a child that writes too much is not stopped
// half-way by a broken pipe.
type Writer struct {
	buf  bytes.Buffer
	Max  int
	over bool
}

func (c *Writer) Write(p []byte) (int, error) {
	room := c.Max - c.buf.Len()
	if len(p) > room {
		c.over = true
	}
	if room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// Bytes is what was kept.
func (c *Writer) Bytes() []byte { return c.buf.Bytes() }

// String is what was kept, as text.
func (c *Writer) String() string { return c.buf.String() }

// Over reports whether more than Max bytes came.
func (c *Writer) Over() bool { return c.over }
