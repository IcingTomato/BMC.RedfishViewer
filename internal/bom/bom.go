package bom

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/export"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
)

// CommonCategories lists the default hardware categories selected for BOM collection.
var CommonCategories = map[string]bool{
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

// CommonFieldNames lists normalized BOM field names selected by default presets.
var CommonFieldNames = map[string]bool{
	"id":                   true,
	"name":                 true,
	"manufacturer":         true,
	"model":                true,
	"partnumber":           true,
	"serialnumber":         true,
	"sku":                  true,
	"assettag":             true,
	"firmwareversion":      true,
	"biosversion":          true,
	"version":              true,
	"capacity":             true,
	"capacitymib":          true,
	"capacitybytes":        true,
	"memorysize":           true,
	"memorydevicetype":     true,
	"speed":                true,
	"maxspeed":             true,
	"operatingspeed":       true,
	"operatingspeedmhz":    true,
	"totalsystemmemorygib": true,
	"totalcores":           true,
	"totalthreads":         true,
	"processortype":        true,
	"socket":               true,
	"protocol":             true,
	"mediatype":            true,
	"macaddress":           true,
	"speedmbps":            true,
	"powercapacitywatts":   true,
	"statushealth":         true,
	"statusstate":          true,
	"product":              true,
	"vendor":               true,
}

// DefaultFieldLabels provides fallback human-readable BOM columns before a template is loaded.
var DefaultFieldLabels = []string{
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

// FallbackFields is used when a category has zero selected fields at collection time.
var FallbackFields = []string{
	"ID", "Name", "Manufacturer", "Model", "Part Number", "Serial Number",
	"SKU", "Firmware Version", "BiosVersion", "Capacity", "Total Cores",
	"MAC Address", "Status.Health",
}

// TemplateItem holds one normalized component snapshot discovered from a template host.
type TemplateItem struct {
	URL        string
	ID         string
	Name       string
	Label      string
	IsHGX      bool
	Exact      map[string]string
	Norm       map[string]string
	CleanProps []redfish.PropertyRow
}

// FieldMeta describes one discovered or default BOM field candidate.
type FieldMeta struct {
	Name   string
	Sample string
}

// CategoryPlan defines the fields and filters for collecting one category across hosts.
type CategoryPlan struct {
	Spec       export.BOMCategorySpec
	RequireAll bool
	ReqSet     map[string]bool
	Scope      string
	ItemFilter string
}

// IsCommonField reports whether name is in the default common BOM field preset.
func IsCommonField(name string) bool {
	return CommonFieldNames[export.NormalizeBOMKey(name)]
}

// IsNoisyField filters out metadata/link properties that are unhelpful in BOM spreadsheets.
func IsNoisyField(name, sample string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if strings.HasPrefix(low, "@odata.") || strings.HasPrefix(low, "@redfish.") ||
		strings.Contains(low, ".@odata.") || strings.Contains(low, "actions.#") {
		return true
	}
	if strings.HasPrefix(low, "links.") && (strings.HasPrefix(sample, "/redfish/") || strings.Contains(sample, "@odata.id")) {
		return true
	}
	if strings.HasPrefix(sample, "/redfish/v1/") && !strings.Contains(low, "url") && !strings.Contains(low, "uri") {
		return true
	}
	return false
}

// ExtractItemProps flattens a component's properties into exact and normalized lookup maps.
func ExtractItemProps(it redfish.ComponentItem) (exact, norm map[string]string) {
	exact = make(map[string]string)
	norm = make(map[string]string)
	addProp := func(k, v string) {
		if _, ok := exact[k]; !ok || exact[k] == "" {
			exact[k] = v
		}
		nk := export.NormalizeBOMKey(k)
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

// ItemSourceTag returns a concise identifier for a component snapshot.
func ItemSourceTag(it redfish.ComponentItem) string {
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

// ItemLabel returns a human-readable row label for BOM output.
func ItemLabel(it redfish.ComponentItem) string {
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

// BuildFieldList aggregates unique field candidates from template items matching scope/itemFilter.
func BuildFieldList(items []TemplateItem, scope, itemFilter string) []FieldMeta {
	if len(items) == 0 {
		out := make([]FieldMeta, len(DefaultFieldLabels))
		for i, name := range DefaultFieldLabels {
			out[i] = FieldMeta{Name: name}
		}
		return out
	}
	seen := make(map[string]int)
	var out []FieldMeta
	for _, it := range items {
		if !export.MatchesBOMScope(scope, itemFilter, it.URL, it.ID, it.Name) {
			continue
		}
		for _, pr := range it.CleanProps {
			nk := export.NormalizeBOMKey(pr.Name)
			if nk == "" {
				continue
			}
			if idx, ok := seen[nk]; ok {
				if out[idx].Sample == "" && pr.Value != "" {
					out[idx].Sample = pr.Value
				}
				continue
			}
			seen[nk] = len(out)
			out = append(out, FieldMeta{Name: pr.Name, Sample: pr.Value})
		}
	}
	// If the filter matched nothing, return all template items' fields so the user can adjust filters.
	if len(out) == 0 {
		for _, it := range items {
			for _, pr := range it.CleanProps {
				nk := export.NormalizeBOMKey(pr.Name)
				if nk == "" {
					continue
				}
				if idx, ok := seen[nk]; ok {
					if out[idx].Sample == "" && pr.Value != "" {
						out[idx].Sample = pr.Value
					}
					continue
				}
				seen[nk] = len(out)
				out = append(out, FieldMeta{Name: pr.Name, Sample: pr.Value})
			}
		}
	}
	return out
}

// InspectTemplate fetches component snapshots from a template host for the requested categories.
func InspectTemplate(
	ctx context.Context,
	client *redfish.Client,
	cats []redfish.ComponentCategory,
	onProgress func(done, total int, catLabel string),
) (map[string][]TemplateItem, []string, error) {
	svc := redfish.NewService(client)
	out := make(map[string][]TemplateItem, len(cats))
	var errs []string

	for i, cat := range cats {
		if err := ctx.Err(); err != nil {
			return out, errs, err
		}
		if onProgress != nil {
			onProgress(i+1, len(cats), cat.Label)
		}
		res, err := svc.GetComponent(ctx, cat.Key, 0)
		if err != nil {
			errs = append(errs, cat.Label+": "+err.Error())
			continue
		}
		snaps := make([]TemplateItem, 0, len(res.Items))
		for _, it := range res.Items {
			exact, norm := ExtractItemProps(it)
			var cleanProps []redfish.PropertyRow
			for _, pr := range it.AllProperties() {
				if IsNoisyField(pr.Name, pr.Value) {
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
			snaps = append(snaps, TemplateItem{
				URL:        it.URL,
				ID:         id,
				Name:       name,
				Label:      ItemSourceTag(it),
				IsHGX:      export.IsHGXItem(it.URL, id, name),
				Exact:      exact,
				Norm:       norm,
				CleanProps: cleanProps,
			})
		}
		sort.SliceStable(snaps, func(a, b int) bool {
			if snaps[a].IsHGX != snaps[b].IsHGX {
				return !snaps[a].IsHGX
			}
			return false
		})
		out[cat.Key] = snaps
	}
	return out, errs, nil
}

// Collect gathers BOM items concurrently across all target hosts according to plans.
func Collect(
	ctx context.Context,
	targets []*redfish.HostSession,
	plans []CategoryPlan,
	tplHost string,
	workers int,
	onProgress func(done, total int, host string),
) (*export.BOMResult, error) {
	if len(targets) == 0 {
		return nil, fmt.Errorf("no online target hosts selected")
	}
	if len(plans) == 0 {
		return nil, fmt.Errorf("no component categories selected")
	}
	if workers <= 0 {
		workers = 4
	}
	if workers > 8 {
		workers = 8
	}
	if workers > len(targets) {
		workers = len(targets)
	}

	catSpecs := make([]export.BOMCategorySpec, len(plans))
	for i, p := range plans {
		spec := p.Spec
		if len(spec.Fields) == 0 {
			spec.Fields = append([]string(nil), FallbackFields...)
		}
		catSpecs[i] = spec
	}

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
					Items:       make(map[string][]export.BOMItem, len(plans)),
					FilteredOut: make(map[string]int, len(plans)),
				}
				for ci, plan := range plans {
					if ctx.Err() != nil {
						return
					}
					cs := catSpecs[ci]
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
					items := make([]export.BOMItem, 0, len(cres.Items))
					filtered := 0
					for _, it := range cres.Items {
						id := redfish.GetString(it.Data, "Id")
						name := it.Name()
						if !export.MatchesBOMScope(plan.Scope, plan.ItemFilter, it.URL, id, name) {
							filtered++
							continue
						}
						exact, norm := ExtractItemProps(it)
						vals, keep := export.EvalBOMRow(exact, norm, cs.Fields, plan.RequireAll, plan.ReqSet)
						if !keep {
							filtered++
							continue
						}
						items = append(items, export.BOMItem{
							Name:   ItemLabel(it),
							Values: vals,
						})
					}
					hr.Items[cs.Key] = items
					hr.FilteredOut[cs.Key] = filtered
				}
				results[idx] = hr
				n := int(atomic.AddInt32(&done, 1))
				if onProgress != nil {
					onProgress(n, len(targets), hs.Host)
				}
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &export.BOMResult{
		TemplateHost: tplHost,
		Categories:   catSpecs,
		Hosts:        results,
	}, nil
}

// SaveTemplateFile writes a BOMSpec JSON template file to disk.
func SaveTemplateFile(path string, spec export.BOMSpec) error {
	data, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// LoadTemplateFile reads and validates a BOMSpec JSON template file from disk.
func LoadTemplateFile(path string) (export.BOMSpec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return export.BOMSpec{}, err
	}
	var spec export.BOMSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return export.BOMSpec{}, err
	}
	return spec, nil
}
