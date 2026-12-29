package export

import (
	"sort"
	"strings"
)

// BOMSpec describes a reusable BOM collection template (categories, selected fields, and per-category filtering).
type BOMSpec struct {
	Categories     []string            `json:"categories"`
	Fields         map[string][]string `json:"fields"`
	RequireAll     map[string]bool     `json:"require_all,omitempty"`
	RequiredFields map[string][]string `json:"required_fields,omitempty"`
	Scope          map[string]string   `json:"scope,omitempty"`       // "", "all", "host", "hgx"
	ItemFilter     map[string]string   `json:"item_filter,omitempty"` // comma-separated include / -exclude terms
}

// BOMCategorySpec represents one category in a collected BOM result.
type BOMCategorySpec struct {
	Key    string
	Label  string
	Fields []string
}

// BOMItem represents a single collected component row from one host.
type BOMItem struct {
	Name   string
	Values []string // aligned with BOMCategorySpec.Fields
}

// BOMHostResult holds all collected categories and non-fatal errors for one host.
type BOMHostResult struct {
	Host        string
	Items       map[string][]BOMItem // category key -> kept items
	FilteredOut map[string]int       // category key -> skipped items count
	Errors      []string
}

// BOMResult aggregates a multi-host BOM collection run.
type BOMResult struct {
	TemplateHost string
	Categories   []BOMCategorySpec
	Hosts        []BOMHostResult
}

var bomKeyReplacer = strings.NewReplacer(" ", "", "_", "", ".", "", "-", "")

// NormalizeBOMKey normalizes raw Redfish and human-readable display field names for matching and deduplication.
func NormalizeBOMKey(s string) string {
	return bomKeyReplacer.Replace(strings.ToLower(strings.TrimSpace(s)))
}

// IsHGXItem reports whether a Redfish resource belongs to an NVIDIA HGX / NVSwitch subsystem.
func IsHGXItem(rawURL, id, name string) bool {
	combined := strings.ToLower(rawURL + " " + id + " " + name)
	return strings.Contains(combined, "hgx") || strings.Contains(combined, "nvswitch")
}

// MatchesBOMScope reports whether an item matches a per-category scope ("", "all", "host", "hgx")
// and an optional comma/semicolon-separated include / -exclude item filter.
func MatchesBOMScope(scope, itemFilter, rawURL, id, name string) bool {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "host":
		if IsHGXItem(rawURL, id, name) {
			return false
		}
	case "hgx":
		if !IsHGXItem(rawURL, id, name) {
			return false
		}
	}

	raw := strings.TrimSpace(itemFilter)
	if raw == "" {
		return true
	}

	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';'
	})
	var includes, excludes []string
	for _, p := range parts {
		tok := strings.TrimSpace(p)
		if tok == "" {
			continue
		}
		if strings.HasPrefix(tok, "-") || strings.HasPrefix(tok, "!") {
			ex := strings.ToLower(strings.TrimSpace(tok[1:]))
			if ex != "" {
				excludes = append(excludes, ex)
			}
		} else {
			includes = append(includes, strings.ToLower(tok))
		}
	}

	target := strings.ToLower(rawURL + " " + id + " " + name)
	for _, ex := range excludes {
		if strings.Contains(target, ex) {
			return false
		}
	}
	if len(includes) > 0 {
		for _, inc := range includes {
			if strings.Contains(target, inc) {
				return true
			}
		}
		return false
	}
	return true
}

// EvalBOMRow extracts values aligned with fields from exact/normalized property maps and decides whether to keep the row.
func EvalBOMRow(exact, norm map[string]string, fields []string, requireAll bool, requiredFields map[string]bool) (vals []string, keep bool) {
	vals = make([]string, len(fields))
	for fi, fn := range fields {
		if v, ok := exact[fn]; ok && v != "" {
			vals[fi] = v
			continue
		}
		nk := NormalizeBOMKey(fn)
		if v, ok := norm[nk]; ok && v != "" {
			vals[fi] = v
			continue
		}
		// Handle capacity alias variants across Redfish schemas.
		if nk == "capacity" || nk == "capacitymib" || nk == "memorysize" {
			for _, alt := range []string{"capacity", "capacitymib", "capacitybytes", "memorysize", "totalsystemmemorygib"} {
				if v := norm[alt]; v != "" {
					vals[fi] = v
					break
				}
			}
		}
	}

	if len(fields) == 0 {
		return vals, true
	}

	isFilled := func(s string) bool {
		return strings.TrimSpace(s) != ""
	}

	if requireAll {
		for _, v := range vals {
			if !isFilled(v) {
				return vals, false
			}
		}
		return vals, true
	}

	if len(requiredFields) > 0 {
		normReq := make(map[string]bool, len(requiredFields))
		for k, req := range requiredFields {
			if req {
				normReq[NormalizeBOMKey(k)] = true
			}
		}
		hasRequired := false
		for fi, fn := range fields {
			if requiredFields[fn] || normReq[NormalizeBOMKey(fn)] {
				hasRequired = true
				if !isFilled(vals[fi]) {
					return vals, false
				}
			}
		}
		if hasRequired {
			return vals, true
		}
	}

	// Default (OR): keep rows with at least one non-empty selected field.
	for _, v := range vals {
		if isFilled(v) {
			return vals, true
		}
	}
	return vals, false
}

var bomFieldPriorityOrder = []string{
	"manufacturer",
	"model",
	"partnumber",
	"serialnumber",
	"sku",
	"assettag",
	"firmwareversion",
	"biosversion",
	"version",
	"capacity",
	"memorysize",
	"memorydevicetype",
	"allowedspeedsmhz",
	"operatingspeed",
	"operatingspeedmhz",
	"devicelocator",
	"totalcores",
	"totalthreads",
	"macaddress",
	"powercapacitywatts",
	"statushealth",
	"statusstate",
	"id",
	"name",
}

var bomFieldPriorityRank = func() map[string]int {
	m := make(map[string]int, len(bomFieldPriorityOrder))
	for i, k := range bomFieldPriorityOrder {
		m[k] = i
	}
	return m
}()

// FormatBOMXLSX renders a BOMResult into a single worksheet named "BOM" with Excel AutoFilter,
// uniting all hosts, categories, items, and deduplicated columns.
func FormatBOMXLSX(res BOMResult) ([]byte, error) {
	hasItems := make(map[string]bool, len(res.Categories))
	anyItems := false
	for _, h := range res.Hosts {
		for _, cat := range res.Categories {
			if len(h.Items[cat.Key]) > 0 {
				hasItems[cat.Key] = true
				anyItems = true
			}
		}
	}

	seen := make(map[string]bool)
	var unifiedFields []string
	collectFields := func(cat BOMCategorySpec) {
		for _, f := range cat.Fields {
			nk := NormalizeBOMKey(f)
			if nk == "" || seen[nk] {
				continue
			}
			seen[nk] = true
			unifiedFields = append(unifiedFields, f)
		}
	}

	for _, cat := range res.Categories {
		if anyItems && !hasItems[cat.Key] {
			continue
		}
		collectFields(cat)
	}

	sort.SliceStable(unifiedFields, func(i, j int) bool {
		ni := NormalizeBOMKey(unifiedFields[i])
		nj := NormalizeBOMKey(unifiedFields[j])
		ri, oki := bomFieldPriorityRank[ni]
		rj, okj := bomFieldPriorityRank[nj]
		if oki && okj {
			return ri < rj
		}
		if oki != okj {
			return oki
		}
		return strings.ToLower(unifiedFields[i]) < strings.ToLower(unifiedFields[j])
	})

	headers := make([]string, 0, len(unifiedFields)+3)
	headers = append(headers, "Host", "Category", "Item")
	headers = append(headers, unifiedFields...)

	colIdx := make(map[string]int, len(unifiedFields))
	for i, f := range unifiedFields {
		colIdx[NormalizeBOMKey(f)] = 3 + i
	}

	var rows [][]string
	for _, h := range res.Hosts {
		for _, cat := range res.Categories {
			for _, it := range h.Items[cat.Key] {
				row := make([]string, len(headers))
				row[0] = h.Host
				row[1] = cat.Label
				row[2] = it.Name
				for fi, fn := range cat.Fields {
					if fi >= len(it.Values) {
						continue
					}
					idx, ok := colIdx[NormalizeBOMKey(fn)]
					if !ok {
						continue
					}
					if row[idx] == "" {
						row[idx] = it.Values[fi]
					}
				}
				rows = append(rows, row)
			}
		}
		if len(h.Errors) > 0 {
			errRow := make([]string, len(headers))
			errRow[0] = h.Host
			errRow[1] = "Errors"
			errRow[2] = strings.Join(h.Errors, "; ")
			rows = append(rows, errRow)
		}
	}

	return BuildXLSX([]XLSXSheet{
		{
			Name:    "BOM",
			Headers: headers,
			Rows:    rows,
		},
	})
}
