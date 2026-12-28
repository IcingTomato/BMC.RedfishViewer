package platform

import "errors"

// ErrDialogUnavailable is returned when no native OS file dialog helper is present.
var ErrDialogUnavailable = errors.New("native file dialog unavailable")

// ErrCanceled is returned when the user cancels a native file dialog.
var ErrCanceled = errors.New("file dialog canceled")
