package usbtrust

import "errors"

// ErrListUnreadable marks a failed run of USBGuard's device list: a timeout,
// a stalled disk or a daemon that does not answer. It says nothing about
// trust. Output that was read but does not parse is not this error.
var ErrListUnreadable = errors.New("the USB device list could not be read")
