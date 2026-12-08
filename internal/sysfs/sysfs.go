// Package sysfs reads the one-value files the kernel keeps under /sys.
package sysfs

import (
	"os"
	"strings"
)

// Text is the value in a file like /sys/class/block/sda/dev, without the
// line break the kernel adds.
func Text(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}
