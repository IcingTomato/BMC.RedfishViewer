package redfish

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const maxFlattenDepth = 32

var (
	whitespaceRe = regexp.MustCompile(`\s+`)
	digitsRe     = regexp.MustCompile(`^\d+(?:\.\d+)?$`)
	pathSplitRe  = regexp.MustCompile(`\.|\[\d+\]`)
	htmlTitleRe  = regexp.MustCompile(`(?is)<title>\s*(.*?)\s*</title>`)
	htmlTagRe    = regexp.MustCompile(`<[^>]+>`)
)

// RootLabels maps Redfish ServiceRoot keys to readable titles.
var RootLabels = map[string]string{
	"Systems":            "Computer System",
	"Chassis":            "Chassis & Components",
	"Managers":           "Management Controller",
	"AccountService":     "Accounts & Access",
	"SessionService":     "Session Service",
	"EventService":       "Event Service",
	"TaskService":        "Task Service",
	"UpdateService":      "Firmware & Updates",
	"CertificateService": "Certificate Service",
	"Registries":         "Message Registries",
	"JsonSchemas":        "JSON Schema",
	"TelemetryService":   "Telemetry Service",
	"CompositionService": "Composition Service",
	"Cables":             "Cables",
	"Fabrics":            "Fabrics",
	"Facilities":         "Facilities",
	"ResourceBlocks":     "Resource Blocks",
	"Storage":            "Storage Service",
	"LicenseService":     "License Service",
}

var keyLabels = map[string]string{
	"Id":                         "ID",
	"Name":                       "Name",
	"Description":                "Description",
	"Status":                     "Status",
	"Health":                     "Health",
	"HealthRollup":               "Health Rollup",
	"State":                      "State",
	"PowerState":                 "Power State",
	"Manufacturer":               "Manufacturer",
	"Model":                      "Model",
	"SerialNumber":               "Serial Number",
	"PartNumber":                 "Part Number",
	"SKU":                        "SKU",
	"AssetTag":                   "Asset Tag",
	"UUID":                       "UUID",
	"Product":                    "Product",
	"Vendor":                     "Vendor",
	"FirmwareVersion":            "Firmware Version",
	"Version":                    "Version",
	"RedfishVersion":             "Redfish Version",
	"ProcessorType":              "Processor Type",
	"Socket":                     "Socket",
	"TotalCores":                 "Total Cores",
	"TotalThreads":               "Total Threads",
	"MaxSpeedMHz":                "Max Speed",
	"MemorySizeMiB":              "Memory Size",
	"CapacityMiB":                "Capacity",
	"SpeedMHz":                   "Speed",
	"Created":                    "Created",
	"EventTimestamp":             "Event Time",
	"Severity":                   "Severity",
	"Message":                    "Message",
	"MessageId":                  "Message ID",
	"EntryType":                  "Entry Type",
	"OriginOfCondition":          "Event Source",
	"Resolution":                 "Recommended Action",
	"Reading":                    "Reading",
	"ReadingUnits":               "Units",
	"BandwidthPercent":           "Bandwidth Utilization",
	"CapacityUtilizationPercent": "Capacity Utilization",
	"OperatingSpeedMHz":          "Operating Speed",
	"LifeTime":                   "Lifetime",
	"UpperThresholdCritical":     "Upper Critical",
	"UpperThresholdFatal":        "Upper Fatal",
	"LowerThresholdCritical":     "Lower Critical",
	"LowerThresholdFatal":        "Lower Fatal",
	"LinkStatus":                 "Link Status",
	"MACAddress":                 "MAC Address",
	"IPv4Addresses":              "IPv4 Addresses",
	"IPv6Addresses":              "IPv6 Addresses",
	"Address":                    "Address",
	"SubnetMask":                 "Subnet Mask",
	"Gateway":                    "Gateway",
	"Enabled":                    "Enabled",
	"UserName":                   "Username",
	"RoleId":                     "Role",
	"Locked":                     "Locked",
	"Members":                    "Members",
	"Actions":                    "Actions",
}

var statusWords = map[string]string{
	"OK":                 "OK",
	"Good":               "OK",
	"Enabled":            "Enabled",
	"Disabled":           "Disabled",
	"Absent":             "Absent",
	"StandbyOffline":     "Standby Offline",
	"StandbySpare":       "Standby Spare",
	"InTest":             "In Test",
	"Starting":           "Starting",
	"Updating":           "Updating",
	"UnavailableOffline": "Unavailable Offline",
	"Deferring":          "Deferred",
	"Quiesced":           "Quiesced",
	"Warning":            "Warning",
	"Critical":           "Critical",
	"Fatal":              "Fatal",
	"Informational":      "Info",
	"On":                 "On",
	"Off":                "Off",
}

var summaryPriority = []string{
	"Id", "Name", "Model", "Manufacturer", "SerialNumber", "PartNumber", "PowerState", "ProcessorType",
	"Socket", "TotalCores", "TotalThreads", "MaxSpeedMHz", "MemorySizeMiB", "CapacityMiB", "SpeedMHz",
	"FirmwareVersion", "Version", "RedfishVersion", "UUID", "Product", "Vendor", "Reading", "ReadingUnits",
	"BandwidthPercent", "CapacityUtilizationPercent", "OperatingSpeedMHz", "LinkStatus", "MACAddress", "UserName",
	"RoleId", "Created", "Severity", "Message", "MessageId",
}

// ParseJSON decodes JSON bytes preserving numeric precision with json.Number.
func ParseJSON(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetProp safely reads a property from a JSON object.
func GetProp(data any, key string) any {
	m, ok := data.(map[string]any)
	if !ok {
		return nil
	}
	return m[key]
}

// GetString safely reads a string property from a JSON object.
func GetString(data any, key string) string {
	v := GetProp(data, key)
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// GetLink reads the @odata.id link from a named child object.
func GetLink(data any, key string) string {
	return GetString(GetProp(data, key), "@odata.id")
}

// Translated maps a Redfish key to a friendlier label.
func Translated(key string) string {
	if label, ok := keyLabels[key]; ok {
		return label
	}
	return key
}

// DisplayPath translates dotted JSON paths for UI readability.
func DisplayPath(path string) string {
	if path == "" {
		return ""
	}
	idxs := pathSplitRe.FindAllStringIndex(path, -1)
	if len(idxs) == 0 {
		return Translated(path)
	}
	var b strings.Builder
	prev := 0
	for _, pair := range idxs {
		if pair[0] > prev {
			b.WriteString(Translated(path[prev:pair[0]]))
		}
		b.WriteString(path[pair[0]:pair[1]])
		prev = pair[1]
	}
	if prev < len(path) {
		b.WriteString(Translated(path[prev:]))
	}
	return b.String()
}

// ScalarText formats any JSON scalar safely with unit formatting.
func ScalarText(node any, key string) string {
	if node == nil {
		return "N/A"
	}
	switch v := node.(type) {
	case bool:
		if v {
			return "Yes"
		}
		return "No"
	case string:
		clean := strings.TrimSpace(whitespaceRe.ReplaceAllString(v, " "))
		if mapped, ok := statusWords[clean]; ok {
			return mapped
		}
		return clean
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return formatInt(i, key)
		}
		if f, err := v.Float64(); err == nil {
			return formatFloat(f, v.String(), key)
		}
		return v.String()
	case int:
		return formatInt(int64(v), key)
	case int64:
		return formatInt(v, key)
	case float64:
		return formatFloat(v, strconv.FormatFloat(v, 'f', -1, 64), key)
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return string(data)
	}
}

func formatInt(i int64, key string) string {
	switch {
	case strings.HasSuffix(key, "MiB"):
		return fmt.Sprintf("%d MiB (%.1f GiB)", i, float64(i)/1024.0)
	case strings.HasSuffix(key, "Percent"):
		return fmt.Sprintf("%d%%", i)
	case strings.HasSuffix(key, "MHz"):
		return fmt.Sprintf("%d MHz", i)
	default:
		return strconv.FormatInt(i, 10)
	}
}

func formatFloat(f float64, plain, key string) string {
	switch {
	case strings.HasSuffix(key, "MiB"):
		return fmt.Sprintf("%s MiB (%.1f GiB)", plain, f/1024.0)
	case strings.HasSuffix(key, "Percent"):
		return plain + "%"
	case strings.HasSuffix(key, "MHz"):
		return plain + " MHz"
	default:
		return plain
	}
}

// Flatten converts nested JSON objects/arrays into display rows with depth guarding.
func Flatten(data any, prefix string, skip map[string]struct{}) []PropertyRow {
	if data == nil {
		return nil
	}
	var rows []PropertyRow
	flattenInto(data, prefix, skip, 0, &rows)
	return rows
}

func flattenInto(data any, prefix string, skip map[string]struct{}, depth int, rows *[]PropertyRow) {
	if depth > maxFlattenDepth {
		*rows = append(*rows, PropertyRow{Name: DisplayPath(prefix), Value: "(max depth reached)"})
		return
	}
	switch v := data.(type) {
	case map[string]any:
		keys := sortedKeys(v)
		for _, k := range keys {
			if skip != nil {
				if _, ignored := skip[k]; ignored {
					continue
				}
			}
			val := v[k]
			path := k
			if prefix != "" {
				path = prefix + "." + k
			}
			switch val.(type) {
			case map[string]any, []any:
				flattenInto(val, path, skip, depth+1, rows)
			default:
				*rows = append(*rows, PropertyRow{Name: DisplayPath(path), Value: ScalarText(val, k)})
			}
		}
	case []any:
		if len(v) == 0 {
			*rows = append(*rows, PropertyRow{Name: DisplayPath(prefix), Value: "Empty list"})
			return
		}
		allScalar := true
		for _, item := range v {
			switch item.(type) {
			case map[string]any, []any:
				allScalar = false
			}
			if !allScalar {
				break
			}
		}
		if allScalar {
			parts := make([]string, len(v))
			for i, item := range v {
				parts[i] = ScalarText(item, prefix)
			}
			*rows = append(*rows, PropertyRow{Name: DisplayPath(prefix), Value: strings.Join(parts, ", ")})
			return
		}
		for i, item := range v {
			path := fmt.Sprintf("%s[%d]", prefix, i)
			switch item.(type) {
			case map[string]any, []any:
				flattenInto(item, path, skip, depth+1, rows)
			default:
				*rows = append(*rows, PropertyRow{Name: DisplayPath(path), Value: ScalarText(item, prefix)})
			}
		}
	default:
		*rows = append(*rows, PropertyRow{Name: DisplayPath(prefix), Value: ScalarText(v, prefix)})
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// Stable simple insertion/quicksort via stdlib strings order.
	sortStrings(keys)
	return keys
}

// sortStrings avoids importing sort separately if small; use simple in-place sort.
func sortStrings(a []string) {
	// Shell sort: simple, allocation-free, fast for typical JSON object sizes.
	n := len(a)
	for gap := n / 2; gap > 0; gap /= 2 {
		for i := gap; i < n; i++ {
			tmp := a[i]
			j := i
			for j >= gap && a[j-gap] > tmp {
				a[j] = a[j-gap]
				j -= gap
			}
			a[j] = tmp
		}
	}
}

// ResourceName returns the best display name for a Redfish resource.
func ResourceName(data any, rawURL string) string {
	for _, key := range []string{"Name", "Id", "IdVendor", "ProductName"} {
		if s := GetString(data, key); s != "" {
			return s
		}
	}
	if rawURL == "" {
		return "Redfish Resource"
	}
	path := rawURL
	if u, err := url.Parse(rawURL); err == nil && u.Path != "" {
		path = u.Path
	}
	path = strings.TrimRight(path, "/")
	if path == "" {
		return "Redfish Resource"
	}
	parts := strings.Split(path, "/")
	last := parts[len(parts)-1]
	if unescaped, err := url.PathUnescape(last); err == nil && unescaped != "" {
		return unescaped
	}
	return last
}

// SummaryPairs returns prioritized concise key/value pairs for cards and summaries.
func SummaryPairs(data any) []PropertyRow {
	obj, ok := data.(map[string]any)
	if !ok {
		return []PropertyRow{{Name: "Value", Value: ScalarText(data, "")}}
	}
	var pairs []PropertyRow
	for _, key := range summaryPriority {
		val, exists := obj[key]
		if !exists {
			continue
		}
		switch val.(type) {
		case map[string]any, []any:
			continue
		}
		pairs = append(pairs, PropertyRow{Name: Translated(key), Value: ScalarText(val, key)})
	}
	if status, exists := obj["Status"]; exists {
		if statusObj, ok := status.(map[string]any); ok {
			var parts []string
			for _, k := range []string{"HealthRollup", "Health", "State"} {
				if v, ok := statusObj[k]; ok && v != nil {
					parts = append(parts, Translated(k)+" "+ScalarText(v, k))
				}
			}
			if len(parts) > 0 {
				pairs = append(pairs, PropertyRow{Name: "Status", Value: strings.Join(parts, "; ")})
			}
		} else if status != nil {
			pairs = append(pairs, PropertyRow{Name: "Status", Value: ScalarText(status, "Status")})
		}
	}
	if len(pairs) == 0 {
		all := Flatten(obj, "", nil)
		if len(all) > 8 {
			all = all[:8]
		}
		pairs = append(pairs, all...)
	}
	return pairs
}

// SummaryText returns a compact single-line summary string.
func SummaryText(data any) string {
	pairs := SummaryPairs(data)
	if len(pairs) > 5 {
		pairs = pairs[:5]
	}
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.Name + "=" + p.Value
	}
	return strings.Join(parts, "; ")
}

// EntryTimestamp extracts the timestamp string from a log entry.
func EntryTimestamp(entry any) string {
	for _, key := range []string{"Created", "EventTimestamp", "Timestamp", "@odata.timestamp"} {
		if s := GetString(entry, key); s != "" {
			return s
		}
	}
	if oem, ok := GetProp(entry, "Oem").(map[string]any); ok {
		for _, vendor := range oem {
			for _, key := range []string{"Created", "EventTimestamp", "Timestamp"} {
				if s := GetString(vendor, key); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

// ParseLogTime parses Unix timestamps or ISO8601/RFC3339 strings and ALWAYS converts to local time.
func ParseLogTime(value string) (time.Time, bool) {
	text := strings.TrimSpace(value)
	if text == "" {
		return time.Time{}, false
	}
	if digitsRe.MatchString(text) {
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return time.Time{}, false
		}
		if f > 1e11 {
			ms := int64(f)
			return time.UnixMilli(ms).Local(), true
		}
		sec := int64(f)
		nsec := int64((f - float64(sec)) * 1e9)
		return time.Unix(sec, nsec).Local(), true
	}
	// Normalize ONLY a trailing lowercase 'z' to 'Z'. Never ReplaceAll.
	if strings.HasSuffix(text, "z") {
		text = text[:len(text)-1] + "Z"
	}
	// Try timezone-aware layouts first.
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05-0700",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05-0700",
		"2006-01-02 15:04:05Z07:00",
	} {
		if t, err := time.Parse(layout, text); err == nil {
			return t.Local(), true
		}
	}
	// Fallback: naive timestamps assumed in local time.
	for _, layout := range []string{
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
	} {
		if t, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return t.Local(), true
		}
	}
	return time.Time{}, false
}

// TimestampSortKey returns Unix milliseconds for descending log sorting.
func TimestampSortKey(value string) int64 {
	t, ok := ParseLogTime(value)
	if !ok {
		return 0
	}
	return t.UnixMilli()
}

// OriginText extracts a readable source reference from OriginOfCondition.
func OriginText(origin any) string {
	if m, ok := origin.(map[string]any); ok {
		for _, k := range []string{"@odata.id", "Uri", "Name"} {
			if s, ok := m[k].(string); ok && s != "" {
				return s
			}
		}
		return ""
	}
	if origin == nil {
		return ""
	}
	return ScalarText(origin, "")
}

// RawJSON formats any JSON value with 2-space indentation.
func RawJSON(data any) string {
	if data == nil {
		return "null"
	}
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", data)
	}
	return string(b)
}

// ErrorMessage extracts a human-readable message from Redfish JSON or HTML error bodies.
func ErrorMessage(body string) string {
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	if parsed, err := ParseJSON([]byte(body)); err == nil {
		if errObj := GetProp(parsed, "error"); errObj != nil {
			if msg := GetString(errObj, "message"); msg != "" {
				return msg
			}
			if ext, ok := GetProp(errObj, "@Message.ExtendedInfo").([]any); ok && len(ext) > 0 {
				if msg := GetString(ext[0], "Message"); msg != "" {
					return msg
				}
			}
		}
		if msg := GetString(parsed, "Message"); msg != "" {
			return msg
		}
		return ""
	}
	text := body
	if strings.Contains(text, "<") && strings.Contains(text, ">") {
		if m := htmlTitleRe.FindStringSubmatch(text); len(m) > 1 {
			return html.UnescapeString(strings.TrimSpace(m[1]))
		}
		text = htmlTagRe.ReplaceAllString(text, " ")
		text = html.UnescapeString(text)
		text = strings.TrimSpace(whitespaceRe.ReplaceAllString(text, " "))
	}
	if len(text) > 500 {
		text = text[:500]
	}
	return text
}

// ActionTarget finds a named Redfish action target URL in a resource JSON object.
func ActionTarget(data any, actionSuffix string) string {
	actions, ok := GetProp(data, "Actions").(map[string]any)
	if !ok {
		return ""
	}
	lowerSuffix := strings.ToLower(actionSuffix)
	for k, v := range actions {
		if strings.HasSuffix(strings.ToLower(k), lowerSuffix) {
			if target := GetString(v, "target"); target != "" {
				return target
			}
		}
	}
	return ""
}
