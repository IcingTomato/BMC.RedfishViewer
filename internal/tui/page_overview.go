package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/export"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
)

var powerResetTypes = []struct {
	resetType string
	label     string
	desc      string
	danger    bool
}{
	{"On", "Power On", "Power on the system", false},
	{"GracefulShutdown", "Graceful Shutdown", "Shut down the OS gracefully", false},
	{"ForceOff", "Force Off", "Power off immediately", true},
	{"ForceRestart", "Force Restart", "Hard restart immediately", true},
	{"PowerCycle", "Power Cycle", "Power off then back on", true},
}

type overviewState struct {
	cancel       context.CancelFunc
	busy         bool
	status       string
	err          string
	readErrors   []string
	host         string
	root         *redfish.Resource
	owners       []redfish.OwnerResource
	powerTarget  string
	bmcTarget    string
	hgxBmcTarget string
	selectedIdx  int // 0=Service Root, 1..len(owners)=owners[i-1]
	detailVP     viewport.Model
	focusDetail  bool
	powerMenu    bool
	powerIdx     int
}

func (m *Model) initOverview() {
	m.ov.detailVP = newViewport()
	m.ov.status = "Press r to refresh Overview."
}

func (m *Model) cancelOverview() {
	if m.ov.cancel != nil {
		m.ov.cancel()
		m.ov.cancel = nil
	}
	m.ov.busy = false
}

func (m *Model) startOverviewLoad(refresh bool) tea.Cmd {
	svc := m.session.CurrentService()
	if svc == nil {
		m.ov.err = "Connect to a BMC on 1:Connect first."
		return nil
	}
	m.cancelOverview()
	ctx, cancel := context.WithCancel(context.Background())
	m.ov.cancel = cancel
	m.ov.busy = true
	m.ov.err = ""
	m.ov.status = "Loading Service Root, Systems, Chassis, and Managers…"
	host := svc.Client.Host

	return func() tea.Msg {
		rootRes, err := svc.Client.Get(ctx, "/redfish/v1/", refresh, nil)
		if err != nil {
			return overviewDoneMsg{host: host, err: err}
		}
		owners, err := svc.Owners(ctx, refresh)
		if err != nil {
			return overviewDoneMsg{host: host, root: rootRes, err: err}
		}
		return overviewDoneMsg{
			host:       host,
			root:       rootRes,
			owners:     owners,
			readErrors: svc.DiscoveryErrors(),
			powerTgt:   redfish.DiscoverPowerResetTarget(owners),
			bmcTgt:     svc.DiscoverBmcResetTarget(ctx, owners),
			hgxBmcTgt:  svc.DiscoverHgxBmcResetTarget(ctx, owners),
		}
	}
}

func (m *Model) handleOverviewDone(msg overviewDoneMsg) tea.Cmd {
	m.ov.busy = false
	m.ov.cancel = nil
	if msg.err != nil {
		m.ov.err = formatErrMsg(msg.err)
		m.ov.status = "Overview load failed"
		return m.setToast(m.ov.err, true)
	}
	m.ov.host = msg.host
	m.ov.root = msg.root
	m.ov.owners = msg.owners
	m.ov.readErrors = msg.readErrors
	m.ov.powerTarget = msg.powerTgt
	m.ov.bmcTarget = msg.bmcTgt
	m.ov.hgxBmcTarget = msg.hgxBmcTgt
	m.ov.selectedIdx = clamp(m.ov.selectedIdx, 0, len(msg.owners))
	m.ov.status = fmt.Sprintf("Loaded %d resources from %s", len(msg.owners)+1, msg.host)
	m.refreshOverviewDetail()
	return nil
}

func (m *Model) refreshOverviewDetail() {
	var b strings.Builder
	if m.ov.root == nil {
		m.ov.detailVP.SetContent("No overview data loaded.")
		return
	}
	if m.ov.selectedIdx == 0 {
		b.WriteString(m.styles.SectionTitle.Render("Service Root"))
		b.WriteString("\n")
		b.WriteString(m.styles.Muted.Render(m.ov.root.URL))
		b.WriteString("\n\n")
		for _, p := range redfish.SummaryPairs(m.ov.root.Data) {
			fmt.Fprintf(&b, "%s  %s\n", m.styles.Label.Render(padRight(p.Name+":", 24)), p.Value)
		}
		b.WriteString("\n" + m.styles.SectionTitle.Render("Discovered Action Targets") + "\n")
		fmt.Fprintf(&b, "%s  %s\n", m.styles.Label.Render(padRight("Power Reset:", 24)), emptyDash(m.ov.powerTarget))
		fmt.Fprintf(&b, "%s  %s\n", m.styles.Label.Render(padRight("BMC Reset:", 24)), emptyDash(m.ov.bmcTarget))
		fmt.Fprintf(&b, "%s  %s\n", m.styles.Label.Render(padRight("HGX BMC Reset:", 24)), emptyDash(m.ov.hgxBmcTarget))
	} else {
		owner := m.ov.owners[m.ov.selectedIdx-1]
		label := redfish.RootLabels[owner.Kind]
		if label == "" {
			label = owner.Kind
		}
		health := redfish.GetString(redfish.GetProp(owner.Data, "Status"), "Health")
		b.WriteString(m.styles.SectionTitle.Render(label+"/"+owner.Name()) + "  " + m.styles.healthBadge(health) + "\n")
		b.WriteString(m.styles.Muted.Render(owner.URL) + "\n\n")
		for _, p := range redfish.SummaryPairs(owner.Data) {
			fmt.Fprintf(&b, "%s  %s\n", m.styles.Label.Render(padRight(p.Name+":", 24)), p.Value)
		}
		b.WriteString("\n" + m.styles.SectionTitle.Render("All Properties") + "\n")
		for _, p := range redfish.Flatten(owner.Data, "", nil) {
			fmt.Fprintf(&b, "%s  %s\n", m.styles.Label.Render(p.Name+":"), p.Value)
		}
	}
	if len(m.ov.readErrors) > 0 {
		b.WriteString("\n" + m.styles.BadgeWarn.Render("Discovery Warnings:") + "\n")
		for _, e := range m.ov.readErrors {
			b.WriteString("• " + e + "\n")
		}
	}
	m.ov.detailVP.SetContent(b.String())
	m.ov.detailVP.GotoTop()
}

func emptyDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(not available)"
	}
	return s
}

func (m *Model) confirmPowerAction(resetType, label, desc string, danger bool) {
	if m.ov.powerTarget == "" {
		m.ov.err = "No ComputerSystem.Reset target discovered."
		return
	}
	svc := m.session.CurrentService()
	if svc == nil {
		return
	}
	target := m.ov.powerTarget
	m.openConfirm("Confirm Power Action: "+label, desc+"\nResetType: "+resetType, target, label, danger, func() tea.Cmd {
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := svc.Client.ResetSystem(ctx, target, resetType)
			return actionDoneMsg{page: PageOverview, message: "Power action sent: " + resetType, err: err}
		}
	})
}

func (m *Model) confirmManagerReset(target, title string) {
	if target == "" {
		m.ov.err = title + " target not discovered."
		return
	}
	svc := m.session.CurrentService()
	if svc == nil {
		return
	}
	m.openConfirm("Confirm "+title, "This will restart the BMC management controller. Active connections will temporarily drop.", target, "Restart BMC", true, func() tea.Cmd {
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := svc.Client.ResetManager(ctx, target)
			return actionDoneMsg{page: PageOverview, message: title + " command sent", err: err}
		}
	})
}

func (m *Model) updateOverview(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	if m.ov.powerMenu {
		switch k {
		case "esc", "p":
			m.ov.powerMenu = false
		case "j", "down":
			m.ov.powerIdx = (m.ov.powerIdx + 1) % len(powerResetTypes)
		case "k", "up":
			m.ov.powerIdx = (m.ov.powerIdx - 1 + len(powerResetTypes)) % len(powerResetTypes)
		case "enter":
			pa := powerResetTypes[m.ov.powerIdx]
			m.ov.powerMenu = false
			m.confirmPowerAction(pa.resetType, pa.label, pa.desc, pa.danger)
		}
		return nil
	}

	total := len(m.ov.owners) + 1
	switch k {
	case "tab":
		m.ov.focusDetail = !m.ov.focusDetail
	case "r":
		return m.startOverviewLoad(true)
	case "p":
		if m.ov.powerTarget == "" {
			return m.setToast("No power reset target found", true)
		}
		m.ov.powerMenu = true
	case "M":
		if m.ov.bmcTarget == "" {
			return m.setToast("No BMC Manager.Reset target found", true)
		}
		m.confirmManagerReset(m.ov.bmcTarget, "BMC Restart")
	case "H":
		if m.ov.hgxBmcTarget == "" {
			return m.setToast("No HGX BMC Manager.Reset target found", true)
		}
		m.confirmManagerReset(m.ov.hgxBmcTarget, "HGX BMC Restart")
	case "o":
		if m.ov.selectedIdx == 0 && m.ov.root != nil {
			return m.openInBrowser(m.ov.root.URL)
		}
		if m.ov.selectedIdx > 0 && m.ov.selectedIdx <= len(m.ov.owners) {
			return m.openInBrowser(m.ov.owners[m.ov.selectedIdx-1].URL)
		}
	case "e":
		if m.ov.root == nil {
			return m.setToast("Nothing to export", true)
		}
		name := fmt.Sprintf("bmc_overview_%s_%s.txt", export.SafeFileHost(m.ov.host), time.Now().Format("20060102_150405"))
		content := export.FormatOverview(m.ov.host, m.ov.root, m.ov.owners, m.ov.readErrors)
		m.openPathPrompt("Export Overview TXT", "Enter output file path (Tab to complete):", name, ".txt", func(path string) tea.Cmd {
			saved, err := writeFileEnsureExt(path, ".txt", []byte(content))
			if err != nil {
				return m.setToast("Export failed: "+err.Error(), true)
			}
			return m.setToast("Exported: "+saved, false)
		})
	case "E":
		if m.ov.root == nil {
			return m.setToast("Nothing to export", true)
		}
		name := fmt.Sprintf("bmc_overview_%s_%s.json", export.SafeFileHost(m.ov.host), time.Now().Format("20060102_150405"))
		content := export.FormatOverviewJSON(m.ov.root, m.ov.owners)
		m.openPathPrompt("Export Overview JSON", "Enter output file path (Tab to complete):", name, ".json", func(path string) tea.Cmd {
			saved, err := writeFileEnsureExt(path, ".json", []byte(content))
			if err != nil {
				return m.setToast("Export failed: "+err.Error(), true)
			}
			return m.setToast("Exported: "+saved, false)
		})
	case "j", "down":
		if m.ov.focusDetail {
			var cmd tea.Cmd
			m.ov.detailVP, cmd = m.ov.detailVP.Update(msg)
			return cmd
		}
		if total > 0 {
			m.ov.selectedIdx = clamp(m.ov.selectedIdx+1, 0, total-1)
			m.refreshOverviewDetail()
		}
	case "k", "up":
		if m.ov.focusDetail {
			var cmd tea.Cmd
			m.ov.detailVP, cmd = m.ov.detailVP.Update(msg)
			return cmd
		}
		if total > 0 {
			m.ov.selectedIdx = clamp(m.ov.selectedIdx-1, 0, total-1)
			m.refreshOverviewDetail()
		}
	case "pgdown", "pgup", "ctrl+d", "ctrl+u":
		var cmd tea.Cmd
		m.ov.detailVP, cmd = m.ov.detailVP.Update(msg)
		return cmd
	}
	return nil
}

func (m *Model) overviewHints() string {
	if m.ov.powerMenu {
		return joinHints(m.styles.hint("j/k", "choose power action"), m.styles.hint("Enter", "confirm"), m.styles.hint("Esc", "cancel"))
	}
	return joinHints(
		m.styles.hint("j/k", "select/scroll"),
		m.styles.hint("Tab", "focus detail"),
		m.styles.hint("r", "refresh"),
		m.styles.hint("p", "power"),
		m.styles.hint("M", "BMC reset"),
		m.styles.hint("H", "HGX reset"),
		m.styles.hint("o", "browser"),
		m.styles.hint("e/E", "export TXT/JSON"),
	)
}

func (m *Model) viewOverview(w, h int) string {
	listW := clamp(w/3, 24, 38)
	detailW := max(20, w-listW)

	// Left list
	var items []string
	if m.ov.root != nil {
		row := "Service Root (/redfish/v1/)"
		if m.ov.selectedIdx == 0 {
			row = m.styles.ItemSelected.Render(padRight("▸ "+row, listW-4))
		} else {
			row = "  " + trunc(row, listW-6)
		}
		items = append(items, row)
	}
	for i, owner := range m.ov.owners {
		label := redfish.RootLabels[owner.Kind]
		if label == "" {
			label = owner.Kind
		}
		health := redfish.GetString(redfish.GetProp(owner.Data, "Status"), "Health")
		badge := m.styles.healthBadge(health)
		text := fmt.Sprintf("%s/%s", label, owner.Name())
		idx := i + 1
		if idx == m.ov.selectedIdx {
			items = append(items, m.styles.ItemSelected.Render(padRight("▸ "+trunc(text, listW-12), listW-10))+" "+badge)
		} else {
			items = append(items, "  "+padRight(trunc(text, listW-12), listW-10)+" "+badge)
		}
	}
	if len(items) == 0 {
		if m.ov.busy {
			items = append(items, m.spinner.View()+" Loading overview…")
		} else if m.ov.err != "" {
			items = append(items, m.styles.ErrText.Render(wrapText(m.ov.err, listW-4)))
		} else {
			items = append(items, m.styles.Muted.Render("Connect to a BMC first (1:Connect)."))
		}
	}
	start, end := listWindow(m.ov.selectedIdx, len(items), max(1, h-4))
	leftPane := m.styles.renderPane(fmt.Sprintf("Resources (%d)", len(items)), strings.Join(items[start:end], "\n"), listW, h, !m.ov.focusDetail && m.focusPane == FocusMain)

	// Right detail pane
	if m.ov.powerMenu {
		var pLines []string
		pLines = append(pLines, m.styles.SectionTitle.Render("Power Action Menu"))
		pLines = append(pLines, m.styles.Muted.Render("Target: "+m.ov.powerTarget))
		pLines = append(pLines, "")
		for i, pa := range powerResetTypes {
			marker := "  "
			if i == m.ov.powerIdx {
				marker = "▸ "
			}
			line := fmt.Sprintf("%s%-20s %s", marker, pa.label, m.styles.Muted.Render(pa.desc))
			if i == m.ov.powerIdx {
				line = m.styles.ItemSelected.Render(line)
			}
			pLines = append(pLines, line)
		}
		pLines = append(pLines, "", m.styles.Muted.Render("Enter confirms via dialog · Esc cancels"))
		rightPane := m.styles.renderPane("Power Control", strings.Join(pLines, "\n"), detailW, h, true)
		return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)
	}

	m.ov.detailVP.Width = max(16, detailW-4)
	m.ov.detailVP.Height = max(4, h-4)
	title := "Overview Detail"
	if m.ov.host != "" {
		title = fmt.Sprintf("Detail · %s", m.ov.host)
	}
	body := m.ov.detailVP.View()
	if m.ov.busy {
		body = m.spinner.View() + " " + m.ov.status + "\n" + body
	}
	rightPane := m.styles.renderPane(title, body, detailW, h, m.ov.focusDetail && m.focusPane == FocusMain)
	return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)
}
