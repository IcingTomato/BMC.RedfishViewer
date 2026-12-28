//go:build linux

package platform

import (
	"errors"
	"net/url"
	"os/exec"
	"strings"
)

const portalScript = `
import os
import sys
import urllib.parse

try:
    import gi
    gi.require_version("Gio", "2.0")
    gi.require_version("GLib", "2.0")
    from gi.repository import Gio, GLib
except Exception:
    sys.exit(2)

mode = sys.argv[1]
title = sys.argv[2]
arg3 = sys.argv[3] if len(sys.argv) > 3 else ""
arg4 = sys.argv[4] if len(sys.argv) > 4 else ""

try:
    conn = Gio.bus_get_sync(Gio.BusType.SESSION, None)
    unique = conn.get_unique_name()
    if not unique:
        sys.exit(2)
    sender_clean = unique.lstrip(":").replace(".", "_")
    token = f"bmcviewer_{os.getpid()}"
    req_path = f"/org/freedesktop/portal/desktop/request/{sender_clean}/{token}"

    loop = GLib.MainLoop()
    result = {"code": 2, "uri": ""}

    def on_response(_conn, _sender, _path, _iface, _signal, params):
        code, results = params.unpack()
        result["code"] = code
        if code == 0:
            uris = results.get("uris", [])
            if uris:
                result["uri"] = uris[0]
        loop.quit()

    sub_id = conn.signal_subscribe(
        "org.freedesktop.portal.Desktop",
        "org.freedesktop.portal.Request",
        "Response",
        req_path,
        None,
        Gio.DBusSignalFlags.NONE,
        on_response,
    )

    options = {
        "handle_token": GLib.Variant("s", token),
        "modal": GLib.Variant("b", True),
    }

    if mode == "open":
        patterns = [p for p in arg3.split("|") if p]
        if patterns:
            filt_items = [(0, p) for p in patterns]
            filters = [
                ("Supported Files", filt_items),
                ("All Files", [(0, "*")]),
            ]
            options["filters"] = GLib.Variant("a(sa(us))", filters)
        method = "OpenFile"
    else:
        if arg3:
            options["current_name"] = GLib.Variant("s", arg3)
        method = "SaveFile"

    conn.call_sync(
        "org.freedesktop.portal.Desktop",
        "/org/freedesktop/portal/desktop",
        "org.freedesktop.portal.FileChooser",
        method,
        GLib.Variant("(ssa{sv})", ("", title, options)),
        GLib.VariantType("(o)"),
        Gio.DBusCallFlags.NONE,
        -1,
        None,
    )

    loop.run()
    conn.signal_unsubscribe(sub_id)
except Exception:
    sys.exit(2)

code = result["code"]
if code == 0 and result["uri"]:
    parsed = urllib.parse.urlparse(result["uri"])
    if parsed.scheme == "file":
        print(urllib.parse.unquote(parsed.path))
        sys.exit(0)
    print(result["uri"])
    sys.exit(0)
if code != 0:
    sys.exit(1)
sys.exit(2)
`

func formatFilterPatterns(exts []string) []string {
	if len(exts) == 0 {
		return nil
	}
	patterns := make([]string, 0, len(exts))
	for _, e := range exts {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if strings.HasPrefix(e, "*") {
			patterns = append(patterns, e)
		} else if strings.HasPrefix(e, ".") {
			patterns = append(patterns, "*"+e)
		} else {
			patterns = append(patterns, "*."+e)
		}
	}
	return patterns
}

func parsePortalFileURI(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "file://") {
		if u, err := url.Parse(s); err == nil {
			return u.Path
		}
	}
	return s
}

func ensureExt(path, ext string) string {
	p := strings.TrimSpace(path)
	if p != "" && ext != "" && !strings.HasSuffix(strings.ToLower(p), strings.ToLower(ext)) {
		return p + ext
	}
	return p
}

func runPortal(mode, title, arg3, arg4 string) (string, error) {
	py, err := exec.LookPath("python3")
	if err != nil {
		return "", ErrDialogUnavailable
	}
	out, err := exec.Command(py, "-c", portalScript, mode, title, arg3, arg4).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			switch ee.ExitCode() {
			case 1:
				return "", ErrCanceled
			default:
				return "", ErrDialogUnavailable
			}
		}
		return "", ErrDialogUnavailable
	}
	p := parsePortalFileURI(string(out))
	if p == "" {
		return "", ErrDialogUnavailable
	}
	return p, nil
}

func openViaPortal(title string, exts []string) (string, error) {
	patterns := formatFilterPatterns(exts)
	return runPortal("open", title, strings.Join(patterns, "|"), "")
}

func saveViaPortal(title, suggestedName, ext string) (string, error) {
	name := suggestedName + ext
	p, err := runPortal("save", title, name, ext)
	if err != nil {
		return "", err
	}
	return ensureExt(p, ext), nil
}

// OpenFile tries XDG Desktop Portal first, then zenity, kdialog, or yad on Linux.
func OpenFile(title string, exts []string) (string, error) {
	if p, err := openViaPortal(title, exts); err == nil || errors.Is(err, ErrCanceled) {
		return p, err
	}
	patterns := formatFilterPatterns(exts)
	if zenity, err := exec.LookPath("zenity"); err == nil {
		args := []string{"--file-selection", "--title=" + title}
		if len(patterns) > 0 {
			args = append(args, "--file-filter=Supported | "+strings.Join(patterns, " "))
		}
		out, err := exec.Command(zenity, args...).Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return "", ErrCanceled
			}
			return "", ErrDialogUnavailable
		}
		return strings.TrimSpace(string(out)), nil
	}
	if kdialog, err := exec.LookPath("kdialog"); err == nil {
		filter := strings.Join(patterns, " ")
		args := []string{"--getopenfilename", ".", filter, "--title", title}
		out, err := exec.Command(kdialog, args...).Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return "", ErrCanceled
			}
			return "", ErrDialogUnavailable
		}
		return strings.TrimSpace(string(out)), nil
	}
	if yad, err := exec.LookPath("yad"); err == nil {
		args := []string{"--file", "--title=" + title}
		if len(patterns) > 0 {
			args = append(args, "--file-filter=Supported | "+strings.Join(patterns, " "))
		}
		out, err := exec.Command(yad, args...).Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return "", ErrCanceled
			}
			return "", ErrDialogUnavailable
		}
		return strings.TrimSpace(string(out)), nil
	}
	return "", ErrDialogUnavailable
}

// SaveFile tries XDG Desktop Portal first, then zenity, kdialog, or yad on Linux.
func SaveFile(title, suggestedName, ext string) (string, error) {
	if p, err := saveViaPortal(title, suggestedName, ext); err == nil || errors.Is(err, ErrCanceled) {
		return p, err
	}
	name := suggestedName + ext
	if zenity, err := exec.LookPath("zenity"); err == nil {
		args := []string{
			"--file-selection", "--save", "--confirm-overwrite",
			"--title=" + title,
			"--filename=" + name,
		}
		out, err := exec.Command(zenity, args...).Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return "", ErrCanceled
			}
			return "", ErrDialogUnavailable
		}
		return ensureExt(string(out), ext), nil
	}
	if kdialog, err := exec.LookPath("kdialog"); err == nil {
		args := []string{"--getsavefilename", name, "*" + ext, "--title", title}
		out, err := exec.Command(kdialog, args...).Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return "", ErrCanceled
			}
			return "", ErrDialogUnavailable
		}
		return ensureExt(string(out), ext), nil
	}
	if yad, err := exec.LookPath("yad"); err == nil {
		args := []string{
			"--file", "--save", "--confirm-overwrite",
			"--title=" + title,
			"--filename=" + name,
		}
		out, err := exec.Command(yad, args...).Output()
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				return "", ErrCanceled
			}
			return "", ErrDialogUnavailable
		}
		return ensureExt(string(out), ext), nil
	}
	return "", ErrDialogUnavailable
}
