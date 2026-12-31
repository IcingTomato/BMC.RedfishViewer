package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/bom"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/config"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/export"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
)

// Page identifies one of the 7 TUI views.
type Page int

const (
	PageConnect Page = iota
	PageOverview
	PageLogs
	PageComponents
	PageBrowser
	PageBOM
	PageKvm
)

var pageNames = []string{
	"1:Connect",
	"2:Overview",
	"3:Logs",
	"4:Components",
	"5:Browser",
	"6:BOM",
	"7:KVM",
}

// FocusPane tracks which high-level region owns keyboard focus.
type FocusPane int

const (
	FocusMain FocusPane = iota
	FocusSidebar
)

type confirmModal struct {
	open        bool
	title       string
	message     string
	target      string
	primaryText string
	danger      bool
	onConfirm   func() tea.Cmd
}

type pathModal struct {
	open        bool
	title       string
	hint        string
	ext         string
	input       textinput.Model
	onSubmit    func(path string) tea.Cmd
}

// Model is the root Bubble Tea model for BMC Redfish Viewer TUI.
type Model struct {
	styles      Styles
	session     *redfish.AppSession
	spinner     spinner.Model
	width       int
	height      int
	activePage  Page
	focusPane   FocusPane
	showSidebar bool
	sidebarIdx  int
	showHelp    bool
	toast       string
	toastIsErr  bool
	toastUntil  time.Time

	confirm confirmModal
	prompt  pathModal

	// Connect state
	conn          connectState
	// Overview state
	ov            overviewState
	// Logs state
	logs          logsState
	// Components state
	cmp           componentsState
	// Browser state
	br            browserState
	// BOM state
	bom           bomState
	// KVM state
	kvm           kvmState
}

// --- Async message types ---

type toastClearMsg struct{}

type progressMsg struct {
	kind   string // "connect", "logs", "bom-tpl", "bom-collect"
	text   string
	ch     <-chan progressMsg
	done   bool
}

type connectDoneMsg struct {
	hosts []*redfish.HostSession
	err   error
}

type overviewDoneMsg struct {
	host       string
	root       *redfish.Resource
	owners     []redfish.OwnerResource
	readErrors []string
	powerTgt   string
	bmcTgt     string
	hgxBmcTgt  string
	err        error
}

type actionDoneMsg struct {
	page    Page
	message string
	err     error
}

type logServicesDoneMsg struct {
	host     string
	services []redfish.LogService
	err      error
}

type logsDoneMsg struct {
	host   string
	result redfish.LogQueryResult
	err    error
}

type componentsDoneMsg struct {
	host   string
	catKey string
	result redfish.ComponentResult
	err    error
}

type browserDoneMsg struct {
	host        string
	res         *redfish.Resource
	props       []redfish.PropertyRow
	links       []browserLink
	clearTarget string
	patchTarget string
	patchETag   string
	allowPatch  bool
	editFields  []redfish.EditableField
	raw         string
	prevURL     string
	addHistory  bool
	isBack      bool
	err         error
}

type bomTemplateDoneMsg struct {
	host  string
	items map[string][]bom.TemplateItem
	errs  []string
	err   error
}

type bomCollectDoneMsg struct {
	result *export.BOMResult
	err    error
}

type kvmTickMsg struct{}

// NewModel creates a ready-to-run TUI Model initialized from saved connection settings.
func NewModel() *Model {
	s := config.Load()
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#2563EB", Dark: "#60A5FA"})

	pInput := textinput.New()
	pInput.CharLimit = 512
	pInput.Width = 56

	m := &Model{
		styles:      NewStyles(),
		session:     redfish.NewAppSession(),
		spinner:     sp,
		width:       120,
		height:      36,
		activePage:  PageConnect,
		showSidebar: true,
		prompt:      pathModal{input: pInput},
	}
	m.initConnect(s)
	m.initOverview()
	m.initLogs()
	m.initComponents()
	m.initBrowser()
	m.initBOM()
	m.initKVM()
	return m
}

// Shutdown cleanly cancels active ops, closes KVM, and logs out of all Redfish sessions.
func (m *Model) Shutdown() {
	m.cancelConnect()
	m.cancelOverview()
	m.cancelLogs()
	m.cancelComponents()
	m.cancelBrowser()
	m.cancelBOM()
	m.stopKVM()
	if m.session != nil {
		m.session.DisconnectAll()
	}
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	return m.spinner.Tick
}

func (m *Model) setToast(msg string, isErr bool) tea.Cmd {
	m.toast = msg
	m.toastIsErr = isErr
	m.toastUntil = time.Now().Add(4 * time.Second)
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg {
		return toastClearMsg{}
	})
}

func (m *Model) openConfirm(title, message, target, primary string, danger bool, onConfirm func() tea.Cmd) {
	m.confirm = confirmModal{
		open:        true,
		title:       title,
		message:     message,
		target:      target,
		primaryText: primary,
		danger:      danger,
		onConfirm:   onConfirm,
	}
}

func (m *Model) openPathPrompt(title, hint, initial, ext string, onSubmit func(path string) tea.Cmd) {
	m.prompt.open = true
	m.prompt.title = title
	m.prompt.hint = hint
	m.prompt.ext = ext
	m.prompt.input.SetValue(initial)
	m.prompt.input.CursorEnd()
	m.prompt.input.Focus()
	m.prompt.onSubmit = onSubmit
}

func waitProgress(ch <-chan progressMsg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return progressMsg{done: true}
		}
		msg.ch = ch
		return msg
	}
}

func (m *Model) anyBusy() bool {
	return m.conn.busy || m.ov.busy || m.logs.busy || m.cmp.busy || m.br.busy || m.bom.busy
}

func (m *Model) currentHostName() string {
	h := m.session.SelectedHost()
	if h == nil {
		return ""
	}
	return h.Host
}

func (m *Model) switchPage(p Page) tea.Cmd {
	if m.activePage == PageKvm && p != PageKvm {
		m.stopKVM()
	}
	m.activePage = p
	m.focusPane = FocusMain
	switch p {
	case PageOverview:
		if m.session.IsConnected() && (m.ov.host != m.currentHostName() || m.ov.root == nil) {
			return m.startOverviewLoad(false)
		}
	case PageLogs:
		if m.session.IsConnected() && m.logs.host != m.currentHostName() {
			m.resetLogsForHost()
			if m.logs.mode != 1 {
				return m.startDiscoverLogServices(false)
			}
		} else if m.session.IsConnected() && m.logs.mode != 1 && len(m.logs.services) == 0 && !m.logs.busy {
			return m.startDiscoverLogServices(false)
		}
	case PageComponents:
		if m.session.IsConnected() && (m.cmp.host != m.currentHostName() || len(m.cmp.allItems) == 0) {
			return m.startComponentsLoad(false)
		}
	case PageBrowser:
		if m.session.IsConnected() && (m.br.host != m.currentHostName() || m.br.resource == nil) {
			target := strings.TrimSpace(m.br.pathInput.Value())
			if target == "" {
				target = "/redfish/v1/"
			}
			return m.startBrowserLoad(target, false, false)
		}
	case PageBOM:
		m.syncBOMHosts()
	case PageKvm:
		return m.startKVMIfNeeded()
	}
	return nil
}

func (m *Model) selectHost(idx int) tea.Cmd {
	h := m.session.SelectHost(idx)
	if h == nil {
		return nil
	}
	m.sidebarIdx = idx
	m.ov.host = ""
	m.ov.powerTarget = ""
	m.ov.bmcTarget = ""
	m.ov.hgxBmcTarget = ""
	m.logs.host = ""
	m.cmp.host = ""
	m.br.host = ""
	m.br.history = nil
	if !h.IsOnline {
		m.stopKVM()
		return m.setToast(h.Host+" is offline: "+h.Error, true)
	}
	switch m.activePage {
	case PageOverview:
		return m.startOverviewLoad(false)
	case PageLogs:
		m.resetLogsForHost()
		if m.logs.mode != 1 {
			return m.startDiscoverLogServices(false)
		}
	case PageComponents:
		return m.startComponentsLoad(false)
	case PageBrowser:
		return m.startBrowserLoad("/redfish/v1/", false, false)
	case PageKvm:
		m.stopKVM()
		return m.startKVMIfNeeded()
	}
	return nil
}

func (m *Model) openInBrowser(rawURL string) tea.Cmd {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil
	}
	if m.activePage == PageKvm {
		m.stopKVM()
	}
	m.activePage = PageBrowser
	m.focusPane = FocusMain
	m.br.pathInput.SetValue(rawURL)
	m.br.tab = 0
	return m.startBrowserLoad(rawURL, true, false)
}

func (m *Model) mainAreaSize() (w, h int) {
	// header (2 lines) + footer/status (2 lines)
	h = m.height - 4
	if h < 10 {
		h = 10
	}
	w = m.width
	if m.showSidebar && m.width >= 90 {
		w = m.width - m.sidebarWidth()
	}
	if w < 40 {
		w = 40
	}
	return w, h
}

func (m *Model) sidebarWidth() int {
	if m.width < 90 {
		return 0
	}
	if m.width >= 140 {
		return 28
	}
	return 24
}

func (m *Model) resizeViewports() {
	mw, mh := m.mainAreaSize()
	// Overview detail viewport
	listW := clamp(mw/3, 24, 38)
	detailW := max(20, mw-listW-4)
	m.ov.detailVP.Width = detailW
	m.ov.detailVP.Height = max(5, mh-6)

	// Logs detail viewport
	m.logs.detailVP.Width = max(20, mw-4)
	m.logs.detailVP.Height = max(4, (mh-8)/2)

	// Components detail viewport
	m.cmp.detailVP.Width = max(20, mw-clamp(mw/3, 24, 38)-4)
	m.cmp.detailVP.Height = max(5, mh-7)

	// Browser raw viewport
	m.br.rawVP.Width = max(20, mw-4)
	m.br.rawVP.Height = max(5, mh-8)
}

// isTextEditing reports whether a textinput currently owns printable keystrokes.
func (m *Model) isTextEditing() bool {
	if m.prompt.open {
		return true
	}
	if m.activePage == PageKvm && m.kvm.grabbed {
		return true
	}
	switch m.activePage {
	case PageConnect:
		return m.conn.editing
	case PageLogs:
		return m.logs.searchFocused || m.logs.timeFilterOpen || m.logs.limitFocused
	case PageComponents:
		return m.cmp.searchFocused || m.cmp.limitFocused
	case PageBrowser:
		return m.br.pathFocused || (m.br.tab == 3 && m.br.editInputFocused)
	case PageBOM:
		return m.bom.searchFocused || m.bom.filterFocused
	}
	return false
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.resizeViewports()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case toastClearMsg:
		if time.Now().After(m.toastUntil) {
			m.toast = ""
		}
		return m, nil

	case progressMsg:
		if msg.done {
			return m, nil
		}
		switch msg.kind {
		case "connect":
			m.conn.progress = msg.text
		case "logs":
			m.logs.progress = msg.text
		case "bom-tpl":
			m.bom.progress = msg.text
		case "bom-collect":
			m.bom.progress = msg.text
		}
		if msg.ch != nil {
			return m, waitProgress(msg.ch)
		}
		return m, nil

	case connectDoneMsg:
		return m, m.handleConnectDone(msg)

	case overviewDoneMsg:
		return m, m.handleOverviewDone(msg)

	case actionDoneMsg:
		return m, m.handleActionDone(msg)

	case logServicesDoneMsg:
		return m, m.handleLogServicesDone(msg)

	case logsDoneMsg:
		return m, m.handleLogsDone(msg)

	case componentsDoneMsg:
		return m, m.handleComponentsDone(msg)

	case browserDoneMsg:
		return m, m.handleBrowserDone(msg)

	case bomTemplateDoneMsg:
		return m, m.handleBOMTemplateDone(msg)

	case bomCollectDoneMsg:
		return m, m.handleBOMCollectDone(msg)

	case kvmTickMsg:
		return m, m.handleKVMTick()

	case tea.KeyMsg:
		return m, m.handleKey(msg)
	}
	return m, nil
}

func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()

	// Always allow Ctrl+C to cleanly shut down.
	if k == "ctrl+c" {
		m.Shutdown()
		return tea.Quit
	}

	// 1. KVM keyboard grab mode (only Ctrl+G escapes back to TUI).
	if m.activePage == PageKvm && m.kvm.grabbed && !m.confirm.open && !m.prompt.open && !m.showHelp {
		return m.handleKVMGrabKey(msg)
	}

	// 2. Help overlay
	if m.showHelp {
		if k == "esc" || k == "?" || k == "q" {
			m.showHelp = false
		}
		return nil
	}

	// 3. Confirmation modal
	if m.confirm.open {
		switch k {
		case "esc", "n", "N":
			m.confirm.open = false
			m.confirm.onConfirm = nil
		case "enter", "y", "Y":
			fn := m.confirm.onConfirm
			m.confirm.open = false
			m.confirm.onConfirm = nil
			if fn != nil {
				return fn()
			}
		}
		return nil
	}

	// 4. Path prompt modal
	if m.prompt.open {
		switch k {
		case "esc":
			m.prompt.open = false
			m.prompt.input.Blur()
			m.prompt.onSubmit = nil
			return nil
		case "tab":
			comp := completePath(m.prompt.input.Value())
			m.prompt.input.SetValue(comp)
			m.prompt.input.CursorEnd()
			return nil
		case "enter":
			val := strings.TrimSpace(m.prompt.input.Value())
			fn := m.prompt.onSubmit
			m.prompt.open = false
			m.prompt.input.Blur()
			m.prompt.onSubmit = nil
			if fn != nil && val != "" {
				return fn(val)
			}
			return nil
		default:
			var cmd tea.Cmd
			m.prompt.input, cmd = m.prompt.input.Update(msg)
			return cmd
		}
	}

	// 5. Global navigation keys when not actively typing inside an input
	if !m.isTextEditing() {
		switch k {
		case "q":
			m.Shutdown()
			return tea.Quit
		case "?":
			m.showHelp = true
			return nil
		case "b":
			m.showSidebar = !m.showSidebar
			if !m.showSidebar {
				m.focusPane = FocusMain
			}
			m.resizeViewports()
			return nil
		case "1":
			return m.switchPage(PageConnect)
		case "2":
			return m.switchPage(PageOverview)
		case "3":
			return m.switchPage(PageLogs)
		case "4":
			return m.switchPage(PageComponents)
		case "5":
			return m.switchPage(PageBrowser)
		case "6":
			return m.switchPage(PageBOM)
		case "7":
			return m.switchPage(PageKvm)
		case "ctrl+left":
			if m.showSidebar && m.width >= 90 {
				m.focusPane = FocusSidebar
			}
			return nil
		case "ctrl+right":
			m.focusPane = FocusMain
			return nil
		}
	}

	// 6. Sidebar focus navigation
	if m.focusPane == FocusSidebar && m.showSidebar && m.width >= 90 {
		hosts := m.session.Hosts()
		switch k {
		case "j", "down":
			if len(hosts) > 0 {
				m.sidebarIdx = clamp(m.sidebarIdx+1, 0, len(hosts)-1)
			}
			return nil
		case "k", "up":
			if len(hosts) > 0 {
				m.sidebarIdx = clamp(m.sidebarIdx-1, 0, len(hosts)-1)
			}
			return nil
		case "enter", " ":
			if len(hosts) > 0 {
				cmd := m.selectHost(m.sidebarIdx)
				m.focusPane = FocusMain
				return cmd
			}
			return nil
		case "tab", "esc", "l", "right":
			m.focusPane = FocusMain
			return nil
		}
		return nil
	}

	// 7. Page-specific key handler
	switch m.activePage {
	case PageConnect:
		return m.updateConnect(msg)
	case PageOverview:
		return m.updateOverview(msg)
	case PageLogs:
		return m.updateLogs(msg)
	case PageComponents:
		return m.updateComponents(msg)
	case PageBrowser:
		return m.updateBrowser(msg)
	case PageBOM:
		return m.updateBOM(msg)
	case PageKvm:
		return m.updateKVM(msg)
	}
	return nil
}

func (m *Model) handleActionDone(msg actionDoneMsg) tea.Cmd {
	if msg.err != nil {
		errText := formatErrMsg(msg.err)
		switch msg.page {
		case PageOverview:
			m.ov.err = errText
		case PageBrowser:
			m.br.err = errText
		}
		return m.setToast(errText, true)
	}
	switch msg.page {
	case PageOverview:
		m.ov.status = msg.message
	case PageBrowser:
		m.br.status = msg.message
	}
	return m.setToast(msg.message, false)
}

// View implements tea.Model.
func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return "Initializing BMC Redfish Viewer TUI..."
	}

	header := m.viewHeader()
	footer := m.viewFooter()

	mw, mh := m.mainAreaSize()
	var main string
	switch m.activePage {
	case PageConnect:
		main = m.viewConnect(mw, mh)
	case PageOverview:
		main = m.viewOverview(mw, mh)
	case PageLogs:
		main = m.viewLogs(mw, mh)
	case PageComponents:
		main = m.viewComponents(mw, mh)
	case PageBrowser:
		main = m.viewBrowser(mw, mh)
	case PageBOM:
		main = m.viewBOM(mw, mh)
	case PageKvm:
		main = m.viewKVM(mw, mh)
	}

	body := main
	if m.showSidebar && m.width >= 90 {
		sb := m.viewSidebar(m.sidebarWidth(), mh)
		body = lipgloss.JoinHorizontal(lipgloss.Top, sb, main)
	}

	full := lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
	if m.showHelp {
		return m.overlayCenter(full, m.viewHelpModal())
	}
	if m.confirm.open {
		return m.overlayCenter(full, m.viewConfirmModal())
	}
	if m.prompt.open {
		return m.overlayCenter(full, m.viewPathModal())
	}
	return full
}

func (m *Model) viewHeader() string {
	brand := m.styles.Header.Render("BMC Redfish TUI")
	var tabs []string
	for i, name := range pageNames {
		if Page(i) == m.activePage {
			tabs = append(tabs, m.styles.TabActive.Render(name))
		} else {
			tabs = append(tabs, m.styles.TabInactive.Render(name))
		}
	}
	tabRow := strings.Join(tabs, " ")

	right := m.styles.BadgeMuted.Render("Offline")
	if h := m.session.SelectedHost(); h != nil {
		if h.IsOnline {
			right = m.styles.BadgeOK.Render("● " + trunc(h.Host, 26))
		} else {
			right = m.styles.BadgeErr.Render("○ " + trunc(h.Host, 26))
		}
	}
	if m.anyBusy() {
		right = m.spinner.View() + " " + right
	}

	left := brand + "  " + tabRow
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	line := left + strings.Repeat(" ", gap) + right
	sep := m.styles.Muted.Render(strings.Repeat("─", max(1, m.width)))
	return line + "\n" + sep
}

func (m *Model) viewSidebar(w, h int) string {
	innerW := max(10, w-3)
	hosts := m.session.Hosts()
	var lines []string
	title := fmt.Sprintf("HOSTS (%d)", len(hosts))
	if m.focusPane == FocusSidebar {
		title = "▸ " + title
	}
	lines = append(lines, m.styles.SidebarTitle.Render(title))
	lines = append(lines, m.styles.Muted.Render(strings.Repeat("─", min(innerW, 20))))

	if len(hosts) == 0 {
		lines = append(lines, m.styles.Muted.Render("(none)"))
		lines = append(lines, "")
		lines = append(lines, m.styles.Muted.Render("Press 1 to connect"))
	} else {
		listH := max(1, h-4)
		selIdx := m.session.SelectedIndex()
		start, end := listWindow(m.sidebarIdx, len(hosts), listH)
		for i := start; i < end; i++ {
			hs := hosts[i]
			dot := m.styles.BadgeErr.Render("○")
			if hs.IsOnline {
				dot = m.styles.BadgeOK.Render("●")
			}
			marker := " "
			if i == selIdx {
				marker = ">"
			}
			label := trunc(hs.Host, innerW-4)
			row := fmt.Sprintf("%s%s %s", marker, dot, label)
			if i == m.sidebarIdx && m.focusPane == FocusSidebar {
				row = m.styles.ItemSelected.Render(padRight(row, innerW))
			} else if i == selIdx {
				row = m.styles.SectionTitle.Render(marker) + dot + " " + m.styles.ItemNormal.Bold(true).Render(label)
			}
			lines = append(lines, row)
		}
	}

	for len(lines) < h {
		lines = append(lines, "")
	}
	if len(lines) > h {
		lines = lines[:h]
	}
	borderColor := m.styles.Border
	if m.focusPane == FocusSidebar {
		borderColor = m.styles.Accent
	}
	return m.styles.Sidebar.BorderForeground(borderColor).Width(w - 1).Height(h).Render(strings.Join(lines, "\n"))
}

func (m *Model) viewFooter() string {
	var hints string
	switch m.activePage {
	case PageConnect:
		hints = m.connectHints()
	case PageOverview:
		hints = m.overviewHints()
	case PageLogs:
		hints = m.logsHints()
	case PageComponents:
		hints = m.componentsHints()
	case PageBrowser:
		hints = m.browserHints()
	case PageBOM:
		hints = m.bomHints()
	case PageKvm:
		hints = m.kvmHints()
	}
	status := ""
	if m.toast != "" {
		if m.toastIsErr {
			status = m.styles.ErrText.Render("✗ " + trunc(m.toast, max(20, m.width-4)))
		} else {
			status = m.styles.BadgeOK.Render("✓ " + trunc(m.toast, max(20, m.width-4)))
		}
	} else {
		status = m.styles.StatusBar.Width(m.width).Render(
			joinHints(m.styles.hint("1-7", "pages"), m.styles.hint("b", "hosts"), m.styles.hint("?", "help"), m.styles.hint("q", "quit")),
		)
	}
	return trunc(hints, m.width) + "\n" + status
}

func (m *Model) viewHelpModal() string {
	lines := []string{
		m.styles.SectionTitle.Render("Keyboard Shortcuts"),
		"",
		m.styles.hint("1–7", "Switch page (Connect / Overview / Logs / Components / Browser / BOM / KVM)"),
		m.styles.hint("b", "Toggle Hosts sidebar"),
		m.styles.hint("Ctrl+← / Ctrl+→", "Focus Hosts sidebar / Main pane"),
		m.styles.hint("j/k or ↑/↓", "Navigate lists and scroll"),
		m.styles.hint("Enter", "Select / Open / Confirm"),
		m.styles.hint("Esc", "Back / Close modal / Cancel edit"),
		m.styles.hint("?", "Toggle this help overlay"),
		m.styles.hint("q / Ctrl+C", "Quit and cleanly close all Redfish/KVM sessions"),
		"",
		m.styles.SectionTitle.Render("Export / File Prompts"),
		m.styles.hint("Tab", "Auto-complete filesystem path"),
		m.styles.hint("y", "Copy raw JSON to clipboard (OSC 52, works over SSH/tmux)"),
		"",
		m.styles.Muted.Render("Press Esc or ? to close."),
	}
	return m.styles.Modal.Width(min(78, max(40, m.width-8))).Render(strings.Join(lines, "\n"))
}

func (m *Model) viewConfirmModal() string {
	var b []string
	titleStyle := m.styles.SectionTitle
	btnStyle := m.styles.ButtonActive
	boxStyle := m.styles.Modal
	if m.confirm.danger {
		titleStyle = m.styles.BadgeErr
		btnStyle = m.styles.ButtonDanger
		boxStyle = m.styles.ModalDanger
	}
	b = append(b, titleStyle.Render(m.confirm.title))
	b = append(b, "")
	b = append(b, wrapText(m.confirm.message, min(64, max(30, m.width-16))))
	if m.confirm.target != "" {
		b = append(b, "")
		b = append(b, m.styles.Muted.Render("Target: "+m.confirm.target))
	}
	b = append(b, "")
	b = append(b, btnStyle.Render(" [Enter/y] "+m.confirm.primaryText+" ")+"   "+m.styles.Button.Render(" [Esc/n] Cancel "))
	return boxStyle.Width(min(72, max(38, m.width-8))).Render(strings.Join(b, "\n"))
}

func (m *Model) viewPathModal() string {
	m.prompt.input.Width = min(60, max(24, m.width-20))
	lines := []string{
		m.styles.SectionTitle.Render(m.prompt.title),
		"",
		m.styles.Muted.Render(m.prompt.hint),
		"",
		m.prompt.input.View(),
		"",
		m.styles.hint("Tab", "complete path") + "   " + m.styles.hint("Enter", "confirm") + "   " + m.styles.hint("Esc", "cancel"),
	}
	return m.styles.Modal.Width(min(72, max(38, m.width-8))).Render(strings.Join(lines, "\n"))
}

func (m *Model) overlayCenter(bg, modal string) string {
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, modal,
		lipgloss.WithWhitespaceChars(" "),
		lipgloss.WithWhitespaceForeground(m.styles.Border),
	)
}

func newViewport() viewport.Model {
	return viewport.New(60, 16)
}
