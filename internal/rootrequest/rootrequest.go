// Package rootrequest reads the one JSON request a root step gets on its
// standard input (gjallar-root-format, gjallar-root-disk, the move
// helper). The request comes through a pipe, never through a path the user
// session can change, and its size is capped.
package rootrequest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Read decodes exactly one JSON value of at most max bytes from in into v
// and refuses unknown fields. The raw bytes are cleared before it returns,
// since a request can carry a disk key. v keeps what was decoded, also on
// an error, so the caller can still clear its secret fields.
func Read(in io.Reader, max int, v any) error {
	data, err := io.ReadAll(io.LimitReader(in, int64(max)+1))
	defer clear(data)
	if err != nil {
		return fmt.Errorf("read the request: %w", err)
	}
	if len(data) > max {
		return fmt.Errorf("the request is over %d bytes", max)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("read the request: %w", err)
	}
	if dec.More() {
		return errors.New("the request has more than one value")
	}
	return nil
}
