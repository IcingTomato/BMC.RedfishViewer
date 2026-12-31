package tui

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
)

func trunc(s string, maxW int) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	if maxW <= 0 {
		return ""
	}
	if runewidth.StringWidth(s) <= maxW {
		return s
	}
	if maxW == 1 {
		return "…"
	}
	return runewidth.Truncate(s, maxW, "…")
}

func wrapText(s string, width int) string {
	if width <= 4 {
		return s
	}
	return lipgloss.NewStyle().Width(width).Render(s)
}

func padRight(s string, w int) string {
	sw := runewidth.StringWidth(s)
	if sw >= w {
		return trunc(s, w)
	}
	return s + strings.Repeat(" ", w-sw)
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func listWindow(cursor, total, height int) (start, end int) {
	if total <= 0 || height <= 0 {
		return 0, 0
	}
	if total <= height {
		return 0, total
	}
	half := height / 2
	start = cursor - half
	if start < 0 {
		start = 0
	}
	end = start + height
	if end > total {
		end = total
		start = end - height
	}
	return start, end
}

func isTLSError(msg string) bool {
	low := strings.ToLower(msg)
	return strings.Contains(low, "x509") || strings.Contains(low, "certificate") || strings.Contains(low, "tls:")
}

func formatErrMsg(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) {
		return "Operation canceled"
	}
	return err.Error()
}

func parseIntOrDefault(s string, fallback int) int {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return fallback
	}
	return v
}

func parseFloatOrDefault(s string, fallback float64) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return fallback
	}
	return v
}

func expandPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	if p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	} else if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// completePath returns a single Tab-completed path suggestion or the longest common prefix.
func completePath(raw string) string {
	p := expandPath(raw)
	if p == "" {
		p = "." + string(filepath.Separator)
	}
	dir := filepath.Dir(p)
	base := filepath.Base(p)
	if strings.HasSuffix(p, string(filepath.Separator)) {
		dir = p
		base = ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return raw
	}
	var matches []string
	for _, e := range entries {
		name := e.Name()
		if base == "" || strings.HasPrefix(strings.ToLower(name), strings.ToLower(base)) {
			full := filepath.Join(dir, name)
			if e.IsDir() {
				full += string(filepath.Separator)
			}
			matches = append(matches, full)
		}
	}
	if len(matches) == 0 {
		return raw
	}
	if len(matches) == 1 {
		return matches[0]
	}
	prefix := matches[0]
	for _, m := range matches[1:] {
		i := 0
		for i < len(prefix) && i < len(m) && prefix[i] == m[i] {
			i++
		}
		prefix = prefix[:i]
	}
	if len(prefix) > len(p) {
		return prefix
	}
	return raw
}

// osc52Copy emits an OSC 52 escape sequence to copy text to the local terminal clipboard over SSH/tmux.
func osc52Copy(text string) {
	if text == "" {
		return
	}
	enc := base64.StdEncoding.EncodeToString([]byte(text))
	if os.Getenv("TMUX") != "" {
		fmt.Fprintf(os.Stdout, "\x1bPtmux;\x1b\x1b]52;c;%s\x07\x1b\\", enc)
	} else {
		fmt.Fprintf(os.Stdout, "\x1b]52;c;%s\x07", enc)
	}
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// browserLink describes a navigable Redfish link inside the Resource Browser.
type browserLink struct {
	name string
	url  string
	desc string
}

// parseBrowserView flattens a Redfish resource into properties, navigable links, and ClearLog target.
func parseBrowserView(res *redfish.Resource) ([]redfish.PropertyRow, []browserLink, string) {
	var props []redfish.PropertyRow
	var links []browserLink
	clearTarget := ""
	if res == nil {
		return nil, nil, ""
	}
	switch data := res.Data.(type) {
	case map[string]any:
		if members, ok := data["Members"].([]any); ok {
			for i, m := range members {
				mURL := redfish.GetString(m, "@odata.id")
				if mURL != "" {
					links = append(links, browserLink{
						name: redfish.ResourceName(m, mURL),
						url:  mURL,
						desc: fmt.Sprintf("Member %d", i+1),
					})
				}
			}
		}
		if next := redfish.GetString(data, "Members@odata.nextLink"); next != "" {
			links = append(links, browserLink{name: "Next Page", url: next, desc: "Members@odata.nextLink"})
		}
		for _, k := range sortedMapKeys(data) {
			if k == "Members" || k == "Members@odata.nextLink" || k == "@odata.context" || k == "@odata.etag" {
				continue
			}
			val := data[k]
			if k == "Actions" {
				if actions, ok := val.(map[string]any); ok {
					props = append(props, redfish.PropertyRow{Name: "Actions", Value: "Only ClearLog can be executed after confirmation"})
					for _, ak := range sortedMapKeys(actions) {
						av := actions[ak]
						target := redfish.GetString(av, "target")
						if strings.HasSuffix(strings.ToLower(ak), "logservice.clearlog") && target != "" {
							clearTarget = target
						}
						props = append(props, redfish.PropertyRow{Name: "POST " + ak, Value: target})
						if info := redfish.GetProp(av, "@Redfish.ActionInfo"); info != nil {
							infoLink := redfish.GetString(info, "@odata.id")
							if infoLink == "" {
								if s, ok := info.(string); ok {
									infoLink = s
								}
							}
							if infoLink != "" {
								links = append(links, browserLink{name: ak + " Info", url: infoLink, desc: "ActionInfo"})
							}
						}
					}
					continue
				}
			}
			if link := redfish.GetString(val, "@odata.id"); link != "" {
				links = append(links, browserLink{
					name: redfish.Translated(k),
					url:  link,
					desc: redfish.ResourceName(val, link),
				})
				if obj, ok := val.(map[string]any); ok {
					rem := make(map[string]any)
					for ck, cv := range obj {
						if ck != "@odata.id" {
							rem[ck] = cv
						}
					}
					if len(rem) > 0 {
						props = append(props, redfish.Flatten(rem, k, nil)...)
					}
				}
				continue
			}
			props = append(props, redfish.Flatten(map[string]any{k: val}, "", nil)...)
		}
	case []any:
		props = append(props, redfish.Flatten(data, "", nil)...)
	default:
		if res.Text != "" {
			props = append(props, redfish.PropertyRow{Name: "Content (" + res.ContentType + ")", Value: res.Text})
		} else {
			props = append(props, redfish.PropertyRow{Name: "No parsable body", Value: res.ContentType})
		}
	}
	return props, links, clearTarget
}

func (s Styles) healthBadge(health string) string {
	low := strings.ToLower(strings.TrimSpace(health))
	switch low {
	case "ok":
		return s.BadgeOK.Render("[OK]")
	case "warning":
		return s.BadgeWarn.Render("[WARN]")
	case "critical", "fatal":
		return s.BadgeErr.Render("[" + strings.ToUpper(low) + "]")
	case "info", "informational":
		return s.BadgeInfo.Render("[INFO]")
	case "":
		return s.BadgeMuted.Render("[-]")
	default:
		return s.BadgeMuted.Render("[" + strings.ToUpper(trunc(health, 8)) + "]")
	}
}

func (s Styles) hint(k, desc string) string {
	return s.KeyHint.Render(k) + " " + s.KeyDesc.Render(desc)
}

func joinHints(hints ...string) string {
	return strings.Join(hints, "  ")
}

func (s Styles) renderPane(title, body string, width, height int, focused bool) string {
	if width < 4 {
		width = 4
	}
	if height < 3 {
		height = 3
	}
	innerW := width - 2
	innerH := height - 2
	if title != "" {
		titleLine := s.SectionTitle.Render(trunc(title, innerW-2))
		body = titleLine + "\n" + body
	}
	lines := strings.Split(body, "\n")
	if len(lines) > innerH {
		lines = lines[:innerH]
	}
	for i := range lines {
		if lipgloss.Width(lines[i]) > innerW-2 {
			// Safe clip via lipgloss
			lines[i] = lipgloss.NewStyle().MaxWidth(innerW - 2).Render(lines[i])
		}
	}
	for len(lines) < innerH {
		lines = append(lines, "")
	}
	style := s.Pane
	if focused {
		style = s.PaneFocused
	}
	return style.Width(innerW).Height(innerH).Render(strings.Join(lines, "\n"))
}

func renderCheckbox(checked bool) string {
	if checked {
		return "[x]"
	}
	return "[ ]"
}

func writeFileEnsureExt(path, ext string, data []byte) (string, error) {
	p := expandPath(path)
	if p == "" {
		return "", fmt.Errorf("empty file path")
	}
	if ext != "" && !strings.HasSuffix(strings.ToLower(p), strings.ToLower(ext)) {
		p += ext
	}
	if dir := filepath.Dir(p); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return "", err
	}
	return p, nil
}
