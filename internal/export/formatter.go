package export

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
)

// SafeFileHost sanitizes a host string for use in exported filenames.
func SafeFileHost(host string) string {
	var b strings.Builder
	for _, r := range host {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" {
		return "bmc"
	}
	return out
}

// FormatOverview builds a UTF-8 text report for the overview page.
func FormatOverview(host string, root *redfish.Resource, owners []redfish.OwnerResource, errs []string) string {
	var b strings.Builder
	b.WriteString("BMC Redfish Viewer Summary\n")
	fmt.Fprintf(&b, "Host: %s\n", host)
	if root != nil {
		fmt.Fprintf(&b, "URL: %s\n", root.URL)
		for _, pair := range redfish.SummaryPairs(root.Data) {
			fmt.Fprintf(&b, "%s: %s\n", pair.Name, pair.Value)
		}
	}
	for _, owner := range owners {
		label := redfish.RootLabels[owner.Kind]
		if label == "" {
			label = owner.Kind
		}
		fmt.Fprintf(&b, "\n%s/%s\n", label, owner.Name())
		for _, pair := range redfish.SummaryPairs(owner.Data) {
			fmt.Fprintf(&b, "  %s: %s\n", pair.Name, pair.Value)
		}
		fmt.Fprintf(&b, "  Resource: %s\n", owner.URL)
	}
	appendErrors(&b, errs)
	return b.String()
}

// FormatOverviewJSON builds raw JSON export for the overview page.
func FormatOverviewJSON(root *redfish.Resource, owners []redfish.OwnerResource) string {
	resources := make([]map[string]any, 0, len(owners))
	for _, owner := range owners {
		resources = append(resources, map[string]any{
			"Kind": owner.Kind,
			"Url":  owner.URL,
			"Data": owner.Data,
		})
	}
	var rootData any
	if root != nil {
		rootData = root.Data
	}
	return redfish.RawJSON(map[string]any{
		"ServiceRoot": rootData,
		"Resources":   resources,
	})
}

// FormatLogs builds a UTF-8 text report for queried log entries.
func FormatLogs(host, title string, records []redfish.LogRecord, errs []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Host: %s\n%s\n%d logs (newest first)\n", host, title, len(records))
	for _, r := range records {
		fmt.Fprintf(&b, "\n[%s] [%s] %s/%s\n", r.Timestamp, r.Severity, r.Service.Name(), r.EntryID)
		fmt.Fprintf(&b, "  Message: %s\n", r.Message)
		if r.MessageID != "" {
			fmt.Fprintf(&b, "  Message ID: %s\n", r.MessageID)
		}
		if r.Origin != "" {
			fmt.Fprintf(&b, "  Source: %s\n", r.Origin)
		}
		if r.Resolution != "" {
			fmt.Fprintf(&b, "  Recommended action: %s\n", r.Resolution)
		}
	}
	if len(records) == 0 {
		b.WriteString("\nNo matching log entries.\n")
	}
	appendErrors(&b, errs)
	return b.String()
}

// FormatLogsJSON exports filtered log entries as indented JSON.
func FormatLogsJSON(records []redfish.LogRecord) string {
	arr := make([]any, 0, len(records))
	for _, r := range records {
		arr = append(arr, r.Data)
	}
	return redfish.RawJSON(arr)
}

// FormatComponents builds a UTF-8 text report for components, including GPU DRAM MemoryMetrics.
func FormatComponents(host, key string, items []redfish.ComponentItem, errs []string) string {
	var b strings.Builder
	label := redfish.ComponentLabel(key)
	fmt.Fprintf(&b, "Host: %s\n%s: %d items\n", host, label, len(items))
	for i, item := range items {
		fmt.Fprintf(&b, "\n[%d] %s\n", i+1, item.Name())
		if item.URL != "" {
			fmt.Fprintf(&b, "  Resource: %s\n", item.URL)
		}
		for _, pair := range item.Properties() {
			fmt.Fprintf(&b, "  %s: %s\n", pair.Name, pair.Value)
		}
		if item.IsGPU() && item.Metrics != nil {
			b.WriteString("  MemoryMetrics:\n")
			for _, pair := range redfish.Flatten(item.Metrics, "", nil) {
				fmt.Fprintf(&b, "    %s: %s\n", pair.Name, pair.Value)
			}
		}
	}
	if len(items) == 0 {
		b.WriteString("\nNo components found.\n")
	}
	appendErrors(&b, errs)
	return b.String()
}

// FormatComponentsJSON exports component entries including GPU MemoryMetrics when present.
func FormatComponentsJSON(items []redfish.ComponentItem) string {
	arr := make([]any, 0, len(items))
	for _, item := range items {
		if item.IsGPU() && item.Metrics != nil {
			arr = append(arr, map[string]any{
				"Url":           item.URL,
				"Data":          item.Data,
				"MemoryMetrics": item.Metrics,
			})
			continue
		}
		arr = append(arr, item.Data)
	}
	data, err := json.MarshalIndent(arr, "", "  ")
	if err != nil {
		return "[]"
	}
	return string(data)
}

// FormatResource builds a UTF-8 text report for a single Redfish resource.
func FormatResource(host string, res *redfish.Resource) string {
	if res == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Host: %s\nResource: %s\nURL: %s\nHTTP: %d\n",
		host, redfish.ResourceName(res.Data, res.URL), res.URL, res.StatusCode)
	if allow := res.Header("Allow"); allow != "" {
		fmt.Fprintf(&b, "Allowed methods: %s\n", allow)
	}
	if res.Data != nil {
		skip := map[string]struct{}{"@odata.context": {}, "@odata.etag": {}}
		for _, row := range redfish.Flatten(res.Data, "", skip) {
			fmt.Fprintf(&b, "%s: %s\n", row.Name, row.Value)
		}
		b.WriteString("\nRaw JSON:\n")
		b.WriteString(redfish.RawJSON(res.Data))
		b.WriteByte('\n')
	} else if res.Text != "" {
		fmt.Fprintf(&b, "Content type: %s\n%s\n", res.ContentType, res.Text)
	}
	return b.String()
}

func appendErrors(b *strings.Builder, errs []string) {
	if len(errs) == 0 {
		return
	}
	b.WriteString("\nRead errors:\n")
	for _, e := range errs {
		fmt.Fprintf(b, "- %s\n", e)
	}
}
