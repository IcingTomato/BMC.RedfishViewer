package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/export"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
)

type componentsState struct {
	cancel        context.CancelFunc
	busy          bool
	status        string
	err           string
	readErrors    []string
	host          string
	catIdx        int
	allItems      []redfish.ComponentItem
	filtered      []redfish.ComponentItem
	itemIdx       int
	focusPane     int // 0=categories, 1=items, 2=detail
	showRaw       bool
	searchInput   textinput.Model
	searchFocused bool
	limitInput    textinput.Model
	limitFocused  bool
	detailVP      viewport.Model
}

func (m *Model) initComponents() {
	si := textinput.New()
	si.Placeholder = "filter items…"
	si.Width = 28
	m.cmp.searchInput = si

	li := textinput.New()
	li.Placeholder = "0"
	li.SetValue("0")
	li.CharLimit = 5
	li.Width = 6
	m.cmp.limitInput = li

	m.cmp.focusPane = 1
	m.cmp.detailVP = newViewport()
	m.cmp.status = "Select a hardware category and press r to load."
}

func (m *Model) cancelComponents() {
	if m.cmp.cancel != nil {
		m.cmp.cancel()
		m.cmp.cancel = nil
	}
	m.cmp.busy = false
}

func (m *Model) startComponentsLoad(refresh bool) tea.Cmd {
	svc := m.session.CurrentService()
	if svc == nil {
		m.cmp.err = "Connect to a BMC on 1:Connect first."
		return nil
	}
	if m.cmp.catIdx < 0 || m.cmp.catIdx >= len(redfish.ComponentCategories) {
		m.cmp.catIdx = 0
	}
	cat := redfish.ComponentCategories[m.cmp.catIdx]
	limit := parseIntOrDefault(m.cmp.limitInput.Value(), 0)

	m.cancelComponents()
	ctx, cancel := context.WithCancel(context.Background())
	m.cmp.cancel = cancel
	m.cmp.busy = true
	m.cmp.err = ""
	m.cmp.status = fmt.Sprintf("Loading %s…", cat.Label)
	host := svc.Client.Host

	return func() tea.Msg {
		if refresh {
			svc.Client.ClearCache()
		}
		res, err := svc.GetComponent(ctx, cat.Key, limit)
		return componentsDoneMsg{host: host, catKey: cat.Key, result: res, err: err}
	}
}

func (m *Model) handleComponentsDone(msg componentsDoneMsg) tea.Cmd {
	m.cmp.busy = false
	m.cmp.cancel = nil
	if msg.err != nil {
		m.cmp.err = formatErrMsg(msg.err)
		m.cmp.status = "Component load failed"
		return m.setToast(m.cmp.err, true)
	}
	m.cmp.host = msg.host
	m.cmp.allItems = msg.result.Items
	m.cmp.readErrors = msg.result.Errors
	m.applyComponentFilter()
	m.cmp.status = fmt.Sprintf("%s: %d items (%d shown)", redfish.ComponentLabel(msg.catKey), len(m.cmp.allItems), len(m.cmp.filtered))
	return nil
}

func (m *Model) applyComponentFilter() {
	q := strings.ToLower(strings.TrimSpace(m.cmp.searchInput.Value()))
	out := make([]redfish.ComponentItem, 0, len(m.cmp.allItems))
	for _, it := range m.cmp.allItems {
		if q != "" {
			hay := strings.ToLower(it.Name() + " " + it.Summary() + " " + it.URL)
			if !strings.Contains(hay, q) {
				matched := false
				for _, p := range it.Properties() {
					if strings.Contains(strings.ToLower(p.Name+" "+p.Value), q) {
						matched = true
						break
					}
				}
				if !matched {
					continue
				}
			}
		}
		out = append(out, it)
	}
	m.cmp.filtered = out
	m.cmp.itemIdx = clamp(m.cmp.itemIdx, 0, max(0, len(out)-1))
	m.refreshComponentDetail()
}

func (m *Model) refreshComponentDetail() {
	if len(m.cmp.filtered) == 0 || m.cmp.itemIdx < 0 || m.cmp.itemIdx >= len(m.cmp.filtered) {
		m.cmp.detailVP.SetContent("No component selected.")
		return
	}
	it := m.cmp.filtered[m.cmp.itemIdx]
	if m.cmp.showRaw {
		raw := redfish.RawJSON(it.Data)
		if it.IsGPU() && it.Metrics != nil {
			raw += "\n\n// MemoryMetrics\n" + redfish.RawJSON(it.Metrics)
		}
		m.cmp.detailVP.SetContent(raw)
		m.cmp.detailVP.GotoTop()
		return
	}
	var b strings.Builder
	b.WriteString(m.styles.SectionTitle.Render(it.Name()) + "\n")
	if it.URL != "" {
		b.WriteString(m.styles.Muted.Render(it.URL) + "\n")
	}
	b.WriteString("\n")
	for _, p := range it.AllProperties() {
		fmt.Fprintf(&b, "%s  %s\n", m.styles.Label.Render(p.Name+":"), p.Value)
	}
	if it.IsGPU() && it.Metrics != nil {
		b.WriteString("\n" + m.styles.SectionTitle.Render("GPU DRAM MemoryMetrics") + "\n")
		for _, p := range it.MetricsProperties() {
			fmt.Fprintf(&b, "%s  %s\n", m.styles.Label.Render(p.Name+":"), p.Value)
		}
	}
	if len(m.cmp.readErrors) > 0 {
		b.WriteString("\n" + m.styles.BadgeWarn.Render("Read warnings:") + "\n")
		for _, e := range m.cmp.readErrors {
			b.WriteString("• " + e + "\n")
		}
	}
	m.cmp.detailVP.SetContent(b.String())
	m.cmp.detailVP.GotoTop()
}

func (m *Model) updateComponents(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()

	if m.cmp.searchFocused {
		switch k {
		case "esc", "enter":
			m.cmp.searchFocused = false
			m.cmp.searchInput.Blur()
			return nil
		default:
			var cmd tea.Cmd
			m.cmp.searchInput, cmd = m.cmp.searchInput.Update(msg)
			m.applyComponentFilter()
			return cmd
		}
	}

	if m.cmp.limitFocused {
		switch k {
		case "esc":
			m.cmp.limitFocused = false
			m.cmp.limitInput.Blur()
			return nil
		case "enter":
			m.cmp.limitFocused = false
			m.cmp.limitInput.Blur()
			return m.startComponentsLoad(false)
		default:
			var cmd tea.Cmd
			m.cmp.limitInput, cmd = m.cmp.limitInput.Update(msg)
			return cmd
		}
	}

	switch k {
	case "tab":
		m.cmp.focusPane = (m.cmp.focusPane + 1) % 3
	case "shift+tab":
		m.cmp.focusPane = (m.cmp.focusPane + 2) % 3
	case "[":
		m.cmp.catIdx = (m.cmp.catIdx - 1 + len(redfish.ComponentCategories)) % len(redfish.ComponentCategories)
		return m.startComponentsLoad(false)
	case "]":
		m.cmp.catIdx = (m.cmp.catIdx + 1) % len(redfish.ComponentCategories)
		return m.startComponentsLoad(false)
	case "r":
		return m.startComponentsLoad(true)
	case "x":
		if m.cmp.busy {
			m.cancelComponents()
			return m.setToast("Component load canceled", false)
		}
	case "/":
		m.cmp.searchFocused = true
		m.cmp.searchInput.Focus()
	case "l":
		m.cmp.limitFocused = true
		m.cmp.limitInput.Focus()
	case "v":
		m.cmp.showRaw = !m.cmp.showRaw
		m.refreshComponentDetail()
	case "o":
		if m.cmp.itemIdx >= 0 && m.cmp.itemIdx < len(m.cmp.filtered) {
			return m.openInBrowser(m.cmp.filtered[m.cmp.itemIdx].URL)
		}
	case "y":
		if m.cmp.itemIdx >= 0 && m.cmp.itemIdx < len(m.cmp.filtered) {
			it := m.cmp.filtered[m.cmp.itemIdx]
			osc52Copy(redfish.RawJSON(it.Data))
			return m.setToast("Copied component JSON via OSC 52", false)
		}
	case "e":
		if len(m.cmp.filtered) == 0 {
			return m.setToast("No components to export", true)
		}
		cat := redfish.ComponentCategories[m.cmp.catIdx]
		name := fmt.Sprintf("bmc_%s_%s_%s.txt", cat.Key, export.SafeFileHost(m.cmp.host), time.Now().Format("20060102_150405"))
		content := export.FormatComponents(m.cmp.host, cat.Key, m.cmp.filtered, m.cmp.readErrors)
		m.openPathPrompt("Export Components TXT", "Enter output file path (Tab to complete):", name, ".txt", func(path string) tea.Cmd {
			saved, err := writeFileEnsureExt(path, ".txt", []byte(content))
			if err != nil {
				return m.setToast("Export failed: "+err.Error(), true)
			}
			return m.setToast("Exported: "+saved, false)
		})
	case "E":
		if len(m.cmp.filtered) == 0 {
			return m.setToast("No components to export", true)
		}
		cat := redfish.ComponentCategories[m.cmp.catIdx]
		name := fmt.Sprintf("bmc_%s_%s_%s.json", cat.Key, export.SafeFileHost(m.cmp.host), time.Now().Format("20060102_150405"))
		content := export.FormatComponentsJSON(m.cmp.filtered)
		m.openPathPrompt("Export Components JSON", "Enter output file path (Tab to complete):", name, ".json", func(path string) tea.Cmd {
			saved, err := writeFileEnsureExt(path, ".json", []byte(content))
			if err != nil {
				return m.setToast("Export failed: "+err.Error(), true)
			}
			return m.setToast("Exported: "+saved, false)
		})
	case "j", "down":
		switch m.cmp.focusPane {
		case 0:
			m.cmp.catIdx = clamp(m.cmp.catIdx+1, 0, len(redfish.ComponentCategories)-1)
		case 1:
			if len(m.cmp.filtered) > 0 {
				m.cmp.itemIdx = clamp(m.cmp.itemIdx+1, 0, len(m.cmp.filtered)-1)
				m.refreshComponentDetail()
			}
		case 2:
			var cmd tea.Cmd
			m.cmp.detailVP, cmd = m.cmp.detailVP.Update(msg)
			return cmd
		}
	case "k", "up":
		switch m.cmp.focusPane {
		case 0:
			m.cmp.catIdx = clamp(m.cmp.catIdx-1, 0, len(redfish.ComponentCategories)-1)
		case 1:
			if len(m.cmp.filtered) > 0 {
				m.cmp.itemIdx = clamp(m.cmp.itemIdx-1, 0, len(m.cmp.filtered)-1)
				m.refreshComponentDetail()
			}
		case 2:
			var cmd tea.Cmd
			m.cmp.detailVP, cmd = m.cmp.detailVP.Update(msg)
			return cmd
		}
	case "enter":
		if m.cmp.focusPane == 0 {
			m.cmp.focusPane = 1
			return m.startComponentsLoad(false)
		}
	case "pgdown", "pgup", "ctrl+d", "ctrl+u":
		var cmd tea.Cmd
		m.cmp.detailVP, cmd = m.cmp.detailVP.Update(msg)
		return cmd
	}
	return nil
}

func (m *Model) componentsHints() string {
	if m.cmp.searchFocused || m.cmp.limitFocused {
		return joinHints(m.styles.hint("Enter/Esc", "done"))
	}
	return joinHints(
		m.styles.hint("Tab", "pane"),
		m.styles.hint("[/]", "category"),
		m.styles.hint("j/k", "move/scroll"),
		m.styles.hint("r", "refresh"),
		m.styles.hint("/", "search"),
		m.styles.hint("l", "limit"),
		m.styles.hint("v", "raw"),
		m.styles.hint("o", "browser"),
		m.styles.hint("e/E", "export"),
		m.styles.hint("y", "copy"),
	)
}

func (m *Model) viewComponents(w, h int) string {
	cat := redfish.ComponentCategories[m.cmp.catIdx]
	bar := fmt.Sprintf("Category: %s (%d/%d)  Limit: %s  Search: %s",
		m.styles.BadgeInfo.Render(cat.Label), m.cmp.catIdx+1, len(redfish.ComponentCategories),
		m.cmp.limitInput.View(), m.cmp.searchInput.View())
	if m.cmp.busy {
		bar = m.spinner.View() + " " + m.cmp.status
	}
	barPane := m.styles.renderPane("Components Filter", bar, w, 3, false)

	bodyH := max(6, h-3)
	catW := clamp(w/5, 18, 24)
	itemW := clamp(w/3, 24, 34)
	detailW := max(20, w-catW-itemW)

	// Categories list
	catStart, catEnd := listWindow(m.cmp.catIdx, len(redfish.ComponentCategories), max(1, bodyH-3))
	var catLines []string
	for i := catStart; i < catEnd; i++ {
		label := trunc(redfish.ComponentCategories[i].Label, catW-6)
		if i == m.cmp.catIdx {
			catLines = append(catLines, m.styles.ItemSelected.Render(padRight("▸ "+label, catW-4)))
		} else {
			catLines = append(catLines, "  "+label)
		}
	}
	catPane := m.styles.renderPane("Categories (18)", strings.Join(catLines, "\n"), catW, bodyH, m.cmp.focusPane == 0 && m.focusPane == FocusMain)

	// Items list
	var itemLines []string
	if len(m.cmp.filtered) == 0 {
		if m.cmp.err != "" {
			itemLines = append(itemLines, m.styles.ErrText.Render(wrapText(m.cmp.err, itemW-4)))
		} else {
			itemLines = append(itemLines, m.styles.Muted.Render(m.cmp.status))
		}
	} else {
		start, end := listWindow(m.cmp.itemIdx, len(m.cmp.filtered), max(1, bodyH-3))
		for i := start; i < end; i++ {
			it := m.cmp.filtered[i]
			label := trunc(it.Name(), itemW-6)
			if i == m.cmp.itemIdx {
				itemLines = append(itemLines, m.styles.ItemSelected.Render(padRight("▸ "+label, itemW-4)))
			} else {
				itemLines = append(itemLines, "  "+label)
			}
		}
	}
	itemTitle := fmt.Sprintf("Items (%d/%d)", len(m.cmp.filtered), len(m.cmp.allItems))
	itemPane := m.styles.renderPane(itemTitle, strings.Join(itemLines, "\n"), itemW, bodyH, m.cmp.focusPane == 1 && m.focusPane == FocusMain)

	// Detail viewport
	m.cmp.detailVP.Width = max(16, detailW-4)
	m.cmp.detailVP.Height = max(2, bodyH-3)
	detailTitle := "Component Detail"
	if m.cmp.showRaw {
		detailTitle += " [Raw JSON]"
	}
	detailPane := m.styles.renderPane(detailTitle, m.cmp.detailVP.View(), detailW, bodyH, m.cmp.focusPane == 2 && m.focusPane == FocusMain)

	row := lipgloss.JoinHorizontal(lipgloss.Top, catPane, itemPane, detailPane)
	return lipgloss.JoinVertical(lipgloss.Left, barPane, row)
}
