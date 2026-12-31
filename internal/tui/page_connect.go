package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/config"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
)

const (
	cfHost = iota
	cfUser
	cfPass
	cfScheme
	cfPort
	cfAuth
	cfTimeout
	cfRetries
	cfWorkers
	cfCred
	cfCA
	cfInsecure
	cfProxy
	cfConnectBtn
	cfCount
)

type connectState struct {
	fields       [cfCount]textinput.Model
	focus        int
	editing      bool
	revealPass   bool
	scheme       string
	authMode     string
	insecure     bool
	useProxy     bool
	cancel       context.CancelFunc
	busy         bool
	status       string
	progress     string
	err          string
	resultIdx    int
	resultFocus  bool
}

func (m *Model) initConnect(s config.ConnectionSettings) {
	makeInput := func(ph, val string, limit int) textinput.Model {
		ti := textinput.New()
		ti.Placeholder = ph
		ti.CharLimit = limit
		ti.SetValue(val)
		ti.Width = 34
		return ti
	}
	m.conn.fields[cfHost] = makeInput("10.0.0.1, bmc-01, 10.0.0.1-10, CIDR", "", 512)
	m.conn.fields[cfUser] = makeInput("admin", s.UserName, 128)
	pass := makeInput("password (never saved to disk)", "", 256)
	pass.EchoMode = textinput.EchoPassword
	pass.EchoCharacter = '•'
	m.conn.fields[cfPass] = pass
	m.conn.fields[cfPort] = makeInput("443", strconv.Itoa(s.Port), 6)
	m.conn.fields[cfTimeout] = makeInput("15", strconv.FormatFloat(s.TimeoutSeconds, 'f', -1, 64), 10)
	m.conn.fields[cfRetries] = makeInput("2", strconv.Itoa(s.Retries), 4)
	m.conn.fields[cfWorkers] = makeInput("6", strconv.Itoa(s.Workers), 4)
	m.conn.fields[cfCred] = makeInput("optional CSV/TSV/space file (Tab complete)", "", 512)
	m.conn.fields[cfCA] = makeInput("optional CA PEM bundle path", s.CAFilePath, 512)

	m.conn.scheme = s.Scheme
	m.conn.authMode = s.AuthMode
	m.conn.insecure = s.Insecure
	m.conn.useProxy = s.UseProxy
	m.conn.status = "Enter target IP/hostname/range/CIDR or credential file, then press Ctrl+S or Enter on Connect."
}

func (m *Model) cancelConnect() {
	if m.conn.cancel != nil {
		m.conn.cancel()
		m.conn.cancel = nil
	}
	m.conn.busy = false
}

func (m *Model) buildSettings() config.ConnectionSettings {
	port := parseIntOrDefault(m.conn.fields[cfPort].Value(), 443)
	timeoutSec := parseFloatOrDefault(m.conn.fields[cfTimeout].Value(), 15)
	retries := parseIntOrDefault(m.conn.fields[cfRetries].Value(), 2)
	workers := parseIntOrDefault(m.conn.fields[cfWorkers].Value(), 6)
	return config.ConnectionSettings{
		Scheme:         m.conn.scheme,
		Port:           port,
		TimeoutSeconds: timeoutSec,
		Retries:        retries,
		Workers:        workers,
		Insecure:       m.conn.insecure,
		UseProxy:       m.conn.useProxy,
		CAFilePath:     expandPath(m.conn.fields[cfCA].Value()),
		UserName:       strings.TrimSpace(m.conn.fields[cfUser].Value()),
		AuthMode:       m.conn.authMode,
		Password:       m.conn.fields[cfPass].Value(),
	}.Normalize()
}

func (m *Model) startConnect() tea.Cmd {
	m.cancelConnect()
	m.conn.editing = false
	m.blurConnectInputs()

	settings := m.buildSettings()
	hostInput := strings.TrimSpace(m.conn.fields[cfHost].Value())
	credPath := expandPath(m.conn.fields[cfCred].Value())
	if hostInput == "" && credPath == "" {
		m.conn.err = "Specify at least one host/range/CIDR or credential file."
		return m.setToast(m.conn.err, true)
	}
	_ = config.Save(settings)

	ctx, cancel := context.WithCancel(context.Background())
	m.conn.cancel = cancel
	m.conn.busy = true
	m.conn.err = ""
	m.conn.progress = "Connecting…"
	m.conn.status = "Connecting to BMC targets…"

	ch := make(chan progressMsg, 16)
	session := m.session
	cmd := func() tea.Msg {
		hosts, err := session.ConnectAll(ctx, settings, hostInput, credPath, func(p redfish.ConnectionProgress) {
			select {
			case ch <- progressMsg{kind: "connect", text: fmt.Sprintf("Connecting %d/%d (%s)…", p.Completed, p.Total, p.Host)}:
			default:
			}
		})
		close(ch)
		return connectDoneMsg{hosts: hosts, err: err}
	}
	return tea.Batch(cmd, waitProgress(ch))
}

func (m *Model) handleConnectDone(msg connectDoneMsg) tea.Cmd {
	m.conn.busy = false
	m.conn.cancel = nil
	m.conn.progress = ""
	if msg.err != nil {
		m.conn.err = formatErrMsg(msg.err)
		m.conn.status = "Connection failed"
		return m.setToast(m.conn.err, true)
	}
	online := 0
	for _, h := range msg.hosts {
		if h.IsOnline {
			online++
		}
	}
	m.conn.resultIdx = clamp(m.session.SelectedIndex(), 0, max(0, len(msg.hosts)-1))
	m.sidebarIdx = m.conn.resultIdx
	m.syncBOMHosts()
	m.conn.err = ""
	m.conn.status = fmt.Sprintf("Connected %d/%d hosts.", online, len(msg.hosts))
	if online == 0 && len(msg.hosts) > 0 {
		m.conn.err = msg.hosts[0].Error
		return m.setToast(fmt.Sprintf("0/%d connected: %s", len(msg.hosts), trunc(msg.hosts[0].Error, 60)), true)
	}
	return m.setToast(m.conn.status, false)
}

func isConnectTextField(idx int) bool {
	switch idx {
	case cfHost, cfUser, cfPass, cfPort, cfTimeout, cfRetries, cfWorkers, cfCred, cfCA:
		return true
	}
	return false
}

func (m *Model) blurConnectInputs() {
	for i := range m.conn.fields {
		m.conn.fields[i].Blur()
	}
}

func (m *Model) updateConnect(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()

	// Active text editing inside a connect field
	if m.conn.editing {
		switch k {
		case "esc":
			m.conn.editing = false
			m.blurConnectInputs()
			return nil
		case "tab":
			if m.conn.focus == cfCred || m.conn.focus == cfCA {
				comp := completePath(m.conn.fields[m.conn.focus].Value())
				m.conn.fields[m.conn.focus].SetValue(comp)
				m.conn.fields[m.conn.focus].CursorEnd()
				return nil
			}
			m.conn.editing = false
			m.blurConnectInputs()
			m.conn.focus = (m.conn.focus + 1) % cfCount
			if isConnectTextField(m.conn.focus) {
				m.conn.editing = true
				m.conn.fields[m.conn.focus].Focus()
			}
			return nil
		case "ctrl+s":
			return m.startConnect()
		case "enter":
			m.conn.editing = false
			m.blurConnectInputs()
			if m.conn.focus == cfHost || m.conn.focus == cfPass {
				return m.startConnect()
			}
			return nil
		case "ctrl+r":
			if m.conn.focus == cfPass {
				m.conn.revealPass = !m.conn.revealPass
				if m.conn.revealPass {
					m.conn.fields[cfPass].EchoMode = textinput.EchoNormal
				} else {
					m.conn.fields[cfPass].EchoMode = textinput.EchoPassword
				}
			}
			return nil
		default:
			var cmd tea.Cmd
			m.conn.fields[m.conn.focus], cmd = m.conn.fields[m.conn.focus].Update(msg)
			return cmd
		}
	}

	// Switch between form pane and results pane
	if k == "tab" {
		m.conn.resultFocus = !m.conn.resultFocus
		return nil
	}

	// Global actions on Connect page
	switch k {
	case "ctrl+s":
		return m.startConnect()
	case "x":
		if m.conn.busy {
			m.cancelConnect()
			m.conn.status = "Connection canceled"
			return m.setToast("Connection canceled", false)
		}
		return nil
	case "d":
		m.stopKVM()
		m.session.DisconnectAll()
		m.ov.host = ""
		m.ov.root = nil
		m.ov.owners = nil
		m.logs.host = ""
		m.cmp.host = ""
		m.br.host = ""
		m.conn.status = "Disconnected all hosts."
		return m.setToast("Disconnected all hosts", false)
	case "ctrl+r":
		m.conn.revealPass = !m.conn.revealPass
		if m.conn.revealPass {
			m.conn.fields[cfPass].EchoMode = textinput.EchoNormal
		} else {
			m.conn.fields[cfPass].EchoMode = textinput.EchoPassword
		}
		return nil
	case "I":
		if m.showTLSRetryOption() {
			m.conn.insecure = true
			return m.startConnect()
		}
		return nil
	}

	// Results pane navigation
	if m.conn.resultFocus {
		hosts := m.session.Hosts()
		switch k {
		case "j", "down":
			if len(hosts) > 0 {
				m.conn.resultIdx = clamp(m.conn.resultIdx+1, 0, len(hosts)-1)
			}
		case "k", "up":
			if len(hosts) > 0 {
				m.conn.resultIdx = clamp(m.conn.resultIdx-1, 0, len(hosts)-1)
			}
		case "enter":
			if len(hosts) > 0 {
				cmd := m.selectHost(m.conn.resultIdx)
				if hosts[m.conn.resultIdx].IsOnline {
					return tea.Batch(cmd, m.switchPage(PageOverview))
				}
				return cmd
			}
		}
		return nil
	}

	// Form navigation
	switch k {
	case "j", "down":
		m.conn.focus = (m.conn.focus + 1) % cfCount
	case "k", "up":
		m.conn.focus = (m.conn.focus - 1 + cfCount) % cfCount
	case "enter", " ", "e":
		switch m.conn.focus {
		case cfScheme:
			if m.conn.scheme == "https" {
				m.conn.scheme = "http"
				if m.conn.fields[cfPort].Value() == "443" {
					m.conn.fields[cfPort].SetValue("80")
				}
			} else {
				m.conn.scheme = "https"
				if m.conn.fields[cfPort].Value() == "80" {
					m.conn.fields[cfPort].SetValue("443")
				}
			}
		case cfAuth:
			switch m.conn.authMode {
			case config.AuthBasic:
				m.conn.authMode = config.AuthSession
			case config.AuthSession:
				m.conn.authMode = config.AuthAuto
			default:
				m.conn.authMode = config.AuthBasic
			}
		case cfInsecure:
			m.conn.insecure = !m.conn.insecure
		case cfProxy:
			m.conn.useProxy = !m.conn.useProxy
		case cfConnectBtn:
			return m.startConnect()
		default:
			if isConnectTextField(m.conn.focus) {
				m.conn.editing = true
				m.conn.fields[m.conn.focus].Focus()
			}
		}
	}
	return nil
}

func (m *Model) showTLSRetryOption() bool {
	if m.conn.insecure {
		return false
	}
	if isTLSError(m.conn.err) {
		return true
	}
	for _, h := range m.session.Hosts() {
		if !h.IsOnline && isTLSError(h.Error) {
			return true
		}
	}
	return false
}

func (m *Model) connectHints() string {
	if m.conn.editing {
		return joinHints(m.styles.hint("Enter/Esc", "stop edit"), m.styles.hint("Tab", "next / complete path"), m.styles.hint("Ctrl+R", "reveal pass"), m.styles.hint("Ctrl+S", "connect"))
	}
	hints := []string{
		m.styles.hint("j/k", "move"),
		m.styles.hint("Enter/Space", "edit/toggle"),
		m.styles.hint("Tab", "results"),
		m.styles.hint("Ctrl+S", "connect"),
		m.styles.hint("d", "disconnect"),
		m.styles.hint("Ctrl+R", "reveal pass"),
	}
	if m.conn.busy {
		hints = append(hints, m.styles.hint("x", "cancel"))
	}
	if m.showTLSRetryOption() {
		hints = append(hints, m.styles.hint("I", "allow self-signed & retry"))
	}
	return joinHints(hints...)
}

func (m *Model) viewConnect(w, h int) string {
	leftW := w
	rightW := 0
	if w >= 86 {
		leftW = clamp(w*58/100, 48, 72)
		rightW = w - leftW
	}

	inputW := max(18, leftW-22)
	for i := range m.conn.fields {
		m.conn.fields[i].Width = inputW
	}

	renderRow := func(idx int, label, val string) string {
		marker := "  "
		if !m.conn.resultFocus && m.conn.focus == idx {
			marker = "▸ "
		}
		line := marker + padRight(label, 14) + val
		if !m.conn.resultFocus && m.conn.focus == idx {
			return m.styles.ItemSelected.Render(line)
		}
		return line
	}

	var rows []string
	rows = append(rows, renderRow(cfHost, "Hosts:", m.conn.fields[cfHost].View()))
	rows = append(rows, renderRow(cfUser, "Username:", m.conn.fields[cfUser].View()))
	passTag := ""
	if m.conn.revealPass {
		passTag = " (shown)"
	}
	rows = append(rows, renderRow(cfPass, "Password:", m.conn.fields[cfPass].View()+m.styles.Muted.Render(passTag)))
	rows = append(rows, renderRow(cfScheme, "Scheme:", m.styles.BadgeInfo.Render(strings.ToUpper(m.conn.scheme))+"  (Space to toggle)"))
	rows = append(rows, renderRow(cfPort, "Port:", m.conn.fields[cfPort].View()))
	rows = append(rows, renderRow(cfAuth, "Auth Mode:", m.styles.BadgeInfo.Render(strings.ToUpper(m.conn.authMode))+"  (basic/session/auto)"))
	rows = append(rows, renderRow(cfTimeout, "Timeout (s):", m.conn.fields[cfTimeout].View()))
	rows = append(rows, renderRow(cfRetries, "Retries:", m.conn.fields[cfRetries].View()))
	rows = append(rows, renderRow(cfWorkers, "Workers:", m.conn.fields[cfWorkers].View()))
	rows = append(rows, renderRow(cfCred, "Cred File:", m.conn.fields[cfCred].View()))
	rows = append(rows, renderRow(cfCA, "CA PEM:", m.conn.fields[cfCA].View()))
	rows = append(rows, renderRow(cfInsecure, "Self-Signed:", renderCheckbox(m.conn.insecure)+" Allow insecure TLS"))
	rows = append(rows, renderRow(cfProxy, "Use Proxy:", renderCheckbox(m.conn.useProxy)+" Use env HTTP(S)_PROXY"))
	rows = append(rows, "")

	btnLabel := " Connect All (Ctrl+S) "
	if m.conn.busy {
		btnLabel = " " + m.spinner.View() + " Connecting… (x cancel) "
	}
	if !m.conn.resultFocus && m.conn.focus == cfConnectBtn {
		rows = append(rows, "  "+m.styles.ButtonActive.Render(btnLabel))
	} else {
		rows = append(rows, "  "+m.styles.Button.Render(btnLabel))
	}

	if m.conn.progress != "" {
		rows = append(rows, "", m.styles.BadgeInfo.Render(m.conn.progress))
	} else if m.conn.status != "" {
		rows = append(rows, "", m.styles.Muted.Render(wrapText(m.conn.status, leftW-6)))
	}
	if m.conn.err != "" {
		rows = append(rows, m.styles.ErrText.Render(wrapText("Error: "+m.conn.err, leftW-6)))
		if m.showTLSRetryOption() {
			rows = append(rows, m.styles.BadgeWarn.Render("Tip: Press I to allow self-signed TLS and retry."))
		}
	}

	leftPane := m.styles.renderPane("BMC Connection Settings", strings.Join(rows, "\n"), leftW, h, !m.conn.resultFocus && m.focusPane == FocusMain)
	if rightW == 0 {
		return leftPane
	}

	hosts := m.session.Hosts()
	var rLines []string
	if len(hosts) == 0 {
		rLines = append(rLines, m.styles.Muted.Render("No connection attempts yet."))
		rLines = append(rLines, "")
		rLines = append(rLines, m.styles.Muted.Render("Supported inputs:"))
		rLines = append(rLines, m.styles.Muted.Render("• Single IP: 10.0.0.10"))
		rLines = append(rLines, m.styles.Muted.Render("• Hostname: bmc-node-01.lab"))
		rLines = append(rLines, m.styles.Muted.Render("• Range: 10.0.0.1-10.0.0.12"))
		rLines = append(rLines, m.styles.Muted.Render("• CIDR: 10.0.0.0/28"))
		rLines = append(rLines, m.styles.Muted.Render("• Cred file: CSV / TSV / space"))
	} else {
		listH := max(1, h-8)
		start, end := listWindow(m.conn.resultIdx, len(hosts), listH)
		for i := start; i < end; i++ {
			hs := hosts[i]
			badge := m.styles.BadgeErr.Render("[FAIL]")
			if hs.IsOnline {
				badge = m.styles.BadgeOK.Render("[ON]  ")
			}
			row := fmt.Sprintf("%s %s", badge, trunc(hs.Host, rightW-12))
			if i == m.conn.resultIdx {
				row = m.styles.ItemSelected.Render(padRight(row, rightW-4))
			}
			rLines = append(rLines, row)
		}
		if m.conn.resultIdx >= 0 && m.conn.resultIdx < len(hosts) {
			sel := hosts[m.conn.resultIdx]
			rLines = append(rLines, "")
			rLines = append(rLines, m.styles.Muted.Render(strings.Repeat("─", max(4, rightW-6))))
			rLines = append(rLines, m.styles.Label.Render("Selected: ")+sel.Host)
			rLines = append(rLines, m.styles.Label.Render("User: ")+sel.UserName)
			if sel.IsOnline {
				rLines = append(rLines, m.styles.BadgeOK.Render("Status: Connected (Enter -> Overview)"))
			} else {
				rLines = append(rLines, m.styles.ErrText.Render(wrapText("Error: "+sel.Error, rightW-6)))
			}
		}
	}

	rightPane := m.styles.renderPane(fmt.Sprintf("Results (%d)", len(hosts)), strings.Join(rLines, "\n"), rightW, h, m.conn.resultFocus && m.focusPane == FocusMain)
	return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)
}
