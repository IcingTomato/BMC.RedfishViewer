//go:build darwin

package platform

import (
	"fmt"
	"os/exec"
	"strings"
)

// OpenFile invokes macOS Finder chooser via osascript.
func OpenFile(title string, _ []string) (string, error) {
	script := fmt.Sprintf(`POSIX path of (choose file with prompt %q)`, title)
	out, err := exec.Command("osascript", "-e", script).Output()
	if err != nil {
		return "", ErrCanceled
	}
	return strings.TrimSpace(string(out)), nil
}

// SaveFile invokes macOS save dialog via osascript.
func SaveFile(title, suggestedName, ext string) (string, error) {
	script := fmt.Sprintf(`POSIX path of (choose file name with prompt %q default name %q)`, title, suggestedName+ext)
	out, err := exec.Command("osascript", "-e", script).Output()
	if err != nil {
		return "", ErrCanceled
	}
	p := strings.TrimSpace(string(out))
	if p != "" && ext != "" && !strings.HasSuffix(strings.ToLower(p), strings.ToLower(ext)) {
		p += ext
	}
	return p, nil
}
