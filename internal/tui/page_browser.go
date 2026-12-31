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

var browserTabNames = []string{"Properties", "Links", "Raw JSON", "Edit (PATCH)"}

type browserState struct {
	cancel           context.CancelFunc
	busy             bool
	status           string
	err              string
	host             string
	history          []string
	resource         *redfish.Resource
	title            string
	url              string
	httpStatus       string
	allow            string
	props            []redfish.PropertyRow
	links            []browserLink
	clearTarget      string
	tab              int // 0=props, 1=links, 2=raw, 3=edit
	propIdx          int
	linkIdx          int
	pathInput        textinput.Model
	pathFocused      bool
	rawVP            viewport.Model
	rawText          string
	patchTarget      string
	patchETag        string
	allowPatch       bool
	editFields       []redfish.EditableField
	editVals         []redfish.FieldEdit
	editIdx          int
	editInput        textinput.Model
	editInputFocused bool
}

func (m *Model) initBrowser() {
	pi := textinput.New()
	pi.Placeholder = "/redfish/v1/"
	pi.SetValue("/redfish/v1/")
	pi.CharLimit = 512
	pi.Width = 56
	m.br.pathInput = pi

	ei := textinput.New()
	ei.CharLimit = 512
	ei.Width = 44
	m.br.editInput = ei

	m.br.rawVP = newViewport()
	m.br.title = "Redfish Resource"
	m.br.status = "Press g to enter a Redfish path or r to load /redfish/v1/."
}

func (m *Model) cancelBrowser() {
	if m.br.cancel != nil {
		m.br.cancel()
		m.br.cancel = nil
	}
	m.br.busy = false
}

func (m *Model) startBrowserLoad(path string, addHistory, forceRefresh bool) tea.Cmd {
	svc := m.session.CurrentService()
	if svc == nil {
		m.br.err = "Connect to a BMC on 1:Connect first."
		return nil
	}
	path = strings.TrimSpace(path)
	if path == "" {
		path = "/redfish/v1/"
	}
	prevURL := m.br.url
	m.cancelBrowser()
	ctx, cancel := context.WithCancel(context.Background())
	m.br.cancel = cancel
	m.br.busy = true
	m.br.err = ""
	m.br.status = "Loading " + path + "…"
	host := svc.Client.Host

	return func() tea.Msg {
		res, err := svc.Client.Get(ctx, path, forceRefresh, nil)
		if err != nil {
			return browserDoneMsg{host: host, err: err}
		}
		props, links, clearTarget := parseBrowserView(res)
		patchTarget, patchETag, allowPatch := redfish.ResolvePatchTarget(res)
		editFields := redfish.ExtractEditableFields(res.Data)
		raw := res.Text
		if res.Data != nil {
			raw = redfish.RawJSON(res.Data)
		}
		return browserDoneMsg{
			host:        host,
			res:         res,
			props:       props,
			links:       links,
			clearTarget: clearTarget,
			patchTarget: patchTarget,
			patchETag:   patchETag,
			allowPatch:  allowPatch,
			editFields:  editFields,
			raw:         raw,
			prevURL:     prevURL,
			addHistory:  addHistory,
		}
	}
}

func (m *Model) startBrowserBack() tea.Cmd {
	if len(m.br.history) == 0 {
		return m.setToast("No browser history", false)
	}
	prev := m.br.history[len(m.br.history)-1]
	m.br.history = m.br.history[:len(m.br.history)-1]

	svc := m.session.CurrentService()
	if svc == nil {
		m.br.history = append(m.br.history, prev)
		return nil
	}
	m.cancelBrowser()
	ctx, cancel := context.WithCancel(context.Background())
	m.br.cancel = cancel
	m.br.busy = true
	m.br.err = ""
	m.br.status = "Returning to " + prev + "…"
	host := svc.Client.Host

	return func() tea.Msg {
		res, err := svc.Client.Get(ctx, prev, false, nil)
		if err != nil {
			return browserDoneMsg{host: host, prevURL: prev, isBack: true, err: err}
		}
		props, links, clearTarget := parseBrowserView(res)
		patchTarget, patchETag, allowPatch := redfish.ResolvePatchTarget(res)
		editFields := redfish.ExtractEditableFields(res.Data)
		raw := res.Text
		if res.Data != nil {
			raw = redfish.RawJSON(res.Data)
		}
		return browserDoneMsg{
			host:        host,
			res:         res,
			props:       props,
			links:       links,
			clearTarget: clearTarget,
			patchTarget: patchTarget,
			patchETag:   patchETag,
			allowPatch:  allowPatch,
			editFields:  editFields,
			raw:         raw,
			isBack:      true,
		}
	}
}

func (m *Model) handleBrowserDone(msg browserDoneMsg) tea.Cmd {
	m.br.busy = false
	m.br.cancel = nil
	if msg.err != nil {
		if msg.isBack && msg.prevURL != "" {
			m.br.history = append(m.br.history, msg.prevURL)
		}
		m.br.err = formatErrMsg(msg.err)
		m.br.status = "Request failed"
		return m.setToast(m.br.err, true)
	}
	if msg.addHistory && msg.prevURL != "" && msg.prevURL != msg.res.URL {
		m.br.history = append(m.br.history, msg.prevURL)
	}
	m.br.host = msg.host
	m.br.resource = msg.res
	m.br.url = msg.res.URL
	m.br.title = redfish.ResourceName(msg.res.Data, msg.res.URL)
	m.br.httpStatus = fmt.Sprintf("HTTP %d", msg.res.StatusCode)
	m.br.allow = msg.res.Header("Allow")
	m.br.props = msg.props
	m.br.links = msg.links
	m.br.clearTarget = msg.clearTarget
	m.br.patchTarget = msg.patchTarget
	m.br.patchETag = msg.patchETag
	m.br.allowPatch = msg.allowPatch
	m.br.editFields = msg.editFields
	m.br.editVals = make([]redfish.FieldEdit, len(msg.editFields))
	for i, f := range msg.editFields {
		m.br.editVals[i] = redfish.FieldEdit{BoolVal: f.OrigBool, TextVal: f.OrigText}
	}
	m.br.editIdx = clamp(m.br.editIdx, 0, max(0, len(msg.editFields)-1))
	m.br.editInputFocused = false
	m.br.editInput.Blur()
	m.br.propIdx = 0
	m.br.linkIdx = 0
	m.br.rawText = msg.raw
	m.br.rawVP.SetContent(msg.raw)
	m.br.rawVP.GotoTop()
	m.br.pathInput.SetValue(msg.res.URL)
	m.br.status = fmt.Sprintf("%s: %d props, %d links", m.br.title, len(msg.props), len(msg.links))
	return nil
}

func (m *Model) preparePatchSave() tea.Cmd {
	if !m.br.allowPatch || m.br.patchTarget == "" {
		return m.setToast("Resource does not advertise PATCH or SettingsObject", true)
	}
	payload, changed, err := redfish.BuildPatchPayload(m.br.editFields, m.br.editVals)
	if err != nil {
		m.br.err = err.Error()
		return m.setToast(err.Error(), true)
	}
	if changed == 0 {
		return m.setToast("No fields modified", false)
	}
	svc := m.session.CurrentService()
	if svc == nil {
		return nil
	}
	target := m.br.patchTarget
	etag := m.br.patchETag
	msg := fmt.Sprintf("Send PATCH with %d changed field(s)?\n\n%s", changed, trunc(string(payload), 260))
	m.openConfirm("Confirm Redfish PATCH", msg, target, "Send PATCH", true, func() tea.Cmd {
		m.br.busy = true
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			res, err := svc.Client.Patch(ctx, target, payload, etag)
			if err != nil {
				return actionDoneMsg{page: PageBrowser, err: err}
			}
			extra := ""
			if res != nil {
				if em := redfish.ExtendedInfoMessage(res.Data); em != "" {
					extra = " · " + em
				}
			}
			return actionDoneMsg{page: PageBrowser, message: fmt.Sprintf("PATCH succeeded (%d fields)%s — press r to sync", changed, extra)}
		}
	})
	return nil
}

func (m *Model) confirmClearLog() tea.Cmd {
	if m.br.clearTarget == "" || m.br.resource == nil {
		return m.setToast("No LogService.ClearLog action on this resource", true)
	}
	svc := m.session.CurrentService()
	if svc == nil {
		return nil
	}
	res := m.br.resource
	target := m.br.clearTarget
	m.openConfirm("Confirm ClearLog", "This will permanently clear all entries in this BMC log service.", target, "Clear Log", true, func() tea.Cmd {
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := svc.Client.ClearLog(ctx, res)
			return actionDoneMsg{page: PageBrowser, message: "LogService.ClearLog completed — press r to sync", err: err}
		}
	})
	return nil
}

func (m *Model) updateBrowser(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()

	if m.br.pathFocused {
		switch k {
		case "esc":
			m.br.pathFocused = false
			m.br.pathInput.Blur()
			return nil
		case "enter":
			m.br.pathFocused = false
			m.br.pathInput.Blur()
			return m.startBrowserLoad(m.br.pathInput.Value(), true, false)
		default:
			var cmd tea.Cmd
			m.br.pathInput, cmd = m.br.pathInput.Update(msg)
			return cmd
		}
	}

	if m.br.tab == 3 && m.br.editInputFocused {
		switch k {
		case "esc":
			m.br.editInputFocused = false
			m.br.editInput.Blur()
			return nil
		case "enter":
			if m.br.editIdx >= 0 && m.br.editIdx < len(m.br.editVals) {
				m.br.editVals[m.br.editIdx].TextVal = m.br.editInput.Value()
			}
			m.br.editInputFocused = false
			m.br.editInput.Blur()
			return nil
		case "ctrl+s":
			if m.br.editIdx >= 0 && m.br.editIdx < len(m.br.editVals) {
				m.br.editVals[m.br.editIdx].TextVal = m.br.editInput.Value()
			}
			m.br.editInputFocused = false
			m.br.editInput.Blur()
			return m.preparePatchSave()
		default:
			var cmd tea.Cmd
			m.br.editInput, cmd = m.br.editInput.Update(msg)
			return cmd
		}
	}

	switch k {
	case "tab":
		m.br.tab = (m.br.tab + 1) % len(browserTabNames)
	case "shift+tab":
		m.br.tab = (m.br.tab + len(browserTabNames) - 1) % len(browserTabNames)
	case "g", "u":
		m.br.pathFocused = true
		m.br.pathInput.Focus()
		m.br.pathInput.CursorEnd()
	case "r":
		target := m.br.url
		if target == "" {
			target = m.br.pathInput.Value()
		}
		return m.startBrowserLoad(target, false, true)
	case "backspace", "h":
		return m.startBrowserBack()
	case "i":
		if m.br.tab == 3 {
			m.br.tab = 0
		} else {
			m.br.tab = 3
		}
	case "C":
		return m.confirmClearLog()
	case "ctrl+s":
		if m.br.tab == 3 {
			return m.preparePatchSave()
		}
	case "y":
		if m.br.rawText == "" {
			return m.setToast("No JSON to copy", true)
		}
		osc52Copy(m.br.rawText)
		return m.setToast("Copied raw JSON via OSC 52", false)
	case "e":
		if m.br.resource == nil {
			return m.setToast("Nothing to export", true)
		}
		name := fmt.Sprintf("bmc_res_%s_%s.txt", export.SafeFileHost(m.br.host), time.Now().Format("20060102_150405"))
		var b strings.Builder
		fmt.Fprintf(&b, "Host: %s\nURL: %s\nStatus: %s\n\n", m.br.host, m.br.url, m.br.httpStatus)
		for _, p := range m.br.props {
			fmt.Fprintf(&b, "%s: %s\n", p.Name, p.Value)
		}
		content := b.String()
		m.openPathPrompt("Export Resource TXT", "Enter output file path (Tab to complete):", name, ".txt", func(path string) tea.Cmd {
			saved, err := writeFileEnsureExt(path, ".txt", []byte(content))
			if err != nil {
				return m.setToast("Export failed: "+err.Error(), true)
			}
			return m.setToast("Exported: "+saved, false)
		})
	case "E":
		if m.br.rawText == "" {
			return m.setToast("Nothing to export", true)
		}
		name := fmt.Sprintf("bmc_res_%s_%s.json", export.SafeFileHost(m.br.host), time.Now().Format("20060102_150405"))
		raw := m.br.rawText
		m.openPathPrompt("Export Resource JSON", "Enter output file path (Tab to complete):", name, ".json", func(path string) tea.Cmd {
			saved, err := writeFileEnsureExt(path, ".json", []byte(raw))
			if err != nil {
				return m.setToast("Export failed: "+err.Error(), true)
			}
			return m.setToast("Exported: "+saved, false)
		})
	case "j", "down":
		switch m.br.tab {
		case 0:
			if len(m.br.props) > 0 {
				m.br.propIdx = clamp(m.br.propIdx+1, 0, len(m.br.props)-1)
			}
		case 1:
			if len(m.br.links) > 0 {
				m.br.linkIdx = clamp(m.br.linkIdx+1, 0, len(m.br.links)-1)
			}
		case 2:
			var cmd tea.Cmd
			m.br.rawVP, cmd = m.br.rawVP.Update(msg)
			return cmd
		case 3:
			if len(m.br.editFields) > 0 {
				m.br.editIdx = clamp(m.br.editIdx+1, 0, len(m.br.editFields)-1)
			}
		}
	case "k", "up":
		switch m.br.tab {
		case 0:
			if len(m.br.props) > 0 {
				m.br.propIdx = clamp(m.br.propIdx-1, 0, len(m.br.props)-1)
			}
		case 1:
			if len(m.br.links) > 0 {
				m.br.linkIdx = clamp(m.br.linkIdx-1, 0, len(m.br.links)-1)
			}
		case 2:
			var cmd tea.Cmd
			m.br.rawVP, cmd = m.br.rawVP.Update(msg)
			return cmd
		case 3:
			if len(m.br.editFields) > 0 {
				m.br.editIdx = clamp(m.br.editIdx-1, 0, len(m.br.editFields)-1)
			}
		}
	case "pgdown", "pgup", "ctrl+d", "ctrl+u":
		if m.br.tab == 2 {
			var cmd tea.Cmd
			m.br.rawVP, cmd = m.br.rawVP.Update(msg)
			return cmd
		}
	case "enter", " ":
		if m.br.tab == 1 && m.br.linkIdx >= 0 && m.br.linkIdx < len(m.br.links) {
			return m.startBrowserLoad(m.br.links[m.br.linkIdx].url, true, false)
		}
		if m.br.tab == 3 && m.br.editIdx >= 0 && m.br.editIdx < len(m.br.editFields) {
			f := m.br.editFields[m.br.editIdx]
			if f.ReadOnly {
				return m.setToast(f.Key+" is read-only", false)
			}
			switch f.Kind {
			case "bool":
				m.br.editVals[m.br.editIdx].BoolVal = !m.br.editVals[m.br.editIdx].BoolVal
			case "enum":
				if len(f.Allowable) > 0 {
					cur := m.br.editVals[m.br.editIdx].TextVal
					next := f.Allowable[0]
					for idx, av := range f.Allowable {
						if av == cur {
							next = f.Allowable[(idx+1)%len(f.Allowable)]
							break
						}
					}
					m.br.editVals[m.br.editIdx].TextVal = next
				}
			default:
				m.br.editInput.SetValue(m.br.editVals[m.br.editIdx].TextVal)
				m.br.editInput.CursorEnd()
				m.br.editInput.Focus()
				m.br.editInputFocused = true
			}
		}
	}
	return nil
}

func (m *Model) browserHints() string {
	if m.br.pathFocused {
		return joinHints(m.styles.hint("Enter", "open URL"), m.styles.hint("Esc", "cancel"))
	}
	if m.br.tab == 3 && m.br.editInputFocused {
		return joinHints(m.styles.hint("Enter", "keep"), m.styles.hint("Ctrl+S", "save PATCH"), m.styles.hint("Esc", "cancel"))
	}
	hints := []string{
		m.styles.hint("Tab", "view tab"),
		m.styles.hint("g", "URL"),
		m.styles.hint("h/Bksp", "back"),
		m.styles.hint("r", "sync"),
		m.styles.hint("i", "edit PATCH"),
		m.styles.hint("y", "copy"),
		m.styles.hint("e/E", "export"),
	}
	if m.br.tab == 3 {
		hints = append(hints, m.styles.hint("Enter/Space", "modify"), m.styles.hint("Ctrl+S", "PATCH"))
	}
	if m.br.clearTarget != "" {
		hints = append(hints, m.styles.hint("C", "ClearLog"))
	}
	return joinHints(hints...)
}

func (m *Model) viewBrowser(w, h int) string {
	m.br.pathInput.Width = max(20, w-30)
	meta := m.br.httpStatus
	if m.br.allowPatch {
		meta += " · PATCH"
	}
	if m.br.clearTarget != "" {
		meta += " · ClearLog"
	}
	urlLine := fmt.Sprintf("URL: %s  %s", m.br.pathInput.View(), m.styles.BadgeInfo.Render(meta))
	if m.br.busy {
		urlLine = m.spinner.View() + " " + m.br.status
	}
	urlPane := m.styles.renderPane("Resource Browser", urlLine, w, 3, m.br.pathFocused)

	var tabs []string
	for i, name := range browserTabNames {
		if i == 1 {
			name = fmt.Sprintf("Links (%d)", len(m.br.links))
		} else if i == 0 {
			name = fmt.Sprintf("Properties (%d)", len(m.br.props))
		}
		if i == m.br.tab {
			tabs = append(tabs, m.styles.TabActive.Render(name))
		} else {
			tabs = append(tabs, m.styles.TabInactive.Render(name))
		}
	}
	tabLine := strings.Join(tabs, " ")
	bodyH := max(5, h-4)

	var body string
	switch m.br.tab {
	case 0: // Properties
		if len(m.br.props) == 0 {
			if m.br.err != "" {
				body = m.styles.ErrText.Render(wrapText(m.br.err, w-6))
			} else {
				body = m.styles.Muted.Render(m.br.status)
			}
		} else {
			start, end := listWindow(m.br.propIdx, len(m.br.props), max(1, bodyH-3))
			var lines []string
			keyW := clamp(w/3, 20, 38)
			valW := max(16, w-keyW-8)
			for i := start; i < end; i++ {
				p := m.br.props[i]
				line := fmt.Sprintf("%s  %s", padRight(trunc(p.Name, keyW), keyW), trunc(p.Value, valW))
				if i == m.br.propIdx {
					lines = append(lines, m.styles.ItemSelected.Render(padRight("▸ "+line, w-4)))
				} else {
					lines = append(lines, "  "+line)
				}
			}
			body = strings.Join(lines, "\n")
		}
	case 1: // Links
		if len(m.br.links) == 0 {
			body = m.styles.Muted.Render("No navigable links on this resource.")
		} else {
			start, end := listWindow(m.br.linkIdx, len(m.br.links), max(1, bodyH-3))
			var lines []string
			for i := start; i < end; i++ {
				lk := m.br.links[i]
				line := fmt.Sprintf("%-26s %s", trunc(lk.name, 26), m.styles.Muted.Render(trunc(lk.url, max(12, w-34))))
				if i == m.br.linkIdx {
					lines = append(lines, m.styles.ItemSelected.Render(padRight("▸ "+line, w-4)))
				} else {
					lines = append(lines, "  "+line)
				}
			}
			body = strings.Join(lines, "\n")
		}
	case 2: // Raw JSON
		m.br.rawVP.Width = max(16, w-4)
		m.br.rawVP.Height = max(2, bodyH-3)
		body = m.br.rawVP.View()
	case 3: // Edit (PATCH)
		var lines []string
		patchInfo := "PATCH target: " + emptyDash(m.br.patchTarget)
		if !m.br.allowPatch {
			patchInfo = m.styles.BadgeWarn.Render("Read-only resource (no Allow: PATCH or @Redfish.Settings.SettingsObject)")
		} else {
			patchInfo = m.styles.BadgeOK.Render(patchInfo)
		}
		lines = append(lines, patchInfo)
		if len(m.br.editFields) == 0 {
			lines = append(lines, m.styles.Muted.Render("No editable fields extracted."))
		} else {
			listH := max(1, bodyH-5)
			start, end := listWindow(m.br.editIdx, len(m.br.editFields), listH)
			keyW := clamp(w/3, 22, 38)
			for i := start; i < end; i++ {
				f := m.br.editFields[i]
				val := m.br.editVals[i].TextVal
				if f.Kind == "bool" {
					val = fmt.Sprintf("%v", m.br.editVals[i].BoolVal)
				}
				if i == m.br.editIdx && m.br.editInputFocused {
					m.br.editInput.Width = max(16, w-keyW-14)
					val = m.br.editInput.View()
				}
				tag := ""
				if f.ReadOnly {
					tag = " [RO]"
				} else if f.Kind == "enum" {
					tag = " [enum]"
				} else if f.Kind == "bool" {
					tag = " [bool]"
				}
				line := fmt.Sprintf("%s  %s%s", padRight(trunc(f.Key, keyW), keyW), trunc(val, max(12, w-keyW-18)), m.styles.Muted.Render(tag))
				if f.ReadOnly {
					line = m.styles.Muted.Render(line)
				}
				if i == m.br.editIdx {
					lines = append(lines, m.styles.ItemSelected.Render(padRight("▸ "+line, w-4)))
				} else {
					lines = append(lines, "  "+line)
				}
			}
		}
		body = strings.Join(lines, "\n")
	}

	contentPane := m.styles.renderPane(m.br.title, body, w, bodyH, !m.br.pathFocused && m.focusPane == FocusMain)
	return lipgloss.JoinVertical(lipgloss.Left, urlPane, tabLine, contentPane)
}
