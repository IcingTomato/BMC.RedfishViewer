package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/export"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/ui/metro"
)

var commonBomCategories = map[string]bool{
	"system":   true,
	"cpu":      true,
	"gpu":      true,
	"memory":   true,
	"storage":  true,
	"network":  true,
	"pcie":     true,
	"bios":     true,
	"power":    true,
	"firmware": true,
}

var commonBomFieldNames = map[string]bool{
	"id":                             true,
	"name":                           true,
	"manufacturer":                   true,
	"model":                          true,
	"partnumber":                     true,
	"serialnumber":                   true,
	"sku":                            true,
	"assettag":                       true,
	"firmwareversion":                true,
	"biosversion":                    true,
	"version":                        true,
	"capacity":                       true,
	"capacitymib":                    true,
	"capacitybytes":                  true,
	"memorysize":                     true,
	"memorydevicetype":               true,
	"speed":                          true,
	"maxspeed":                       true,
	"operatingspeed":                 true,
	"operatingspeedmhz":              true,
	"totalsystemmemorygib":           true,
	"totalcores":                     true,
	"totalthreads":                   true,
	"processortype":                  true,
	"socket":                         true,
	"protocol":                       true,
	"mediatype":                      true,
	"macaddress":                     true,
	"speedmbps":                      true,
	"powercapacitywatts":             true,
	"statushealth":                   true,
	"statusstate":                    true,
	"product":                        true,
	"vendor":                         true,
}

var defaultBomFieldLabels = []string{
	"ID",
	"Name",
	"Manufacturer",
	"Model",
	"Part Number",
	"Serial Number",
	"SKU",
	"Asset Tag",
	"Firmware Version",
	"BiosVersion",
	"Version",
	"Capacity",
	"Memory Size",
	"Total Cores",
	"Total Threads",
	"MAC Address",
	"Status.Health",
	"Status.State",
}

func normalizeBomKey(s string) string {
	return export.NormalizeBOMKey(s)
}

func extractBomItemProps(it redfish.ComponentItem) (exact, norm map[string]string) {
	exact = make(map[string]string)
	norm = make(map[string]string)
	addProp := func(k, v string) {
		if _, ok := exact[k]; !ok || exact[k] == "" {
			exact[k] = v
		}
		nk := normalizeBomKey(k)
		if _, ok := norm[nk]; !ok || norm[nk] == "" {
			norm[nk] = v
		}
	}
	for _, pr := range it.AllProperties() {
		addProp(pr.Name, pr.Value)
	}
	if it.IsGPU() && it.Metrics != nil {
		for _, pr := range it.MetricsProperties() {
			addProp("Metrics."+pr.Name, pr.Value)
		}
	}
	return exact, norm
}

func (a *App) bomCategoryFieldConfig(catIdx int) (fields []string, requireAll bool, reqMap map[string]bool) {
	cat := redfish.ComponentCategories[catIdx]
	requireAll = a.bomCatRequireAll[catIdx].Value
	for _, fe := range a.bomFieldList[cat.Key] {
		if fe.Checked.Value {
			fields = append(fields, fe.Name)
			if fe.Required {
				if reqMap == nil {
					reqMap = make(map[string]bool)
				}
				reqMap[normalizeBomKey(fe.Name)] = true
			}
		}
	}
	return fields, requireAll, reqMap
}

func bomItemSourceTag(it redfish.ComponentItem) string {
	if id := strings.TrimSpace(redfish.GetString(it.Data, "Id")); id != "" {
		return id
	}
	if u := strings.TrimRight(strings.TrimSpace(it.URL), "/"); u != "" {
		if idx := strings.LastIndex(u, "/"); idx >= 0 && idx+1 < len(u) {
			return u[idx+1:]
		}
	}
	return it.Name()
}

func bomItemLabel(it redfish.ComponentItem) string {
	if it.IsGPU() {
		if id := strings.TrimSpace(redfish.GetString(it.Data, "Id")); id != "" {
			return "GPU Memory · " + id
		}
		return it.Name()
	}
	id := strings.TrimSpace(redfish.GetString(it.Data, "Id"))
	rawName := strings.TrimSpace(redfish.GetString(it.Data, "Name"))
	if id != "" && rawName != "" && !strings.EqualFold(id, rawName) {
		switch strings.ToLower(rawName) {
		case "processor", "dimm slot", "power", "powersubsystem", "powersubsytem":
			return id
		}
		if strings.EqualFold(id, "Self") || strings.Contains(strings.ToLower(id), "hgx") ||
			strings.EqualFold(rawName, "Manager") || strings.EqualFold(rawName, "System") {
			return id + " (" + rawName + ")"
		}
	}
	return it.Name()
}

func (a *App) syncBomFieldStateFromList(catKey string) {
	list, ok := a.bomFieldList[catKey]
	if !ok || len(list) == 0 {
		return
	}
	if a.bomFieldState == nil {
		a.bomFieldState = make(map[string]map[string]bomFieldChoice)
	}
	st, ok := a.bomFieldState[catKey]
	if !ok {
		st = make(map[string]bomFieldChoice, len(list))
		a.bomFieldState[catKey] = st
	}
	for _, fe := range list {
		nk := normalizeBomKey(fe.Name)
		st[nk] = bomFieldChoice{
			Checked:  fe.Checked.Value,
			Required: fe.Checked.Value && fe.Required,
		}
	}
}

func (a *App) rebuildBomCategoryFields(catIdx int) {
	if catIdx < 0 || catIdx >= len(redfish.ComponentCategories) {
		return
	}
	cat := redfish.ComponentCategories[catIdx]
	a.syncBomFieldStateFromList(cat.Key)

	snaps := a.bomTemplateItems[cat.Key]
	if len(snaps) == 0 {
		return
	}

	scope := a.bomCatScope[catIdx]
	itemFilter := a.bomCatItemFilter[catIdx]
	matching := make([]bomTemplateItem, 0, len(snaps))
	for _, it := range snaps {
		if export.MatchesBOMScope(scope, itemFilter, it.URL, it.ID, it.Name) {
			matching = append(matching, it)
		}
	}
	// Host (non-HGX) items always precede HGX items so Self values never get buried.
	sort.SliceStable(matching, func(i, j int) bool {
		if matching[i].IsHGX != matching[j].IsHGX {
			return !matching[i].IsHGX
		}
		return false
	})

	type samplePair struct {
		val string
		src string
	}
	type fieldAgg struct {
		seenVal map[string]bool
		pairs   []samplePair
		present int
	}
	aggs := make(map[string]*fieldAgg)
	for _, it := range matching {
		seenInItem := make(map[string]bool)
		for _, pr := range it.CleanProps {
			fa, ok := aggs[pr.Name]
			if !ok {
				fa = &fieldAgg{seenVal: make(map[string]bool)}
				aggs[pr.Name] = fa
			}
			v := strings.TrimSpace(pr.Value)
			if v == "" {
				continue
			}
			if !seenInItem[pr.Name] {
				seenInItem[pr.Name] = true
				fa.present++
			}
			if !fa.seenVal[v] {
				fa.seenVal[v] = true
				fa.pairs = append(fa.pairs, samplePair{val: v, src: it.Label})
			}
		}
	}

	keys := make([]string, 0, len(aggs))
	for k := range aggs {
		keys = append(keys, k)
	}

	saved := a.bomFieldState[cat.Key]
	entries := make([]bomFieldEntry, 0, len(keys))
	for _, k := range keys {
		fa := aggs[k]
		var sample string
		switch len(fa.pairs) {
		case 0:
			sample = ""
		case 1:
			p := fa.pairs[0]
			if len(matching) > 1 && fa.present < len(matching) && p.src != "" {
				sample = fmt.Sprintf("%s [%s]", p.val, p.src)
			} else {
				sample = p.val
			}
		default:
			limit := min(3, len(fa.pairs))
			parts := make([]string, 0, limit)
			for i := 0; i < limit; i++ {
				p := fa.pairs[i]
				if p.src != "" {
					parts = append(parts, fmt.Sprintf("%s [%s]", p.val, p.src))
				} else {
					parts = append(parts, p.val)
				}
			}
			sample = strings.Join(parts, " | ")
			if len(fa.pairs) > limit {
				sample += fmt.Sprintf(" (+%d)", len(fa.pairs)-limit)
			}
		}

		var sb strings.Builder
		sb.WriteString(k)
		for _, p := range fa.pairs {
			sb.WriteByte(' ')
			sb.WriteString(p.val)
			if p.src != "" {
				sb.WriteByte(' ')
				sb.WriteString(p.src)
			}
		}

		checked := isCommonBomField(k)
		required := false
		if saved != nil {
			if ch, ok := saved[normalizeBomKey(k)]; ok {
				checked = ch.Checked
				required = ch.Checked && ch.Required
			}
		}
		entries = append(entries, bomFieldEntry{
			Name:       k,
			Sample:     sample,
			SearchBlob: strings.ToLower(sb.String()),
			Checked:    widget.Bool{Value: checked},
			Required:   required,
		})
	}

	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Checked.Value != entries[j].Checked.Value {
			return entries[i].Checked.Value
		}
		ci := isCommonBomField(entries[i].Name)
		cj := isCommonBomField(entries[j].Name)
		if ci != cj {
			return ci
		}
		return entries[i].Name < entries[j].Name
	})
	a.bomFieldList[cat.Key] = entries
}

func (a *App) countBomTemplateMatches(catIdx int) (matched, total int) {
	cat := redfish.ComponentCategories[catIdx]
	tplItems := a.bomTemplateItems[cat.Key]
	if len(tplItems) == 0 {
		return 0, 0
	}
	scope := a.bomCatScope[catIdx]
	itemFilter := a.bomCatItemFilter[catIdx]
	fields, requireAll, reqMap := a.bomCategoryFieldConfig(catIdx)
	for _, it := range tplItems {
		if !export.MatchesBOMScope(scope, itemFilter, it.URL, it.ID, it.Name) {
			continue
		}
		total++
		if _, keep := export.EvalBOMRow(it.Exact, it.Norm, fields, requireAll, reqMap); keep {
			matched++
		}
	}
	return matched, total
}

func isCommonBomField(name string) bool {
	return commonBomFieldNames[normalizeBomKey(name)]
}

func isNoisyBomField(name, sample string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if strings.Contains(low, "@odata.") || strings.Contains(low, "@redfish.") {
		return true
	}
	if strings.HasPrefix(low, "actions.") || strings.HasPrefix(low, "links.") {
		return true
	}
	if strings.HasPrefix(strings.TrimSpace(sample), "/redfish/v1/") {
		return true
	}
	return false
}

func (a *App) setDefaultBomFields() {
	for _, cat := range redfish.ComponentCategories {
		if len(a.bomFieldList[cat.Key]) > 0 {
			continue
		}
		entries := make([]bomFieldEntry, 0, len(defaultBomFieldLabels))
		for _, lbl := range defaultBomFieldLabels {
			entries = append(entries, bomFieldEntry{
				Name:    lbl,
				Checked: widget.Bool{Value: true},
			})
		}
		a.bomFieldList[cat.Key] = entries
	}
}

func (a *App) setCommonBomCategories() {
	for i, cat := range redfish.ComponentCategories {
		a.bomCatChecks[i].Value = commonBomCategories[cat.Key]
	}
	a.ensureActiveBomCategory()
}

func (a *App) ensureActiveBomCategory() {
	if a.bomActiveCat >= 0 && a.bomActiveCat < len(a.bomCatChecks) && a.bomCatChecks[a.bomActiveCat].Value {
		return
	}
	for i := range a.bomCatChecks {
		if a.bomCatChecks[i].Value {
			a.bomActiveCat = i
			return
		}
	}
	a.bomActiveCat = 0
}

func (a *App) selectedBomCategories() []redfish.ComponentCategory {
	var out []redfish.ComponentCategory
	for i, cat := range redfish.ComponentCategories {
		if a.bomCatChecks[i].Value {
			out = append(out, cat)
		}
	}
	return out
}

func (a *App) syncBomHostWidgets(hosts []*redfish.HostSession) {
	if a.bomHostChecks == nil {
		a.bomHostChecks = make(map[string]*widget.Bool)
	}
	if len(a.bomHostTplBtns) != len(hosts) {
		a.bomHostTplBtns = make([]widget.Clickable, len(hosts))
	}
	firstOnline := ""
	tplStillValid := false
	for _, h := range hosts {
		if h == nil {
			continue
		}
		if _, ok := a.bomHostChecks[h.Host]; !ok {
			a.bomHostChecks[h.Host] = &widget.Bool{Value: h.IsOnline}
		}
		if h.IsOnline && firstOnline == "" {
			firstOnline = h.Host
		}
		if h.IsOnline && h.Host == a.bomTemplateHost {
			tplStillValid = true
		}
	}
	if !tplStillValid {
		a.bomTemplateHost = firstOnline
	}
}

func (a *App) findHostSession(hostName string) *redfish.HostSession {
	for _, h := range a.session.Hosts() {
		if h != nil && h.IsOnline && h.Host == hostName {
			return h
		}
	}
	return nil
}

func (a *App) loadBomTemplateFields() {
	tpl := a.findHostSession(a.bomTemplateHost)
	if tpl == nil || tpl.Client == nil {
		a.mu.Lock()
		a.bomErr = "Select an online template host first."
		a.mu.Unlock()
		return
	}
	cats := a.selectedBomCategories()
	if len(cats) == 0 {
		a.mu.Lock()
		a.bomErr = "Check at least one component category."
		a.mu.Unlock()
		return
	}

	a.mu.Lock()
	if a.bomCancel != nil {
		a.bomCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.bomCancel = cancel
	a.bomBusy = true
	a.bomErr = ""
	a.bomProgress = fmt.Sprintf("Inspecting template %s (0/%d)…", tpl.Host, len(cats))
	a.bomStatus = "Loading template fields…"
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.bomCancel = nil
			a.bomBusy = false
			a.bomProgress = ""
			a.mu.Unlock()
			a.wake()
		}()

		svc := redfish.NewService(tpl.Client)
		tplSnapshots := make(map[string][]bomTemplateItem, len(cats))
		var errs []string

		for i, cat := range cats {
			if err := ctx.Err(); err != nil {
				return
			}
			a.mu.Lock()
			a.bomProgress = fmt.Sprintf("Inspecting %s: %s (%d/%d)…", tpl.Host, cat.Label, i+1, len(cats))
			a.mu.Unlock()
			a.wake()

			res, err := svc.GetComponent(ctx, cat.Key, 0)
			if err != nil {
				errs = append(errs, cat.Label+": "+err.Error())
				continue
			}
			snapshots := make([]bomTemplateItem, 0, len(res.Items))
			for _, it := range res.Items {
				exact, norm := extractBomItemProps(it)
				var cleanProps []redfish.PropertyRow
				for _, pr := range it.AllProperties() {
					if isNoisyBomField(pr.Name, pr.Value) {
						continue
					}
					cleanProps = append(cleanProps, pr)
				}
				if it.IsGPU() && it.Metrics != nil {
					for _, pr := range it.MetricsProperties() {
						cleanProps = append(cleanProps, redfish.PropertyRow{
							Name:  "Metrics." + pr.Name,
							Value: pr.Value,
						})
					}
				}
				id := redfish.GetString(it.Data, "Id")
				name := it.Name()
				snapshots = append(snapshots, bomTemplateItem{
					URL:        it.URL,
					ID:         id,
					Name:       name,
					Label:      bomItemSourceTag(it),
					IsHGX:      export.IsHGXItem(it.URL, id, name),
					Exact:      exact,
					Norm:       norm,
					CleanProps: cleanProps,
				})
			}
			sort.SliceStable(snapshots, func(a, b int) bool {
				if snapshots[a].IsHGX != snapshots[b].IsHGX {
					return !snapshots[a].IsHGX
				}
				return false
			})
			tplSnapshots[cat.Key] = snapshots
		}

		a.postUI(func() {
			for k, snaps := range tplSnapshots {
				a.bomTemplateItems[k] = snaps
			}
			for i, cat := range redfish.ComponentCategories {
				if _, ok := tplSnapshots[cat.Key]; ok {
					a.rebuildBomCategoryFields(i)
				}
			}
			a.bomTab = 0
			a.ensureActiveBomCategory()
			a.mu.Lock()
			if len(errs) > 0 {
				a.bomErr = strings.Join(errs, "; ")
			}
			a.bomStatus = fmt.Sprintf("Loaded template fields from %s for %d categories.", tpl.Host, len(tplSnapshots))
			a.mu.Unlock()
		})
	}()
}

func (a *App) buildBomSpec() export.BOMSpec {
	if a.bomItemFilterForCat >= 0 && a.bomItemFilterForCat < len(a.bomCatItemFilter) {
		a.bomCatItemFilter[a.bomItemFilterForCat] = a.bomItemFilterEd.Text()
	}
	spec := export.BOMSpec{
		Categories:     make([]string, 0),
		Fields:         make(map[string][]string),
		RequireAll:     make(map[string]bool),
		RequiredFields: make(map[string][]string),
		Scope:          make(map[string]string),
		ItemFilter:     make(map[string]string),
	}
	for i, cat := range redfish.ComponentCategories {
		if !a.bomCatChecks[i].Value {
			continue
		}
		spec.Categories = append(spec.Categories, cat.Key)
		var fields []string
		var reqFields []string
		for _, fe := range a.bomFieldList[cat.Key] {
			if fe.Checked.Value {
				fields = append(fields, fe.Name)
				if fe.Required {
					reqFields = append(reqFields, fe.Name)
				}
			}
		}
		spec.Fields[cat.Key] = fields
		if a.bomCatRequireAll[i].Value {
			spec.RequireAll[cat.Key] = true
		}
		if len(reqFields) > 0 {
			spec.RequiredFields[cat.Key] = reqFields
		}
		if sc := strings.TrimSpace(a.bomCatScope[i]); sc != "" {
			spec.Scope[cat.Key] = sc
		}
		if fl := strings.TrimSpace(a.bomCatItemFilter[i]); fl != "" {
			spec.ItemFilter[cat.Key] = fl
		}
	}
	return spec
}

func (a *App) saveBomTemplate() {
	spec := a.buildBomSpec()
	raw, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		a.mu.Lock()
		a.bomErr = err.Error()
		a.mu.Unlock()
		return
	}
	a.exportBinaryFile("Save BOM Template", "bom_template", ".json", raw, func(msg string) {
		a.mu.Lock()
		a.bomStatus = msg
		a.mu.Unlock()
	})
}

func (a *App) loadBomTemplateFile() {
	a.pickOpenFile("Load BOM Template", []string{".json"}, func(p string) {
		raw, err := os.ReadFile(p)
		if err != nil {
			a.mu.Lock()
			a.bomErr = err.Error()
			a.mu.Unlock()
			return
		}
		var spec export.BOMSpec
		if err := json.Unmarshal(raw, &spec); err != nil {
			a.mu.Lock()
			a.bomErr = "Invalid BOM template JSON: " + err.Error()
			a.mu.Unlock()
			return
		}
		a.postUI(func() {
			catSet := make(map[string]bool, len(spec.Categories))
			for _, c := range spec.Categories {
				catSet[c] = true
			}
			for i, cat := range redfish.ComponentCategories {
				a.bomCatChecks[i].Value = catSet[cat.Key]
				a.bomCatRequireAll[i].Value = spec.RequireAll[cat.Key]
				a.bomCatScope[i] = strings.ToLower(strings.TrimSpace(spec.Scope[cat.Key]))
				if a.bomCatScope[i] == "all" {
					a.bomCatScope[i] = ""
				}
				a.bomCatItemFilter[i] = spec.ItemFilter[cat.Key]
			}
			a.bomItemFilterForCat = -1
			for catKey, wanted := range spec.Fields {
				wantSet := make(map[string]bool, len(wanted))
				wantNorm := make(map[string]bool, len(wanted))
				for _, f := range wanted {
					wantSet[f] = true
					wantNorm[normalizeBomKey(f)] = true
				}
				reqSet := make(map[string]bool)
				for _, rf := range spec.RequiredFields[catKey] {
					reqSet[normalizeBomKey(rf)] = true
				}
				if a.bomFieldState == nil {
					a.bomFieldState = make(map[string]map[string]bomFieldChoice)
				}
				st := make(map[string]bomFieldChoice, len(wanted))
				existing := a.bomFieldList[catKey]
				seen := make(map[string]bool, len(existing))
				for i := range existing {
					seen[existing[i].Name] = true
					nk := normalizeBomKey(existing[i].Name)
					checked := wantSet[existing[i].Name] || wantNorm[nk]
					req := checked && reqSet[nk]
					existing[i].Checked.Value = checked
					existing[i].Required = req
					st[nk] = bomFieldChoice{Checked: checked, Required: req}
				}
				for _, f := range wanted {
					nk := normalizeBomKey(f)
					if !seen[f] {
						req := reqSet[nk]
						existing = append(existing, bomFieldEntry{
							Name:     f,
							Checked:  widget.Bool{Value: true},
							Required: req,
						})
						st[nk] = bomFieldChoice{Checked: true, Required: req}
					}
				}
				a.bomFieldList[catKey] = existing
				a.bomFieldState[catKey] = st
			}
			for i, cat := range redfish.ComponentCategories {
				if len(a.bomTemplateItems[cat.Key]) > 0 {
					a.rebuildBomCategoryFields(i)
				}
			}
			a.ensureActiveBomCategory()
			a.mu.Lock()
			a.bomErr = ""
			a.bomStatus = fmt.Sprintf("Loaded template: %d categories", len(spec.Categories))
			a.mu.Unlock()
		})
	})
}

func (a *App) startBomCollect() {
	hosts := a.session.Hosts()
	var targets []*redfish.HostSession
	for _, h := range hosts {
		if h == nil || !h.IsOnline || h.Client == nil {
			continue
		}
		if cb, ok := a.bomHostChecks[h.Host]; ok && cb.Value {
			targets = append(targets, h)
		}
	}
	if len(targets) == 0 {
		a.mu.Lock()
		a.bomErr = "Check at least one online target host."
		a.mu.Unlock()
		return
	}
	cats := a.selectedBomCategories()
	if len(cats) == 0 {
		a.mu.Lock()
		a.bomErr = "Check at least one component category."
		a.mu.Unlock()
		return
	}

	if a.bomItemFilterForCat >= 0 && a.bomItemFilterForCat < len(a.bomCatItemFilter) {
		a.bomCatItemFilter[a.bomItemFilterForCat] = a.bomItemFilterEd.Text()
	}

	type catFilterSnapshot struct {
		requireAll bool
		reqSet     map[string]bool
		scope      string
		itemFilter string
	}
	catSpecs := make([]export.BOMCategorySpec, 0, len(cats))
	catFilters := make([]catFilterSnapshot, 0, len(cats))
	for i, cat := range redfish.ComponentCategories {
		if !a.bomCatChecks[i].Value {
			continue
		}
		fields, requireAll, reqMap := a.bomCategoryFieldConfig(i)
		// Fallback to common human-readable BOM fields if user unchecked all for this category.
		if len(fields) == 0 {
			fields = []string{"ID", "Name", "Manufacturer", "Model", "Part Number", "Serial Number", "SKU", "Firmware Version", "BiosVersion", "Capacity", "Total Cores", "MAC Address", "Status.Health"}
			requireAll = false
			reqMap = nil
		}
		catSpecs = append(catSpecs, export.BOMCategorySpec{
			Key:    cat.Key,
			Label:  cat.Label,
			Fields: fields,
		})
		catFilters = append(catFilters, catFilterSnapshot{
			requireAll: requireAll,
			reqSet:     reqMap,
			scope:      a.bomCatScope[i],
			itemFilter: a.bomCatItemFilter[i],
		})
	}

	workers := 4
	if targets[0].Client.Settings.Workers > 0 {
		workers = min(8, targets[0].Client.Settings.Workers)
	}
	if workers > len(targets) {
		workers = len(targets)
	}
	tplHost := a.bomTemplateHost

	a.mu.Lock()
	if a.bomCancel != nil {
		a.bomCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.bomCancel = cancel
	a.bomBusy = true
	a.bomErr = ""
	a.bomProgress = fmt.Sprintf("Collecting 0/%d hosts…", len(targets))
	a.bomStatus = "Collecting BOM across selected hosts…"
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.bomCancel = nil
			a.bomBusy = false
			a.bomProgress = ""
			a.mu.Unlock()
			a.wake()
		}()

		results := make([]export.BOMHostResult, len(targets))
		var done int32
		ch := make(chan int, len(targets))
		for i := range targets {
			ch <- i
		}
		close(ch)

		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range ch {
					if ctx.Err() != nil {
						return
					}
					hs := targets[idx]
					svc := redfish.NewService(hs.Client)
					hr := export.BOMHostResult{
						Host:        hs.Host,
						Items:       make(map[string][]export.BOMItem, len(catSpecs)),
						FilteredOut: make(map[string]int, len(catSpecs)),
					}
					for ci, cs := range catSpecs {
						if ctx.Err() != nil {
							return
						}
						cres, err := svc.GetComponent(ctx, cs.Key, 0)
						if err != nil {
							hr.Errors = append(hr.Errors, cs.Label+": "+err.Error())
							continue
						}
						hr.Errors = append(hr.Errors, cres.Errors...)
						sort.SliceStable(cres.Items, func(i, j int) bool {
							ih := export.IsHGXItem(cres.Items[i].URL, redfish.GetString(cres.Items[i].Data, "Id"), cres.Items[i].Name())
							jh := export.IsHGXItem(cres.Items[j].URL, redfish.GetString(cres.Items[j].Data, "Id"), cres.Items[j].Name())
							if ih != jh {
								return !ih
							}
							return false
						})
						flt := catFilters[ci]
						items := make([]export.BOMItem, 0, len(cres.Items))
						filtered := 0
						for _, it := range cres.Items {
							id := redfish.GetString(it.Data, "Id")
							name := it.Name()
							if !export.MatchesBOMScope(flt.scope, flt.itemFilter, it.URL, id, name) {
								filtered++
								continue
							}
							exact, norm := extractBomItemProps(it)
							vals, keep := export.EvalBOMRow(exact, norm, cs.Fields, flt.requireAll, flt.reqSet)
							if !keep {
								filtered++
								continue
							}
							items = append(items, export.BOMItem{
								Name:   bomItemLabel(it),
								Values: vals,
							})
						}
						hr.Items[cs.Key] = items
						hr.FilteredOut[cs.Key] = filtered
					}
					results[idx] = hr
					n := atomic.AddInt32(&done, 1)
					a.mu.Lock()
					a.bomProgress = fmt.Sprintf("Collecting %d/%d hosts (%s)…", n, len(targets), hs.Host)
					a.mu.Unlock()
					a.wake()
				}
			}()
		}
		wg.Wait()
		if ctx.Err() != nil {
			a.mu.Lock()
			a.bomStatus = "BOM collection canceled."
			a.mu.Unlock()
			return
		}

		final := &export.BOMResult{
			TemplateHost: tplHost,
			Categories:   catSpecs,
			Hosts:        results,
		}
		a.mu.Lock()
		a.bomResult = final
		a.bomTab = 1
		a.bomStatus = fmt.Sprintf("Collected BOM from %d hosts across %d categories. Click Export .xlsx.", len(targets), len(catSpecs))
		a.mu.Unlock()
	}()
}

func (a *App) exportBomXLSX() {
	a.mu.Lock()
	res := a.bomResult
	a.mu.Unlock()
	if res == nil {
		a.mu.Lock()
		a.bomErr = "Collect BOM data before exporting."
		a.mu.Unlock()
		return
	}
	data, err := export.FormatBOMXLSX(*res)
	if err != nil {
		a.mu.Lock()
		a.bomErr = "Failed to generate Excel workbook: " + err.Error()
		a.mu.Unlock()
		return
	}
	name := fmt.Sprintf("bmc_bom_%s", time.Now().Format("20060102_150405"))
	a.exportBinaryFile("Export BOM Excel Workbook", name, ".xlsx", data, func(msg string) {
		a.mu.Lock()
		a.bomStatus = msg
		a.mu.Unlock()
	})
}

func (a *App) layoutBomPage(gtx layout.Context) layout.Dimensions {
	hosts := a.session.Hosts()
	a.syncBomHostWidgets(hosts)

	// Process all body clicks BEFORE layout.
	if a.bomHostsAllBtn.Clicked(gtx) {
		for _, h := range hosts {
			if h != nil && h.IsOnline {
				a.bomHostChecks[h.Host].Value = true
			}
		}
	}
	if a.bomHostsNoneBtn.Clicked(gtx) {
		for _, cb := range a.bomHostChecks {
			cb.Value = false
		}
	}
	for i := range a.bomHostTplBtns {
		if a.bomHostTplBtns[i].Clicked(gtx) && i < len(hosts) && hosts[i] != nil && hosts[i].IsOnline {
			a.bomTemplateHost = hosts[i].Host
			a.bomHostChecks[hosts[i].Host].Value = true
		}
	}
	if a.bomCatsCommonBtn.Clicked(gtx) {
		a.setCommonBomCategories()
	}
	if a.bomCatsAllBtn.Clicked(gtx) {
		for i := range a.bomCatChecks {
			a.bomCatChecks[i].Value = true
		}
		a.ensureActiveBomCategory()
	}
	if a.bomCatsNoneBtn.Clicked(gtx) {
		for i := range a.bomCatChecks {
			a.bomCatChecks[i].Value = false
		}
	}
	if a.bomTabFieldsBtn.Clicked(gtx) {
		a.bomTab = 0
	}
	if a.bomTabResultBtn.Clicked(gtx) {
		a.bomTab = 1
	}
	if a.bomLoadTplBodyBtn.Clicked(gtx) {
		a.loadBomTemplateFields()
	}
	if a.bomExportBodyBtn.Clicked(gtx) {
		a.exportBomXLSX()
	}
	for i := range a.bomCatPillBtns {
		if a.bomCatPillBtns[i].Clicked(gtx) {
			if a.bomItemFilterForCat >= 0 && a.bomItemFilterForCat < len(a.bomCatItemFilter) {
				a.bomCatItemFilter[a.bomItemFilterForCat] = a.bomItemFilterEd.Text()
			}
			a.bomActiveCat = i
		}
	}
	prevCat := a.bomItemFilterForCat
	a.ensureActiveBomCategory()
	if prevCat != a.bomActiveCat {
		if prevCat >= 0 && prevCat < len(a.bomCatItemFilter) {
			a.bomCatItemFilter[prevCat] = a.bomItemFilterEd.Text()
		}
		a.bomItemFilterEd.SetText(a.bomCatItemFilter[a.bomActiveCat])
		a.bomItemFilterForCat = a.bomActiveCat
	} else {
		curFilter := a.bomItemFilterEd.Text()
		if curFilter != a.bomCatItemFilter[a.bomActiveCat] {
			a.bomCatItemFilter[a.bomActiveCat] = curFilter
			a.rebuildBomCategoryFields(a.bomActiveCat)
		}
	}
	if a.bomScopeAllBtn.Clicked(gtx) {
		a.bomCatScope[a.bomActiveCat] = ""
		a.rebuildBomCategoryFields(a.bomActiveCat)
	}
	if a.bomScopeHostBtn.Clicked(gtx) {
		a.bomCatScope[a.bomActiveCat] = "host"
		a.rebuildBomCategoryFields(a.bomActiveCat)
	}
	if a.bomScopeHgxBtn.Clicked(gtx) {
		a.bomCatScope[a.bomActiveCat] = "hgx"
		a.rebuildBomCategoryFields(a.bomActiveCat)
	}
	activeCat := redfish.ComponentCategories[a.bomActiveCat]
	if a.bomFieldsCommonBtn.Clicked(gtx) {
		if list, ok := a.bomFieldList[activeCat.Key]; ok {
			for i := range list {
				list[i].Checked.Value = isCommonBomField(list[i].Name)
				if !list[i].Checked.Value {
					list[i].Required = false
				}
			}
			a.syncBomFieldStateFromList(activeCat.Key)
		}
	}
	if a.bomFieldsAllBtn.Clicked(gtx) {
		if list, ok := a.bomFieldList[activeCat.Key]; ok {
			for i := range list {
				list[i].Checked.Value = true
			}
			a.syncBomFieldStateFromList(activeCat.Key)
		}
	}
	if a.bomFieldsNoneBtn.Clicked(gtx) {
		if list, ok := a.bomFieldList[activeCat.Key]; ok {
			for i := range list {
				list[i].Checked.Value = false
				list[i].Required = false
			}
			a.syncBomFieldStateFromList(activeCat.Key)
		}
	}
	if list, ok := a.bomFieldList[activeCat.Key]; ok {
		changed := false
		for i := range list {
			if list[i].ReqBtn.Clicked(gtx) {
				list[i].Required = !list[i].Required
				if list[i].Required {
					list[i].Checked.Value = true
				}
				changed = true
			}
			if !list[i].Checked.Value && list[i].Required {
				list[i].Required = false
				changed = true
			}
		}
		if changed {
			a.syncBomFieldStateFromList(activeCat.Key)
		}
	}

	a.mu.Lock()
	busy := a.bomBusy
	status := a.bomStatus
	prog := a.bomProgress
	errMsg := a.bomErr
	result := a.bomResult
	a.mu.Unlock()

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		// Column 2: Target Hosts + Component Categories checkboxes
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.middleListPane(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					// Section 1: Target Hosts
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(12), Top: unit.Dp(12), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Label(a.theme.Mat, unit.Sp(12), "Target Hosts")
									lbl.Font = a.theme.Font(font.SemiBold)
									lbl.Color = metro.FgPrimary
									return lbl.Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(4)}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return metro.Button(gtx, a.theme, &a.bomHostsAllBtn, "All", metro.BtnNeutral)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return metro.Button(gtx, a.theme, &a.bomHostsNoneBtn, "None", metro.BtnNeutral)
										}),
									)
								}),
							)
						})
					}),
					layout.Flexed(0.46, func(gtx layout.Context) layout.Dimensions {
						if len(hosts) == 0 {
							return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(12), Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(11.5), "Connect to BMCs on the Hosts page first.")
								lbl.Color = metro.FgMuted
								return lbl.Layout(gtx)
							})
						}
						return material.List(a.theme.Mat, &a.bomHostList).Layout(gtx, len(hosts), func(gtx layout.Context, i int) layout.Dimensions {
							h := hosts[i]
							if h == nil {
								return layout.Dimensions{}
							}
							cb := a.bomHostChecks[h.Host]
							isTpl := h.Host == a.bomTemplateHost
							return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(10), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(6)}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										if !h.IsOnline {
											gtx = gtx.Disabled()
										}
										return metro.Checkbox(gtx, a.theme, cb, h.Host)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if !h.IsOnline {
											return layout.Dimensions{}
										}
										btn := &a.bomHostTplBtns[i]
										return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											if btn.Hovered() {
												pointer.CursorPointer.Add(gtx.Ops)
											}
											fg := metro.FgMuted
											bg := metro.BgSurface
											label := "Use"
											if isTpl {
												fg = metro.FgOnTeal
												bg = metro.Accent
												label = "Tpl"
											}
											return metro.Badge(gtx, a.theme, label, fg, bg)
										})
									}),
								)
							})
						})
					}),
					layout.Rigid(metro.Hairline),
					// Section 2: Component Categories
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(12), Top: unit.Dp(10), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Label(a.theme.Mat, unit.Sp(12), "Categories")
									lbl.Font = a.theme.Font(font.SemiBold)
									lbl.Color = metro.FgPrimary
									return lbl.Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(4)}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return metro.Button(gtx, a.theme, &a.bomCatsCommonBtn, "Def", metro.BtnNeutral)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return metro.Button(gtx, a.theme, &a.bomCatsAllBtn, "All", metro.BtnNeutral)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return metro.Button(gtx, a.theme, &a.bomCatsNoneBtn, "No", metro.BtnNeutral)
										}),
									)
								}),
							)
						})
					}),
					layout.Flexed(0.54, func(gtx layout.Context) layout.Dimensions {
						return material.List(a.theme.Mat, &a.bomCatList).Layout(gtx, len(redfish.ComponentCategories), func(gtx layout.Context, i int) layout.Dimensions {
							cat := redfish.ComponentCategories[i]
							return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(10), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return metro.Checkbox(gtx, a.theme, &a.bomCatChecks[i], cat.Label)
							})
						})
					}),
				)
			})
		}),
		layout.Rigid(metro.VHairline),
		// Column 3: Template Fields & Results card
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			pad := unit.Dp(20)
			if gtx.Constraints.Max.X < gtx.Dp(560) {
				pad = unit.Dp(12)
			}
			return layout.Inset{Left: pad, Right: pad, Top: unit.Dp(16), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return metro.Card(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(8)}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return metro.DetailHeadline(gtx, a.theme, "BOM Collector")
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6)}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											st := metro.BtnNeutral
											if a.bomTab == 0 {
												st = metro.BtnAccent
											}
											return metro.Button(gtx, a.theme, &a.bomTabFieldsBtn, "Template Fields", st)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											st := metro.BtnNeutral
											if a.bomTab == 1 {
												st = metro.BtnAccent
											}
											return metro.Button(gtx, a.theme, &a.bomTabResultBtn, "Results", st)
										}),
									)
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							txt := status
							col := metro.FgSecondary
							if busy {
								txt = prog
								col = metro.Teal
							}
							lbl := material.Label(a.theme.Mat, unit.Sp(11.5), txt)
							lbl.Color = col
							return lbl.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return metro.NoticeBanner(gtx, a.theme, errMsg, metro.ErrorColor, metro.ErrorBg)
						}),
						layout.Rigid(metro.Hairline),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							if a.bomTab == 1 {
								return a.layoutBomResultsTab(gtx, result)
							}
							return a.layoutBomFieldsTab(gtx, activeCat)
						}),
					)
				})
			})
		}),
	)
}

func (a *App) layoutBomFieldsTab(gtx layout.Context, activeCat redfish.ComponentCategory) layout.Dimensions {
	entries := a.bomFieldList[activeCat.Key]
	needle := strings.ToLower(strings.TrimSpace(a.bomFieldSearchEd.Text()))
	visible := make([]int, 0, len(entries))
	for i, e := range entries {
		blob := e.SearchBlob
		if blob == "" {
			blob = strings.ToLower(e.Name + " " + e.Sample)
		}
		if needle != "" && !strings.Contains(blob, needle) {
			continue
		}
		visible = append(visible, i)
	}
	tplLabel := a.bomTemplateHost
	if tplLabel == "" {
		tplLabel = "none selected"
	}

	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(8)}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return metro.Badge(gtx, a.theme, "Template: "+tplLabel, metro.Accent, metro.AccentLight)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return metro.Button(gtx, a.theme, &a.bomLoadTplBodyBtn, "Load Template Fields", metro.BtnAccent)
				}),
			)
		}),
		// Category pills for currently checked categories (wrap across rows of 4)
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var checkedIdxs []int
			for i := range a.bomCatChecks {
				if a.bomCatChecks[i].Value {
					checkedIdxs = append(checkedIdxs, i)
				}
			}
			if len(checkedIdxs) == 0 {
				lbl := material.Label(a.theme.Mat, unit.Sp(12), "Check component categories on the left.")
				lbl.Color = metro.FgMuted
				return lbl.Layout(gtx)
			}
			var rows []layout.FlexChild
			perRow := 5
			if gtx.Constraints.Max.X < gtx.Dp(540) {
				perRow = 3
			}
			for start := 0; start < len(checkedIdxs); start += perRow {
				end := min(len(checkedIdxs), start+perRow)
				slice := checkedIdxs[start:end]
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					var cols []layout.FlexChild
					for _, ci := range slice {
						idx := ci
						cat := redfish.ComponentCategories[idx]
						st := metro.BtnNeutral
						if idx == a.bomActiveCat {
							st = metro.BtnAccent
						}
						cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return metro.Button(gtx, a.theme, &a.bomCatPillBtns[idx], cat.Label, st)
						}))
					}
					return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(5)}.Layout(gtx, cols...)
				}))
			}
			return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(5)}.Layout(gtx, rows...)
		}),
		// Scope (All / Host / HGX) + item filter bar
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			curScope := a.bomCatScope[a.bomActiveCat]
			scopeStyle := func(target string) metro.ButtonStyle {
				if curScope == target {
					return metro.BtnAccent
				}
				return metro.BtnNeutral
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(6)}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return metro.Button(gtx, a.theme, &a.bomScopeAllBtn, "All", scopeStyle(""))
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return metro.Button(gtx, a.theme, &a.bomScopeHostBtn, "Host", scopeStyle("host"))
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return metro.Button(gtx, a.theme, &a.bomScopeHgxBtn, "HGX", scopeStyle("hgx"))
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return metro.TextInput(gtx, a.theme, &a.bomItemFilterEd, "Item filter (e.g. Self, HGX_Chassis_0, -ERoT)…", true)
				}),
			)
		}),
		// Filter condition bar + live template match preview
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			matched, total := a.countBomTemplateMatches(a.bomActiveCat)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return metro.Checkbox(gtx, a.theme, &a.bomCatRequireAll[a.bomActiveCat], "Require all checked fields (AND)")
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if total > 0 {
						fg, bg := metro.Success, metro.SuccessBg
						if matched == 0 {
							fg, bg = metro.Warning, metro.WarningBg
						}
						return metro.Badge(gtx, a.theme, fmt.Sprintf("Matched: %d / %d", matched, total), fg, bg)
					}
					lbl := material.Label(a.theme.Mat, unit.Sp(11), "Click Req on a field to require it")
					lbl.Color = metro.FgMuted
					return lbl.Layout(gtx)
				}),
			)
		}),
		// Search + Common/All/None
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(6)}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return metro.TextInput(gtx, a.theme, &a.bomFieldSearchEd, "Filter fields for "+activeCat.Label+"…", true)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return metro.Button(gtx, a.theme, &a.bomFieldsCommonBtn, "Common", metro.BtnNeutral)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return metro.Button(gtx, a.theme, &a.bomFieldsAllBtn, "All", metro.BtnNeutral)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return metro.Button(gtx, a.theme, &a.bomFieldsNoneBtn, "None", metro.BtnNeutral)
				}),
			)
		}),
		// Field checkboxes list
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if len(entries) == 0 {
				lbl := material.Label(a.theme.Mat, unit.Sp(12.5), "No fields loaded yet for "+activeCat.Label+".\nClick \"Load Template Fields\" to fetch real field names from the template host (or collect directly using common BOM defaults).")
				lbl.Color = metro.FgMuted
				return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, lbl.Layout)
			}
			requireAll := a.bomCatRequireAll[a.bomActiveCat].Value
			return material.List(a.theme.Mat, &a.bomFieldListWidget).Layout(gtx, len(visible), func(gtx layout.Context, vi int) layout.Dimensions {
				ei := visible[vi]
				entry := &a.bomFieldList[activeCat.Key][ei]
				return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
						layout.Flexed(0.42, func(gtx layout.Context) layout.Dimensions {
							return metro.Checkbox(gtx, a.theme, &entry.Checked, entry.Name)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return entry.ReqBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								if entry.ReqBtn.Hovered() {
									pointer.CursorPointer.Add(gtx.Ops)
								}
								fg, bg := metro.FgMuted, metro.BgSurface
								if entry.Required {
									fg, bg = metro.FgOnTeal, metro.Accent
								} else if requireAll && entry.Checked.Value {
									fg, bg = metro.Accent, metro.AccentLight
								}
								return metro.Badge(gtx, a.theme, "Req", fg, bg)
							})
						}),
						layout.Flexed(0.48, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Label(a.theme.Mat, unit.Sp(11.5), entry.Sample)
							lbl.Color = metro.FgMuted
							lbl.MaxLines = 2
							return lbl.Layout(gtx)
						}),
					)
				})
			})
		}),
	)
}

func (a *App) layoutBomResultsTab(gtx layout.Context, res *export.BOMResult) layout.Dimensions {
	if res == nil {
		return layout.Inset{Top: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Label(a.theme.Mat, unit.Sp(12.5), "No BOM collected yet.\nSelect target hosts and categories on the left, then click Collect in the header bar.")
			lbl.Color = metro.FgMuted
			return lbl.Layout(gtx)
		})
	}
	return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(8)}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Label(a.theme.Mat, unit.Sp(12.5), fmt.Sprintf("%d hosts · %d categories", len(res.Hosts), len(res.Categories)))
					lbl.Font = a.theme.Font(font.SemiBold)
					lbl.Color = metro.FgPrimary
					return lbl.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return metro.Button(gtx, a.theme, &a.bomExportBodyBtn, "Export .xlsx", metro.BtnAccent)
				}),
			)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(a.theme.Mat, &a.bomResultList).Layout(gtx, len(res.Hosts), func(gtx layout.Context, i int) layout.Dimensions {
				hr := res.Hosts[i]
				total := 0
				totalFiltered := 0
				var catSummaryParts []string
				var previewLines []string
				for _, cat := range res.Categories {
					items := hr.Items[cat.Key]
					skipped := hr.FilteredOut[cat.Key]
					total += len(items)
					totalFiltered += skipped
					if len(items) > 0 || skipped > 0 {
						part := fmt.Sprintf("%s: %d", cat.Label, len(items))
						if skipped > 0 {
							part += fmt.Sprintf(" (-%d)", skipped)
						}
						catSummaryParts = append(catSummaryParts, part)
					}
					for _, it := range items {
						if len(previewLines) >= 6 {
							break
						}
						var kvs []string
						for fi, fn := range cat.Fields {
							if fi < len(it.Values) && strings.TrimSpace(it.Values[fi]) != "" {
								kvs = append(kvs, fn+"="+it.Values[fi])
								if len(kvs) >= 5 {
									break
								}
							}
						}
						if len(kvs) > 0 {
							previewLines = append(previewLines, fmt.Sprintf("[%s] %s: %s", cat.Label, it.Name, strings.Join(kvs, ", ")))
						}
					}
				}
				badgeText := fmt.Sprintf("%d items", total)
				if totalFiltered > 0 {
					badgeText = fmt.Sprintf("%d items · %d filtered", total, totalFiltered)
				}
				fg, bg := metro.Success, metro.SuccessBg
				if len(hr.Errors) > 0 {
					badgeText = fmt.Sprintf("%d err", len(hr.Errors))
					fg, bg = metro.Warning, metro.WarningBg
				}
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Label(a.theme.Mat, unit.Sp(12.5), hr.Host)
									lbl.Font = a.theme.Font(font.SemiBold)
									lbl.Color = metro.FgPrimary
									return lbl.Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.Badge(gtx, a.theme, badgeText, fg, bg)
								}),
							)
						}),
					}
					if len(catSummaryParts) > 0 {
						summaryLine := strings.Join(catSummaryParts, " · ")
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Label(a.theme.Mat, unit.Sp(11), summaryLine)
							lbl.Font = a.theme.Font(font.Medium)
							lbl.Color = metro.FgSecondary
							return lbl.Layout(gtx)
						}))
					}
					for _, line := range previewLines {
						ln := line
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Label(a.theme.Mat, unit.Sp(11), ln)
							lbl.Color = metro.FgSecondary
							return lbl.Layout(gtx)
						}))
					}
					if len(hr.Errors) > 0 {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Label(a.theme.Mat, unit.Sp(11), strings.Join(hr.Errors, "; "))
							lbl.Color = metro.ErrorColor
							return lbl.Layout(gtx)
						}))
					}
					children = append(children, layout.Rigid(metro.Hairline))
					return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(3)}.Layout(gtx, children...)
				})
			})
		}),
	)
}

func (a *App) layoutBomAppBar(gtx layout.Context) layout.Dimensions {
	if a.bomHeaderLoadTplBtn.Clicked(gtx) {
		a.loadBomTemplateFields()
	}
	if a.bomHeaderLoadCfgBtn.Clicked(gtx) {
		a.loadBomTemplateFile()
	}
	if a.bomHeaderSaveTplBtn.Clicked(gtx) {
		a.saveBomTemplate()
	}
	if a.bomHeaderCancelBtn.Clicked(gtx) {
		a.mu.Lock()
		fn := a.bomCancel
		a.mu.Unlock()
		if fn != nil {
			fn()
		}
	}
	if a.bomHeaderCollectBtn.Clicked(gtx) {
		a.startBomCollect()
	}
	if a.bomHeaderExportBtn.Clicked(gtx) {
		a.exportBomXLSX()
	}

	a.mu.Lock()
	busy := a.bomBusy
	hasResult := a.bomResult != nil
	a.mu.Unlock()

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(5)}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderPillButton(gtx, a.theme, &a.bomHeaderLoadCfgBtn, metro.IconFolder, "Load Tpl", metro.BtnNeutral)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderPillButton(gtx, a.theme, &a.bomHeaderSaveTplBtn, metro.IconSave, "Save Tpl", metro.BtnNeutral)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderPillButton(gtx, a.theme, &a.bomHeaderLoadTplBtn, metro.IconRefresh, "Fields", metro.BtnNeutral)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !busy {
				return layout.Dimensions{}
			}
			return metro.HeaderIconButton(gtx, a.theme, &a.bomHeaderCancelBtn, metro.IconCancel, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !hasResult {
				gtx = gtx.Disabled()
			}
			return metro.HeaderPillButton(gtx, a.theme, &a.bomHeaderExportBtn, metro.IconExport, ".xlsx", metro.BtnNeutral)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if busy {
				gtx = gtx.Disabled()
			}
			return metro.HeaderPillButton(gtx, a.theme, &a.bomHeaderCollectBtn, metro.IconBom, "Collect", metro.BtnAccent)
		}),
	)
}
