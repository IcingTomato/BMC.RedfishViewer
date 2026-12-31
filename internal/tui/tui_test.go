package tui

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/bom"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/kvm"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
)

func TestModelNavigationAndOverlays(t *testing.T) {
	m := NewModel()
	defer m.Shutdown()

	// Resize event
	_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	if v := m.View(); !strings.Contains(v, "BMC Redfish TUI") {
		t.Fatalf("expected header in view")
	}

	// Switch across all 7 pages via number keys (connect starts not editing)
	pages := []struct {
		key  string
		want Page
	}{
		{"2", PageOverview},
		{"3", PageLogs},
		{"4", PageComponents},
		{"5", PageBrowser},
		{"6", PageBOM},
		{"7", PageKvm},
		{"1", PageConnect},
	}
	for _, tc := range pages {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(tc.key)})
		if m.activePage != tc.want {
			t.Fatalf("key %q: got page %v, want %v", tc.key, m.activePage, tc.want)
		}
		if m.View() == "" {
			t.Fatalf("page %v rendered empty view", tc.want)
		}
	}

	// Toggle sidebar
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("b")})
	if m.showSidebar {
		t.Fatalf("expected sidebar hidden after 'b'")
	}

	// Help overlay
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
	if !m.showHelp || !strings.Contains(m.View(), "Keyboard Shortcuts") {
		t.Fatalf("expected help overlay")
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.showHelp {
		t.Fatalf("expected help overlay closed on Esc")
	}

	// Confirm modal gates action
	confirmed := false
	m.openConfirm("Danger", "Proceed?", "/redfish/v1/test", "OK", true, func() tea.Cmd {
		confirmed = true
		return nil
	})
	if !strings.Contains(m.View(), "Proceed?") {
		t.Fatalf("expected confirm modal text")
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if m.confirm.open || confirmed {
		t.Fatalf("expected confirm cancelled on 'n'")
	}
	m.openConfirm("Danger", "Proceed?", "/redfish/v1/test", "OK", true, func() tea.Cmd {
		confirmed = true
		return nil
	})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.confirm.open || !confirmed {
		t.Fatalf("expected confirm executed on Enter")
	}
}

func TestParseBrowserViewAndClearLog(t *testing.T) {
	res := &redfish.Resource{
		URL:        "/redfish/v1/Managers/Self/LogServices/EventLog",
		StatusCode: 200,
		Data: map[string]any{
			"Id":   "EventLog",
			"Name": "System Event Log",
			"Members": []any{
				map[string]any{"@odata.id": "/redfish/v1/item/1", "Name": "Item 1"},
			},
			"Members@odata.nextLink": "/redfish/v1/next",
			"Entries": map[string]any{
				"@odata.id": "/redfish/v1/Managers/Self/LogServices/EventLog/Entries",
			},
			"Actions": map[string]any{
				"#LogService.ClearLog": map[string]any{
					"target": "/redfish/v1/Managers/Self/LogServices/EventLog/Actions/LogService.ClearLog",
				},
			},
		},
	}
	props, links, clearTarget := parseBrowserView(res)
	if len(props) == 0 {
		t.Fatal("expected parsed properties")
	}
	if len(links) != 3 {
		t.Fatalf("expected 3 links (member, nextLink, Entries), got %d", len(links))
	}
	if clearTarget == "" {
		t.Fatal("expected ClearLog target extracted")
	}
}

func TestLogAndComponentClientFilters(t *testing.T) {
	m := NewModel()
	defer m.Shutdown()

	m.logs.allRecords = []redfish.LogRecord{
		{Timestamp: "2026-01-01T10:00:00Z", Severity: "Critical", EntryID: "1", Message: "GPU XID error"},
		{Timestamp: "2026-01-01T10:05:00Z", Severity: "OK", EntryID: "2", Message: "Power restored"},
	}
	m.logs.sevIdx = 1 // Critical
	m.applyLogClientFilters()
	if len(m.logs.filtered) != 1 || m.logs.filtered[0].EntryID != "1" {
		t.Fatalf("expected 1 critical log, got %d", len(m.logs.filtered))
	}
	m.logs.sevIdx = 0
	m.logs.searchInput.SetValue("restored")
	m.applyLogClientFilters()
	if len(m.logs.filtered) != 1 || m.logs.filtered[0].EntryID != "2" {
		t.Fatalf("expected search match for 'restored', got %d", len(m.logs.filtered))
	}

	m.cmp.allItems = []redfish.ComponentItem{
		{URL: "/cpu/1", Data: map[string]any{"Id": "CPU1", "Name": "Processor 1"}},
		{URL: "/cpu/2", Data: map[string]any{"Id": "CPU2", "Name": "Processor 2"}},
	}
	m.cmp.searchInput.SetValue("CPU2")
	m.applyComponentFilter()
	if len(m.cmp.filtered) != 1 || m.cmp.filtered[0].URL != "/cpu/2" {
		t.Fatalf("expected CPU2 filter match, got %d", len(m.cmp.filtered))
	}
}

func TestRenderRGBAHalfBlocksAndKeyMap(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 0x20, G: 0x80, B: 0xFF, A: 0xFF})
		}
	}
	out := renderRGBAHalfBlocks(img, 8, 8, 16, 8)
	if !strings.Contains(out, "▀") || !strings.Contains(out, "\x1b[38;2;32;128;255m") {
		t.Fatalf("expected truecolor half-block ANSI output, got %q", out)
	}
	if teaKeyToKVM(tea.KeyMsg{Type: tea.KeyEnter}) != kvm.KeyEnter {
		t.Fatalf("Enter mapping mismatch")
	}
	if teaKeyToKVM(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}}) != kvm.KeyName("a") {
		t.Fatalf("rune 'a' mapping mismatch")
	}
}

func TestPathCompleteAndBOMTemplateRoundtrip(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "bmc_nodes.csv")
	if err := os.WriteFile(sample, []byte("10.0.0.1 admin pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := completePath(filepath.Join(dir, "bmc_n"))
	if got != sample {
		t.Fatalf("completePath got %q, want %q", got, sample)
	}

	m := NewModel()
	defer m.Shutdown()
	spec := m.buildBOMSpec()
	tplPath := filepath.Join(dir, "tpl.json")
	if err := bom.SaveTemplateFile(tplPath, spec); err != nil {
		t.Fatal(err)
	}
	loaded, err := bom.LoadTemplateFile(tplPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Categories) == 0 || len(loaded.Categories) != len(spec.Categories) {
		t.Fatalf("BOM template roundtrip mismatch: got %d want %d", len(loaded.Categories), len(spec.Categories))
	}
	if !isTLSError("x509: certificate signed by unknown authority") {
		t.Fatal("expected TLS error detection")
	}
	if trunc("测试超长字符串内容", 8) == "测试超长字符串内容" {
		t.Fatal("expected CJK truncation")
	}
}
