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

var (
	tuiLogModes = []struct{ label, value string }{
		{"IPMI SEL", "sel"},
		{"HGX Logs", "hgx"},
		{"All Services", "all"},
	}
	tuiLogSeverities = []string{"All", "Critical", "Fatal", "Warning", "Info", "OK", "Unknown"}
)

const (
	tfExactDate = iota
	tfExactTime
	tfStartDate
	tfStartTime
	tfEndDate
	tfEndTime
	tfDuration
	tfCount
)

type logsState struct {
	cancel          context.CancelFunc
	busy            bool
	status          string
	progress        string
	err             string
	readErrors      []string
	host            string
	mode            int // 0=sel, 1=hgx, 2=all
	services        []redfish.LogService
	svcIdx          int // 0=auto, 1..len=specific
	sevIdx          int
	allRecords      []redfish.LogRecord
	filtered        []redfish.LogRecord
	selectedIdx     int
	showRaw         bool
	focusDetail     bool
	searchInput     textinput.Model
	searchFocused   bool
	limitInput      textinput.Model
	limitFocused    bool
	timeFilterOpen  bool
	timeFilterIdx   int
	timeInputs      [tfCount]textinput.Model
	detailVP        viewport.Model
}

func (m *Model) initLogs() {
	si := textinput.New()
	si.Placeholder = "search message, ID, origin…"
	si.Width = 30
	m.logs.searchInput = si

	li := textinput.New()
	li.Placeholder = "200"
	li.SetValue("200")
	li.CharLimit = 6
	li.Width = 7
	m.logs.limitInput = li

	placeholders := [tfCount]string{"YYYY-MM-DD", "HH:mm[:ss]", "YYYY-MM-DD", "HH:mm[:ss]", "YYYY-MM-DD", "HH:mm[:ss]", "e.g. 30m, 2h, 7d"}
	for i := range m.logs.timeInputs {
		ti := textinput.New()
		ti.Placeholder = placeholders[i]
		ti.Width = 18
		m.logs.timeInputs[i] = ti
	}
	m.logs.detailVP = newViewport()
	m.logs.status = "Select mode (m) and press r to query logs."
}

func (m *Model) cancelLogs() {
	if m.logs.cancel != nil {
		m.logs.cancel()
		m.logs.cancel = nil
	}
	m.logs.busy = false
}

func (m *Model) resetLogsForHost() {
	m.logs.services = nil
	m.logs.svcIdx = 0
	m.logs.allRecords = nil
	m.logs.filtered = nil
	m.logs.selectedIdx = 0
	m.logs.readErrors = nil
	m.logs.err = ""
	m.logs.detailVP.SetContent("")
}

func (m *Model) startDiscoverLogServices(refresh bool) tea.Cmd {
	svc := m.session.CurrentService()
	if svc == nil {
		return nil
	}
	m.cancelLogs()
	ctx, cancel := context.WithCancel(context.Background())
	m.logs.cancel = cancel
	m.logs.busy = true
	m.logs.status = "Discovering log services…"
	host := svc.Client.Host
	return func() tea.Msg {
		svcs, err := svc.LogServices(ctx, refresh)
		return logServicesDoneMsg{host: host, services: svcs, err: err}
	}
}

func (m *Model) handleLogServicesDone(msg logServicesDoneMsg) tea.Cmd {
	m.logs.busy = false
	m.logs.cancel = nil
	m.logs.host = msg.host
	if msg.err != nil {
		m.logs.err = formatErrMsg(msg.err)
		return m.setToast(m.logs.err, true)
	}
	m.logs.services = msg.services
	m.logs.svcIdx = 0
	m.logs.status = fmt.Sprintf("Found %d log services. Press r to query.", len(msg.services))
	return nil
}

func (m *Model) startLogsQuery() tea.Cmd {
	svc := m.session.CurrentService()
	if svc == nil {
		m.logs.err = "Connect to a BMC on 1:Connect first."
		return m.setToast(m.logs.err, true)
	}
	filterIn := redfish.FilterInput{
		ExactDate: m.logs.timeInputs[tfExactDate].Value(),
		ExactTime: m.logs.timeInputs[tfExactTime].Value(),
		StartDate: m.logs.timeInputs[tfStartDate].Value(),
		StartTime: m.logs.timeInputs[tfStartTime].Value(),
		EndDate:   m.logs.timeInputs[tfEndDate].Value(),
		EndTime:   m.logs.timeInputs[tfEndTime].Value(),
		Duration:  m.logs.timeInputs[tfDuration].Value(),
	}
	filter, err := redfish.BuildFilter(filterIn, time.Now())
	if err != nil {
		m.logs.err = err.Error()
		return m.setToast(err.Error(), true)
	}
	limit := parseIntOrDefault(m.logs.limitInput.Value(), 200)
	mode := tuiLogModes[m.logs.mode].value
	specificURL := ""
	if mode != "hgx" && m.logs.svcIdx > 0 && m.logs.svcIdx <= len(m.logs.services) {
		specificURL = m.logs.services[m.logs.svcIdx-1].URL
	}

	m.cancelLogs()
	ctx, cancel := context.WithCancel(context.Background())
	m.logs.cancel = cancel
	m.logs.busy = true
	m.logs.err = ""
	m.logs.progress = "Querying logs…"
	m.logs.status = "Querying " + tuiLogModes[m.logs.mode].label + "…"
	host := svc.Client.Host
	ch := make(chan progressMsg, 16)

	cmd := func() tea.Msg {
		res, err := svc.CollectLogs(ctx, mode, filter, limit, specificURL, func(serviceName string, count int) {
			select {
			case ch <- progressMsg{kind: "logs", text: fmt.Sprintf("Reading %s: %d entries…", serviceName, count)}:
			default:
			}
		})
		close(ch)
		return logsDoneMsg{host: host, result: res, err: err}
	}
	return tea.Batch(cmd, waitProgress(ch))
}

func (m *Model) handleLogsDone(msg logsDoneMsg) tea.Cmd {
	m.logs.busy = false
	m.logs.cancel = nil
	m.logs.progress = ""
	if msg.err != nil {
		m.logs.err = formatErrMsg(msg.err)
		m.logs.status = "Log query failed"
		return m.setToast(m.logs.err, true)
	}
	m.logs.host = msg.host
	m.logs.allRecords = msg.result.Records
	m.logs.readErrors = msg.result.Errors
	m.applyLogClientFilters()
	m.logs.status = fmt.Sprintf("Loaded %d entries (%d shown)", len(m.logs.allRecords), len(m.logs.filtered))
	return nil
}

func (m *Model) applyLogClientFilters() {
	sev := tuiLogSeverities[m.logs.sevIdx]
	q := strings.ToLower(strings.TrimSpace(m.logs.searchInput.Value()))
	out := make([]redfish.LogRecord, 0, len(m.logs.allRecords))
	for _, r := range m.logs.allRecords {
		if sev != "All" && !strings.EqualFold(r.Severity, sev) {
			continue
		}
		if q != "" {
			hay := strings.ToLower(r.Timestamp + " " + r.Severity + " " + r.EntryID + " " + r.Message + " " + r.MessageID + " " + r.Origin + " " + r.Service.DisplayName())
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, r)
	}
	m.logs.filtered = out
	m.logs.selectedIdx = clamp(m.logs.selectedIdx, 0, max(0, len(out)-1))
	m.refreshLogDetail()
}

func (m *Model) refreshLogDetail() {
	if len(m.logs.filtered) == 0 || m.logs.selectedIdx < 0 || m.logs.selectedIdx >= len(m.logs.filtered) {
		m.logs.detailVP.SetContent("No log entry selected.")
		return
	}
	r := m.logs.filtered[m.logs.selectedIdx]
	if m.logs.showRaw {
		raw := r.RawJSON
		if raw == "" && r.Data != nil {
			raw = redfish.RawJSON(r.Data)
		}
		m.logs.detailVP.SetContent(raw)
		m.logs.detailVP.GotoTop()
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s  %s  %s\n", m.styles.healthBadge(r.Severity), m.styles.SectionTitle.Render(r.Timestamp), m.styles.Muted.Render(r.Service.DisplayName()+"/"+r.EntryID))
	if r.URL != "" {
		b.WriteString(m.styles.Muted.Render(r.URL) + "\n")
	}
	b.WriteString("\n" + m.styles.Label.Render("Message: ") + "\n" + r.Message + "\n")
	if r.MessageID != "" {
		b.WriteString("\n" + m.styles.Label.Render("Message ID: ") + r.MessageID + "\n")
	}
	if r.Origin != "" {
		b.WriteString(m.styles.Label.Render("Origin: ") + r.Origin + "\n")
	}
	if r.Resolution != "" {
		b.WriteString(m.styles.Label.Render("Resolution: ") + r.Resolution + "\n")
	}
	if len(m.logs.readErrors) > 0 {
		b.WriteString("\n" + m.styles.BadgeWarn.Render("Read warnings:") + "\n")
		for _, e := range m.logs.readErrors {
			b.WriteString("• " + e + "\n")
		}
	}
	m.logs.detailVP.SetContent(b.String())
	m.logs.detailVP.GotoTop()
}

func (m *Model) updateLogs(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()

	if m.logs.timeFilterOpen {
		switch k {
		case "esc", "t":
			m.logs.timeFilterOpen = false
			for i := range m.logs.timeInputs {
				m.logs.timeInputs[i].Blur()
			}
			return nil
		case "tab", "down":
			m.logs.timeInputs[m.logs.timeFilterIdx].Blur()
			m.logs.timeFilterIdx = (m.logs.timeFilterIdx + 1) % tfCount
			m.logs.timeInputs[m.logs.timeFilterIdx].Focus()
			return nil
		case "shift+tab", "up":
			m.logs.timeInputs[m.logs.timeFilterIdx].Blur()
			m.logs.timeFilterIdx = (m.logs.timeFilterIdx - 1 + tfCount) % tfCount
			m.logs.timeInputs[m.logs.timeFilterIdx].Focus()
			return nil
		case "enter":
			m.logs.timeFilterOpen = false
			for i := range m.logs.timeInputs {
				m.logs.timeInputs[i].Blur()
			}
			return m.startLogsQuery()
		default:
			var cmd tea.Cmd
			m.logs.timeInputs[m.logs.timeFilterIdx], cmd = m.logs.timeInputs[m.logs.timeFilterIdx].Update(msg)
			return cmd
		}
	}

	if m.logs.searchFocused {
		switch k {
		case "esc", "enter":
			m.logs.searchFocused = false
			m.logs.searchInput.Blur()
			return nil
		default:
			var cmd tea.Cmd
			m.logs.searchInput, cmd = m.logs.searchInput.Update(msg)
			m.applyLogClientFilters()
			return cmd
		}
	}

	if m.logs.limitFocused {
		switch k {
		case "esc":
			m.logs.limitFocused = false
			m.logs.limitInput.Blur()
			return nil
		case "enter":
			m.logs.limitFocused = false
			m.logs.limitInput.Blur()
			return m.startLogsQuery()
		default:
			var cmd tea.Cmd
			m.logs.limitInput, cmd = m.logs.limitInput.Update(msg)
			return cmd
		}
	}

	switch k {
	case "r":
		return m.startLogsQuery()
	case "x":
		if m.logs.busy {
			m.cancelLogs()
			return m.setToast("Log query canceled", false)
		}
	case "m":
		m.logs.mode = (m.logs.mode + 1) % len(tuiLogModes)
		m.logs.svcIdx = 0
		if m.logs.mode != 1 && len(m.logs.services) == 0 && m.session.IsConnected() {
			return m.startDiscoverLogServices(false)
		}
	case "S":
		if m.logs.mode != 1 && len(m.logs.services) > 0 {
			m.logs.svcIdx = (m.logs.svcIdx + 1) % (len(m.logs.services) + 1)
		}
	case "s":
		m.logs.sevIdx = (m.logs.sevIdx + 1) % len(tuiLogSeverities)
		m.applyLogClientFilters()
	case "/":
		m.logs.searchFocused = true
		m.logs.searchInput.Focus()
	case "l":
		m.logs.limitFocused = true
		m.logs.limitInput.Focus()
	case "t":
		m.logs.timeFilterOpen = true
		m.logs.timeInputs[m.logs.timeFilterIdx].Focus()
	case "c":
		m.logs.searchInput.SetValue("")
		m.logs.sevIdx = 0
		for i := range m.logs.timeInputs {
			m.logs.timeInputs[i].SetValue("")
		}
		m.applyLogClientFilters()
		return m.setToast("Cleared log filters", false)
	case "v":
		m.logs.showRaw = !m.logs.showRaw
		m.refreshLogDetail()
	case "tab":
		m.logs.focusDetail = !m.logs.focusDetail
	case "o":
		if m.logs.selectedIdx >= 0 && m.logs.selectedIdx < len(m.logs.filtered) {
			return m.openInBrowser(m.logs.filtered[m.logs.selectedIdx].URL)
		}
	case "y":
		if m.logs.selectedIdx >= 0 && m.logs.selectedIdx < len(m.logs.filtered) {
			r := m.logs.filtered[m.logs.selectedIdx]
			raw := r.RawJSON
			if raw == "" && r.Data != nil {
				raw = redfish.RawJSON(r.Data)
			}
			osc52Copy(raw)
			return m.setToast("Copied entry JSON via OSC 52", false)
		}
	case "e":
		if len(m.logs.filtered) == 0 {
			return m.setToast("No logs to export", true)
		}
		name := fmt.Sprintf("bmc_logs_%s_%s.txt", export.SafeFileHost(m.logs.host), time.Now().Format("20060102_150405"))
		title := tuiLogModes[m.logs.mode].label
		content := export.FormatLogs(m.logs.host, title, m.logs.filtered, m.logs.readErrors)
		m.openPathPrompt("Export Logs TXT", "Enter output file path (Tab to complete):", name, ".txt", func(path string) tea.Cmd {
			saved, err := writeFileEnsureExt(path, ".txt", []byte(content))
			if err != nil {
				return m.setToast("Export failed: "+err.Error(), true)
			}
			return m.setToast("Exported: "+saved, false)
		})
	case "E":
		if len(m.logs.filtered) == 0 {
			return m.setToast("No logs to export", true)
		}
		name := fmt.Sprintf("bmc_logs_%s_%s.json", export.SafeFileHost(m.logs.host), time.Now().Format("20060102_150405"))
		content := export.FormatLogsJSON(m.logs.filtered)
		m.openPathPrompt("Export Logs JSON", "Enter output file path (Tab to complete):", name, ".json", func(path string) tea.Cmd {
			saved, err := writeFileEnsureExt(path, ".json", []byte(content))
			if err != nil {
				return m.setToast("Export failed: "+err.Error(), true)
			}
			return m.setToast("Exported: "+saved, false)
		})
	case "j", "down":
		if m.logs.focusDetail {
			var cmd tea.Cmd
			m.logs.detailVP, cmd = m.logs.detailVP.Update(msg)
			return cmd
		}
		if len(m.logs.filtered) > 0 {
			m.logs.selectedIdx = clamp(m.logs.selectedIdx+1, 0, len(m.logs.filtered)-1)
			m.refreshLogDetail()
		}
	case "k", "up":
		if m.logs.focusDetail {
			var cmd tea.Cmd
			m.logs.detailVP, cmd = m.logs.detailVP.Update(msg)
			return cmd
		}
		if len(m.logs.filtered) > 0 {
			m.logs.selectedIdx = clamp(m.logs.selectedIdx-1, 0, len(m.logs.filtered)-1)
			m.refreshLogDetail()
		}
	case "pgdown", "pgup", "ctrl+d", "ctrl+u":
		var cmd tea.Cmd
		m.logs.detailVP, cmd = m.logs.detailVP.Update(msg)
		return cmd
	}
	return nil
}

func (m *Model) logsHints() string {
	if m.logs.timeFilterOpen {
		return joinHints(m.styles.hint("Tab/↑↓", "field"), m.styles.hint("Enter", "apply & query"), m.styles.hint("Esc", "close"))
	}
	if m.logs.searchFocused || m.logs.limitFocused {
		return joinHints(m.styles.hint("Enter/Esc", "done"))
	}
	return joinHints(
		m.styles.hint("r", "query"),
		m.styles.hint("m", "mode"),
		m.styles.hint("S", "service"),
		m.styles.hint("s", "severity"),
		m.styles.hint("/", "search"),
		m.styles.hint("l", "limit"),
		m.styles.hint("t", "time"),
		m.styles.hint("c", "clear"),
		m.styles.hint("v", "raw"),
		m.styles.hint("e/E", "export"),
		m.styles.hint("y", "copy"),
	)
}

func (m *Model) viewLogs(w, h int) string {
	svcLabel := "Auto"
	if m.logs.mode == 1 {
		svcLabel = "HGX EventLog"
	} else if m.logs.svcIdx > 0 && m.logs.svcIdx <= len(m.logs.services) {
		svcLabel = m.logs.services[m.logs.svcIdx-1].DisplayName()
	}

	bar := fmt.Sprintf("Mode: %s  Svc: %s  Sev: %s  Limit: %s  Search: %s",
		m.styles.BadgeInfo.Render(tuiLogModes[m.logs.mode].label),
		m.styles.SectionTitle.Render(trunc(svcLabel, 24)),
		m.styles.BadgeWarn.Render(tuiLogSeverities[m.logs.sevIdx]),
		m.logs.limitInput.View(),
		m.logs.searchInput.View(),
	)
	if m.logs.busy {
		bar = m.spinner.View() + " " + m.logs.progress
	}
	barPane := m.styles.renderPane("Log Filters", bar, w, 3, false)

	if m.logs.timeFilterOpen {
		labels := [tfCount]string{"Exact Date", "Exact Time", "Start Date", "Start Time", "End Date", "End Time", "Duration"}
		var tfRows []string
		tfRows = append(tfRows, m.styles.Muted.Render("Filter strictly in local timezone. Exact date/time cannot combine with start/end/duration."))
		tfRows = append(tfRows, "")
		for i := 0; i < tfCount; i++ {
			marker := "  "
			if i == m.logs.timeFilterIdx {
				marker = "▸ "
			}
			line := marker + padRight(labels[i]+":", 13) + m.logs.timeInputs[i].View()
			if i == m.logs.timeFilterIdx {
				line = m.styles.ItemSelected.Render(line)
			}
			tfRows = append(tfRows, line)
		}
		tfPane := m.styles.renderPane("Time Filter (Local TZ)", strings.Join(tfRows, "\n"), w, h-3, true)
		return lipgloss.JoinVertical(lipgloss.Left, barPane, tfPane)
	}

	bodyH := max(6, h-3)
	listH := max(4, bodyH/2)
	detailH := max(4, bodyH-listH)

	var rows []string
	if len(m.logs.filtered) == 0 {
		if m.logs.err != "" {
			rows = append(rows, m.styles.ErrText.Render(wrapText(m.logs.err, w-6)))
		} else {
			rows = append(rows, m.styles.Muted.Render(m.logs.status))
		}
	} else {
		innerListH := max(1, listH-3)
		start, end := listWindow(m.logs.selectedIdx, len(m.logs.filtered), innerListH)
		msgW := max(16, w-44)
		for i := start; i < end; i++ {
			r := m.logs.filtered[i]
			ts := trunc(r.Timestamp, 19)
			sev := m.styles.healthBadge(r.Severity)
			line := fmt.Sprintf("%-19s %s %s", ts, padRight(sev, 8), trunc(r.Message, msgW))
			if i == m.logs.selectedIdx {
				line = m.styles.ItemSelected.Render(padRight("▸ "+line, w-4))
			} else {
				line = "  " + line
			}
			rows = append(rows, line)
		}
	}
	listTitle := fmt.Sprintf("Entries (%d/%d)", len(m.logs.filtered), len(m.logs.allRecords))
	listPane := m.styles.renderPane(listTitle, strings.Join(rows, "\n"), w, listH, !m.logs.focusDetail && m.focusPane == FocusMain)

	m.logs.detailVP.Width = max(16, w-4)
	m.logs.detailVP.Height = max(2, detailH-3)
	detailTitle := "Log Entry Detail"
	if m.logs.showRaw {
		detailTitle += " [Raw JSON]"
	}
	detailPane := m.styles.renderPane(detailTitle, m.logs.detailVP.View(), w, detailH, m.logs.focusDetail && m.focusPane == FocusMain)

	return lipgloss.JoinVertical(lipgloss.Left, barPane, listPane, detailPane)
}
