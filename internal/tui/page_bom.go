package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/bom"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/export"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
)

var bomTabNames = []string{"Hosts", "Categories", "Fields", "Results"}

type bomFieldChoice struct {
	checked  bool
	required bool
}

type bomState struct {
	cancel        context.CancelFunc
	busy          bool
	status        string
	progress      string
	err           string
	tab           int // 0=hosts, 1=categories, 2=fields, 3=results
	hostChecks    map[string]bool
	templateHost  string
	hostIdx       int
	catChecks     [18]bool
	catRequireAll [18]bool
	catScope      [18]string // "", "host", "hgx"
	catItemFilter [18]string
	catIdx        int
	activeCat     int
	templateItems map[string][]bom.TemplateItem
	fieldList     map[string][]bom.FieldMeta
	fieldState    map[string]map[string]bomFieldChoice
	fieldIdx      int
	searchInput   textinput.Model
	searchFocused bool
	filterInput   textinput.Model
	filterFocused bool
	result        *export.BOMResult
	resultRowIdx  int
}

func (m *Model) initBOM() {
	si := textinput.New()
	si.Placeholder = "search fields…"
	si.Width = 28
	m.bom.searchInput = si

	fi := textinput.New()
	fi.Placeholder = "include, -exclude"
	fi.Width = 28
	m.bom.filterInput = fi

	m.bom.hostChecks = make(map[string]bool)
	m.bom.templateItems = make(map[string][]bom.TemplateItem)
	m.bom.fieldList = make(map[string][]bom.FieldMeta)
	m.bom.fieldState = make(map[string]map[string]bomFieldChoice)
	m.setBOMCommonCategories()
	m.setBOMDefaultFields()
	m.bom.status = "Select hosts & categories, load template fields (L), then collect (c)."
}

func (m *Model) cancelBOM() {
	if m.bom.cancel != nil {
		m.bom.cancel()
		m.bom.cancel = nil
	}
	m.bom.busy = false
}

func (m *Model) setBOMCommonCategories() {
	for i, cat := range redfish.ComponentCategories {
		m.bom.catChecks[i] = bom.CommonCategories[cat.Key]
	}
}

func (m *Model) setBOMDefaultFields() {
	for i, cat := range redfish.ComponentCategories {
		fields := bom.BuildFieldList(nil, "", "")
		m.bom.fieldList[cat.Key] = fields
		st := make(map[string]bomFieldChoice, len(fields))
		for _, fe := range fields {
			st[export.NormalizeBOMKey(fe.Name)] = bomFieldChoice{
				checked:  bom.IsCommonField(fe.Name),
				required: false,
			}
		}
		m.bom.fieldState[cat.Key] = st
		if m.bom.catChecks[i] {
			m.bom.activeCat = i
		}
	}
}

func (m *Model) rebuildBOMFields(catIdx int) {
	if catIdx < 0 || catIdx >= len(redfish.ComponentCategories) {
		return
	}
	cat := redfish.ComponentCategories[catIdx]
	fields := bom.BuildFieldList(m.bom.templateItems[cat.Key], m.bom.catScope[catIdx], m.bom.catItemFilter[catIdx])
	m.bom.fieldList[cat.Key] = fields
	st := m.bom.fieldState[cat.Key]
	if st == nil {
		st = make(map[string]bomFieldChoice, len(fields))
		m.bom.fieldState[cat.Key] = st
	}
	for _, fe := range fields {
		nk := export.NormalizeBOMKey(fe.Name)
		if _, ok := st[nk]; !ok {
			st[nk] = bomFieldChoice{checked: bom.IsCommonField(fe.Name)}
		}
	}
}

func (m *Model) syncBOMHosts() {
	hosts := m.session.Hosts()
	for _, h := range hosts {
		if _, ok := m.bom.hostChecks[h.Host]; !ok {
			m.bom.hostChecks[h.Host] = h.IsOnline
		}
		if h.IsOnline && m.bom.templateHost == "" {
			m.bom.templateHost = h.Host
		}
	}
	m.bom.hostIdx = clamp(m.bom.hostIdx, 0, max(0, len(hosts)-1))
}

func (m *Model) selectedBOMCategories() []redfish.ComponentCategory {
	var out []redfish.ComponentCategory
	for i, cat := range redfish.ComponentCategories {
		if m.bom.catChecks[i] {
			out = append(out, cat)
		}
	}
	return out
}

func (m *Model) findOnlineHost(name string) *redfish.HostSession {
	for _, h := range m.session.Hosts() {
		if h != nil && h.IsOnline && h.Client != nil && h.Host == name {
			return h
		}
	}
	return nil
}

func (m *Model) buildBOMSpec() export.BOMSpec {
	spec := export.BOMSpec{
		Fields:         make(map[string][]string),
		RequireAll:     make(map[string]bool),
		RequiredFields: make(map[string][]string),
		Scope:          make(map[string]string),
		ItemFilter:     make(map[string]string),
	}
	for i, cat := range redfish.ComponentCategories {
		if !m.bom.catChecks[i] {
			continue
		}
		spec.Categories = append(spec.Categories, cat.Key)
		if m.bom.catRequireAll[i] {
			spec.RequireAll[cat.Key] = true
		}
		if m.bom.catScope[i] != "" {
			spec.Scope[cat.Key] = m.bom.catScope[i]
		}
		if strings.TrimSpace(m.bom.catItemFilter[i]) != "" {
			spec.ItemFilter[cat.Key] = strings.TrimSpace(m.bom.catItemFilter[i])
		}
		st := m.bom.fieldState[cat.Key]
		for _, fe := range m.bom.fieldList[cat.Key] {
			ch := st[export.NormalizeBOMKey(fe.Name)]
			if ch.checked {
				spec.Fields[cat.Key] = append(spec.Fields[cat.Key], fe.Name)
				if ch.required {
					spec.RequiredFields[cat.Key] = append(spec.RequiredFields[cat.Key], fe.Name)
				}
			}
		}
	}
	return spec
}

func (m *Model) applyBOMSpec(spec export.BOMSpec) {
	catSet := make(map[string]bool, len(spec.Categories))
	for _, k := range spec.Categories {
		catSet[k] = true
	}
	for i, cat := range redfish.ComponentCategories {
		m.bom.catChecks[i] = catSet[cat.Key]
		m.bom.catRequireAll[i] = spec.RequireAll[cat.Key]
		m.bom.catScope[i] = spec.Scope[cat.Key]
		m.bom.catItemFilter[i] = spec.ItemFilter[cat.Key]
		if fs, ok := spec.Fields[cat.Key]; ok && len(fs) > 0 {
			reqSet := make(map[string]bool)
			for _, rf := range spec.RequiredFields[cat.Key] {
				reqSet[export.NormalizeBOMKey(rf)] = true
			}
			st := make(map[string]bomFieldChoice, len(fs))
			list := make([]bom.FieldMeta, 0, len(fs))
			seen := make(map[string]bool)
			for _, f := range fs {
				nk := export.NormalizeBOMKey(f)
				st[nk] = bomFieldChoice{checked: true, required: reqSet[nk]}
				list = append(list, bom.FieldMeta{Name: f})
				seen[nk] = true
			}
			for _, old := range m.bom.fieldList[cat.Key] {
				if !seen[export.NormalizeBOMKey(old.Name)] {
					list = append(list, old)
				}
			}
			m.bom.fieldState[cat.Key] = st
			m.bom.fieldList[cat.Key] = list
		}
	}
}

func (m *Model) startBOMTemplateInspect() tea.Cmd {
	tpl := m.findOnlineHost(m.bom.templateHost)
	if tpl == nil {
		return m.setToast("Select an online template host (press t on Hosts tab)", true)
	}
	cats := m.selectedBOMCategories()
	if len(cats) == 0 {
		return m.setToast("Select at least one component category", true)
	}
	m.cancelBOM()
	ctx, cancel := context.WithCancel(context.Background())
	m.bom.cancel = cancel
	m.bom.busy = true
	m.bom.err = ""
	m.bom.progress = fmt.Sprintf("Inspecting %s (0/%d)…", tpl.Host, len(cats))
	ch := make(chan progressMsg, 16)

	cmd := func() tea.Msg {
		items, errs, err := bom.InspectTemplate(ctx, tpl.Client, cats, func(done, total int, label string) {
			select {
			case ch <- progressMsg{kind: "bom-tpl", text: fmt.Sprintf("Inspecting %s: %s (%d/%d)…", tpl.Host, label, done, total)}:
			default:
			}
		})
		close(ch)
		return bomTemplateDoneMsg{host: tpl.Host, items: items, errs: errs, err: err}
	}
	return tea.Batch(cmd, waitProgress(ch))
}

func (m *Model) handleBOMTemplateDone(msg bomTemplateDoneMsg) tea.Cmd {
	m.bom.busy = false
	m.bom.cancel = nil
	m.bom.progress = ""
	if msg.err != nil {
		m.bom.err = formatErrMsg(msg.err)
		return m.setToast(m.bom.err, true)
	}
	for k, snaps := range msg.items {
		m.bom.templateItems[k] = snaps
	}
	for i, cat := range redfish.ComponentCategories {
		if _, ok := msg.items[cat.Key]; ok {
			m.rebuildBOMFields(i)
		}
	}
	m.bom.tab = 2
	m.bom.fieldIdx = 0
	if len(msg.errs) > 0 {
		m.bom.err = strings.Join(msg.errs, "; ")
	}
	m.bom.status = fmt.Sprintf("Loaded template fields from %s (%d categories).", msg.host, len(msg.items))
	return m.setToast(m.bom.status, len(msg.errs) > 0)
}

func (m *Model) startBOMCollect() tea.Cmd {
	var targets []*redfish.HostSession
	for _, h := range m.session.Hosts() {
		if h != nil && h.IsOnline && h.Client != nil && m.bom.hostChecks[h.Host] {
			targets = append(targets, h)
		}
	}
	if len(targets) == 0 {
		return m.setToast("Check at least one online target host", true)
	}
	var plans []bom.CategoryPlan
	for i, cat := range redfish.ComponentCategories {
		if !m.bom.catChecks[i] {
			continue
		}
		var fields []string
		var reqSet map[string]bool
		st := m.bom.fieldState[cat.Key]
		for _, fe := range m.bom.fieldList[cat.Key] {
			ch := st[export.NormalizeBOMKey(fe.Name)]
			if ch.checked {
				fields = append(fields, fe.Name)
				if ch.required {
					if reqSet == nil {
						reqSet = make(map[string]bool)
					}
					reqSet[export.NormalizeBOMKey(fe.Name)] = true
				}
			}
		}
		plans = append(plans, bom.CategoryPlan{
			Spec:       export.BOMCategorySpec{Key: cat.Key, Label: cat.Label, Fields: fields},
			RequireAll: m.bom.catRequireAll[i],
			ReqSet:     reqSet,
			Scope:      m.bom.catScope[i],
			ItemFilter: m.bom.catItemFilter[i],
		})
	}
	if len(plans) == 0 {
		return m.setToast("Check at least one component category", true)
	}
	workers := 4
	if targets[0].Client.Settings.Workers > 0 {
		workers = targets[0].Client.Settings.Workers
	}
	m.cancelBOM()
	ctx, cancel := context.WithCancel(context.Background())
	m.bom.cancel = cancel
	m.bom.busy = true
	m.bom.err = ""
	m.bom.progress = fmt.Sprintf("Collecting 0/%d hosts…", len(targets))
	tplHost := m.bom.templateHost
	ch := make(chan progressMsg, 16)

	cmd := func() tea.Msg {
		res, err := bom.Collect(ctx, targets, plans, tplHost, workers, func(done, total int, host string) {
			select {
			case ch <- progressMsg{kind: "bom-collect", text: fmt.Sprintf("Collecting %d/%d (%s)…", done, total, host)}:
			default:
			}
		})
		close(ch)
		return bomCollectDoneMsg{result: res, err: err}
	}
	return tea.Batch(cmd, waitProgress(ch))
}

func (m *Model) handleBOMCollectDone(msg bomCollectDoneMsg) tea.Cmd {
	m.bom.busy = false
	m.bom.cancel = nil
	m.bom.progress = ""
	if msg.err != nil {
		m.bom.err = formatErrMsg(msg.err)
		return m.setToast(m.bom.err, true)
	}
	m.bom.result = msg.result
	m.bom.tab = 3
	m.bom.resultRowIdx = 0
	m.bom.status = fmt.Sprintf("Collected BOM from %d hosts across %d categories. Press e to export .xlsx.", len(msg.result.Hosts), len(msg.result.Categories))
	return m.setToast(m.bom.status, false)
}

func (m *Model) filteredBOMFields() []bom.FieldMeta {
	cat := redfish.ComponentCategories[m.bom.activeCat]
	all := m.bom.fieldList[cat.Key]
	q := strings.ToLower(strings.TrimSpace(m.bom.searchInput.Value()))
	if q == "" {
		return all
	}
	var out []bom.FieldMeta
	for _, f := range all {
		if strings.Contains(strings.ToLower(f.Name+" "+f.Sample), q) {
			out = append(out, f)
		}
	}
	return out
}

func (m *Model) updateBOM(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()

	if m.bom.searchFocused {
		switch k {
		case "esc", "enter":
			m.bom.searchFocused = false
			m.bom.searchInput.Blur()
			m.bom.fieldIdx = 0
			return nil
		default:
			var cmd tea.Cmd
			m.bom.searchInput, cmd = m.bom.searchInput.Update(msg)
			return cmd
		}
	}

	if m.bom.filterFocused {
		switch k {
		case "esc", "enter":
			m.bom.catItemFilter[m.bom.catIdx] = m.bom.filterInput.Value()
			m.rebuildBOMFields(m.bom.catIdx)
			m.bom.filterFocused = false
			m.bom.filterInput.Blur()
			return nil
		default:
			var cmd tea.Cmd
			m.bom.filterInput, cmd = m.bom.filterInput.Update(msg)
			return cmd
		}
	}

	switch k {
	case "tab":
		m.bom.tab = (m.bom.tab + 1) % len(bomTabNames)
	case "shift+tab":
		m.bom.tab = (m.bom.tab + len(bomTabNames) - 1) % len(bomTabNames)
	case "L":
		return m.startBOMTemplateInspect()
	case "c", "ctrl+s":
		return m.startBOMCollect()
	case "x":
		if m.bom.busy {
			m.cancelBOM()
			return m.setToast("BOM operation canceled", false)
		}
	case "w":
		spec := m.buildBOMSpec()
		name := fmt.Sprintf("bom_template_%s.json", time.Now().Format("20060102_150405"))
		m.openPathPrompt("Save BOM Template JSON", "Enter output file path (Tab to complete):", name, ".json", func(path string) tea.Cmd {
			p := expandPath(path)
			if !strings.HasSuffix(strings.ToLower(p), ".json") {
				p += ".json"
			}
			if err := bom.SaveTemplateFile(p, spec); err != nil {
				return m.setToast("Save template failed: "+err.Error(), true)
			}
			return m.setToast("Saved template: "+p, false)
		})
	case "l":
		m.openPathPrompt("Load BOM Template JSON", "Enter template JSON file path (Tab to complete):", "", ".json", func(path string) tea.Cmd {
			spec, err := bom.LoadTemplateFile(expandPath(path))
			if err != nil {
				return m.setToast("Load template failed: "+err.Error(), true)
			}
			m.applyBOMSpec(spec)
			return m.setToast(fmt.Sprintf("Loaded template (%d categories)", len(spec.Categories)), false)
		})
	case "e":
		if m.bom.result == nil {
			return m.setToast("Collect BOM data before exporting", true)
		}
		data, err := export.FormatBOMXLSX(*m.bom.result)
		if err != nil {
			return m.setToast("XLSX error: "+err.Error(), true)
		}
		name := fmt.Sprintf("bmc_bom_%s.xlsx", time.Now().Format("20060102_150405"))
		m.openPathPrompt("Export BOM Excel (.xlsx)", "Enter output file path (Tab to complete):", name, ".xlsx", func(path string) tea.Cmd {
			saved, err := writeFileEnsureExt(path, ".xlsx", data)
			if err != nil {
				return m.setToast("Export failed: "+err.Error(), true)
			}
			return m.setToast("Exported: "+saved, false)
		})
	}

	switch m.bom.tab {
	case 0: // Hosts
		hosts := m.session.Hosts()
		switch k {
		case "j", "down":
			if len(hosts) > 0 {
				m.bom.hostIdx = clamp(m.bom.hostIdx+1, 0, len(hosts)-1)
			}
		case "k", "up":
			if len(hosts) > 0 {
				m.bom.hostIdx = clamp(m.bom.hostIdx-1, 0, len(hosts)-1)
			}
		case " ", "enter":
			if m.bom.hostIdx >= 0 && m.bom.hostIdx < len(hosts) {
				hs := hosts[m.bom.hostIdx]
				m.bom.hostChecks[hs.Host] = !m.bom.hostChecks[hs.Host]
			}
		case "t":
			if m.bom.hostIdx >= 0 && m.bom.hostIdx < len(hosts) && hosts[m.bom.hostIdx].IsOnline {
				m.bom.templateHost = hosts[m.bom.hostIdx].Host
				return m.setToast("Template host set to "+m.bom.templateHost, false)
			}
		case "a":
			for _, hs := range hosts {
				if hs.IsOnline {
					m.bom.hostChecks[hs.Host] = true
				}
			}
		case "n":
			for _, hs := range hosts {
				m.bom.hostChecks[hs.Host] = false
			}
		}

	case 1: // Categories
		switch k {
		case "j", "down":
			m.bom.catIdx = clamp(m.bom.catIdx+1, 0, len(redfish.ComponentCategories)-1)
		case "k", "up":
			m.bom.catIdx = clamp(m.bom.catIdx-1, 0, len(redfish.ComponentCategories)-1)
		case " ", "enter":
			m.bom.catChecks[m.bom.catIdx] = !m.bom.catChecks[m.bom.catIdx]
			m.bom.activeCat = m.bom.catIdx
		case "s":
			switch m.bom.catScope[m.bom.catIdx] {
			case "":
				m.bom.catScope[m.bom.catIdx] = "host"
			case "host":
				m.bom.catScope[m.bom.catIdx] = "hgx"
			default:
				m.bom.catScope[m.bom.catIdx] = ""
			}
			m.rebuildBOMFields(m.bom.catIdx)
		case "f":
			m.bom.filterInput.SetValue(m.bom.catItemFilter[m.bom.catIdx])
			m.bom.filterInput.CursorEnd()
			m.bom.filterInput.Focus()
			m.bom.filterFocused = true
		case "R":
			m.bom.catRequireAll[m.bom.catIdx] = !m.bom.catRequireAll[m.bom.catIdx]
		case "C":
			m.setBOMCommonCategories()
		case "a":
			for i := range m.bom.catChecks {
				m.bom.catChecks[i] = true
			}
		case "n":
			for i := range m.bom.catChecks {
				m.bom.catChecks[i] = false
			}
		}

	case 2: // Fields
		fields := m.filteredBOMFields()
		cat := redfish.ComponentCategories[m.bom.activeCat]
		st := m.bom.fieldState[cat.Key]
		switch k {
		case "[":
			m.bom.activeCat = (m.bom.activeCat - 1 + len(redfish.ComponentCategories)) % len(redfish.ComponentCategories)
			m.bom.fieldIdx = 0
		case "]":
			m.bom.activeCat = (m.bom.activeCat + 1) % len(redfish.ComponentCategories)
			m.bom.fieldIdx = 0
		case "/":
			m.bom.searchFocused = true
			m.bom.searchInput.Focus()
		case "j", "down":
			if len(fields) > 0 {
				m.bom.fieldIdx = clamp(m.bom.fieldIdx+1, 0, len(fields)-1)
			}
		case "k", "up":
			if len(fields) > 0 {
				m.bom.fieldIdx = clamp(m.bom.fieldIdx-1, 0, len(fields)-1)
			}
		case " ", "enter":
			if m.bom.fieldIdx >= 0 && m.bom.fieldIdx < len(fields) {
				nk := export.NormalizeBOMKey(fields[m.bom.fieldIdx].Name)
				ch := st[nk]
				ch.checked = !ch.checked
				if !ch.checked {
					ch.required = false
				}
				st[nk] = ch
			}
		case "*":
			if m.bom.fieldIdx >= 0 && m.bom.fieldIdx < len(fields) {
				nk := export.NormalizeBOMKey(fields[m.bom.fieldIdx].Name)
				ch := st[nk]
				if ch.checked {
					ch.required = !ch.required
					st[nk] = ch
				}
			}
		case "C":
			for _, f := range fields {
				nk := export.NormalizeBOMKey(f.Name)
				st[nk] = bomFieldChoice{checked: bom.IsCommonField(f.Name)}
			}
		case "a":
			for _, f := range fields {
				nk := export.NormalizeBOMKey(f.Name)
				st[nk] = bomFieldChoice{checked: true, required: st[nk].required}
			}
		case "n":
			for _, f := range fields {
				nk := export.NormalizeBOMKey(f.Name)
				st[nk] = bomFieldChoice{}
			}
		}

	case 3: // Results
		lines := m.bomResultLines()
		switch k {
		case "j", "down":
			if len(lines) > 0 {
				m.bom.resultRowIdx = clamp(m.bom.resultRowIdx+1, 0, len(lines)-1)
			}
		case "k", "up":
			if len(lines) > 0 {
				m.bom.resultRowIdx = clamp(m.bom.resultRowIdx-1, 0, len(lines)-1)
			}
		}
	}
	return nil
}

func (m *Model) bomResultLines() []string {
	if m.bom.result == nil {
		return nil
	}
	var lines []string
	for _, hr := range m.bom.result.Hosts {
		lines = append(lines, m.styles.SectionTitle.Render("Host: "+hr.Host))
		for _, cs := range m.bom.result.Categories {
			items := hr.Items[cs.Key]
			skip := hr.FilteredOut[cs.Key]
			lines = append(lines, fmt.Sprintf("  %s: %d kept, %d filtered", cs.Label, len(items), skip))
			for _, it := range items {
				var preview []string
				for fi, fn := range cs.Fields {
					if fi >= len(it.Values) || it.Values[fi] == "" {
						continue
					}
					preview = append(preview, fn+"="+it.Values[fi])
					if len(preview) >= 4 {
						break
					}
				}
				lines = append(lines, m.styles.Muted.Render("    • "+it.Name+": "+strings.Join(preview, ", ")))
			}
		}
		if len(hr.Errors) > 0 {
			for _, e := range hr.Errors {
				lines = append(lines, m.styles.ErrText.Render("    ! "+e))
			}
		}
		lines = append(lines, "")
	}
	return lines
}

func (m *Model) bomHints() string {
	if m.bom.searchFocused || m.bom.filterFocused {
		return joinHints(m.styles.hint("Enter/Esc", "apply"))
	}
	base := []string{
		m.styles.hint("Tab", "sub-tab"),
		m.styles.hint("Space", "toggle"),
		m.styles.hint("L", "load template"),
		m.styles.hint("c", "collect"),
		m.styles.hint("w/l", "save/load tpl"),
		m.styles.hint("e", "export .xlsx"),
	}
	switch m.bom.tab {
	case 0:
		base = append(base, m.styles.hint("t", "set template"), m.styles.hint("a/n", "all/none"))
	case 1:
		base = append(base, m.styles.hint("s", "scope"), m.styles.hint("f", "filter"), m.styles.hint("R", "req-all"))
	case 2:
		base = append(base, m.styles.hint("[/]", "cat"), m.styles.hint("/", "search"), m.styles.hint("*", "required"))
	}
	return joinHints(base...)
}

func (m *Model) viewBOM(w, h int) string {
	var tabs []string
	for i, name := range bomTabNames {
		if i == m.bom.tab {
			tabs = append(tabs, m.styles.TabActive.Render(name))
		} else {
			tabs = append(tabs, m.styles.TabInactive.Render(name))
		}
	}
	status := m.bom.status
	if m.bom.busy {
		status = m.spinner.View() + " " + m.bom.progress
	} else if m.bom.err != "" {
		status = m.styles.ErrText.Render(trunc(m.bom.err, max(20, w-40)))
	}
	header := strings.Join(tabs, " ") + "   " + m.styles.Muted.Render(trunc(status, max(16, w-48)))
	bodyH := max(6, h-2)

	var body string
	switch m.bom.tab {
	case 0: // Hosts
		hosts := m.session.Hosts()
		if len(hosts) == 0 {
			body = m.styles.Muted.Render("Connect to one or more BMCs on 1:Connect first.")
		} else {
			start, end := listWindow(m.bom.hostIdx, len(hosts), max(1, bodyH-3))
			var lines []string
			for i := start; i < end; i++ {
				hs := hosts[i]
				tplTag := ""
				if hs.Host == m.bom.templateHost {
					tplTag = " " + m.styles.BadgeInfo.Render("[TEMPLATE]")
				}
				state := m.styles.BadgeErr.Render("[OFF]")
				if hs.IsOnline {
					state = m.styles.BadgeOK.Render("[ON] ")
				}
				line := fmt.Sprintf("%s %s %s%s", renderCheckbox(m.bom.hostChecks[hs.Host]), state, hs.Host, tplTag)
				if i == m.bom.hostIdx {
					lines = append(lines, m.styles.ItemSelected.Render(padRight("▸ "+line, w-4)))
				} else {
					lines = append(lines, "  "+line)
				}
			}
			body = strings.Join(lines, "\n")
		}
	case 1: // Categories
		var lines []string
		if m.bom.filterFocused {
			lines = append(lines, "Filter: "+m.bom.filterInput.View())
		}
		start, end := listWindow(m.bom.catIdx, len(redfish.ComponentCategories), max(1, bodyH-4))
		for i := start; i < end; i++ {
			cat := redfish.ComponentCategories[i]
			scope := m.bom.catScope[i]
			if scope == "" {
				scope = "all"
			}
			req := ""
			if m.bom.catRequireAll[i] {
				req = " [REQ-ALL]"
			}
			flt := m.bom.catItemFilter[i]
			if flt != "" {
				flt = " filter:" + flt
			}
			line := fmt.Sprintf("%s %-16s scope:%-4s%s%s", renderCheckbox(m.bom.catChecks[i]), trunc(cat.Label, 16), scope, req, flt)
			if i == m.bom.catIdx {
				lines = append(lines, m.styles.ItemSelected.Render(padRight("▸ "+line, w-4)))
			} else {
				lines = append(lines, "  "+line)
			}
		}
		body = strings.Join(lines, "\n")
	case 2: // Fields
		cat := redfish.ComponentCategories[m.bom.activeCat]
		st := m.bom.fieldState[cat.Key]
		fields := m.filteredBOMFields()
		var lines []string
		lines = append(lines, fmt.Sprintf("Category: %s   Search: %s", m.styles.BadgeInfo.Render(cat.Label), m.bom.searchInput.View()))
		if len(fields) == 0 {
			lines = append(lines, m.styles.Muted.Render("No fields match filter."))
		} else {
			start, end := listWindow(m.bom.fieldIdx, len(fields), max(1, bodyH-5))
			for i := start; i < end; i++ {
				f := fields[i]
				ch := st[export.NormalizeBOMKey(f.Name)]
				req := ""
				if ch.required {
					req = " " + m.styles.BadgeWarn.Render("[REQ]")
				}
				sample := ""
				if f.Sample != "" {
					sample = "  " + m.styles.Muted.Render("e.g. "+trunc(f.Sample, max(10, w-48)))
				}
				line := fmt.Sprintf("%s %s%s%s", renderCheckbox(ch.checked), trunc(f.Name, 28), req, sample)
				if i == m.bom.fieldIdx {
					lines = append(lines, m.styles.ItemSelected.Render(padRight("▸ "+line, w-4)))
				} else {
					lines = append(lines, "  "+line)
				}
			}
		}
		body = strings.Join(lines, "\n")
	case 3: // Results
		lines := m.bomResultLines()
		if len(lines) == 0 {
			body = m.styles.Muted.Render("No BOM collected yet. Press c to collect across selected hosts.")
		} else {
			start, end := listWindow(m.bom.resultRowIdx, len(lines), max(1, bodyH-3))
			body = strings.Join(lines[start:end], "\n")
		}
	}

	pane := m.styles.renderPane("BOM Collector · "+bomTabNames[m.bom.tab], body, w, bodyH, m.focusPane == FocusMain)
	return lipgloss.JoinVertical(lipgloss.Left, header, pane)
}
