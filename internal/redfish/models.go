package redfish

import (
	"fmt"
	"strings"
)

// Error represents a structured Redfish or HTTP failure.
type Error struct {
	Message    string
	URL        string
	StatusCode int
	Err        error
}

func (e *Error) Error() string {
	var b strings.Builder
	if e.StatusCode > 0 {
		fmt.Fprintf(&b, "HTTP %d ", e.StatusCode)
	}
	b.WriteString(e.Message)
	if e.URL != "" {
		fmt.Fprintf(&b, " [%s]", e.URL)
	}
	return b.String()
}

func (e *Error) Unwrap() error { return e.Err }

// Resource is a fetched Redfish HTTP resource.
type Resource struct {
	URL         string
	StatusCode  int
	Headers     map[string]string
	Data        any
	Text        string
	ContentType string
}

// Header performs a case-insensitive header lookup.
func (r *Resource) Header(name string) string {
	if r == nil {
		return ""
	}
	for k, v := range r.Headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// Member represents a single member of a Redfish collection.
type Member struct {
	URL  string
	Data any
}

// OwnerResource represents a System, Chassis, or Manager resource.
type OwnerResource struct {
	Kind string
	URL  string
	Data any
}

// Name returns the display name of the owner resource.
func (o OwnerResource) Name() string {
	return ResourceName(o.Data, o.URL)
}

// LogService represents a discovered Redfish LogService.
type LogService struct {
	Owner string
	URL   string
	Data  any
}

// Name returns the log service display name.
func (s LogService) Name() string {
	return ResourceName(s.Data, s.URL)
}

// DisplayName returns Owner/Name for disambiguation.
func (s LogService) DisplayName() string {
	return s.Owner + "/" + s.Name()
}

// LogRecord holds a parsed log entry ready for UI display and export.
type LogRecord struct {
	Service    LogService
	URL        string
	Data       any
	Timestamp  string
	SortKey    int64
	Severity   string
	EntryID    string
	Message    string
	MessageID  string
	Origin     string
	Resolution string
	RawJSON    string
}

// LogQueryResult aggregates matched records and non-fatal read errors.
type LogQueryResult struct {
	Records []LogRecord
	Errors  []string
}

// PropertyRow is a flattened key/value pair for display.
type PropertyRow struct {
	Name  string
	Value string
}

// ComponentItem holds a single component entry (and optional GPU DRAM MemoryMetrics).
type ComponentItem struct {
	URL     string
	Data    any
	Metrics any
}

// IsGPU reports whether this memory item represents GPU DRAM.
func (c ComponentItem) IsGPU() bool {
	if strings.Contains(strings.ToLower(c.URL), "/systems/hgx_baseboard_0/memory/gpu_") {
		return true
	}
	idName := strings.ToLower(GetString(c.Data, "Id") + " " + GetString(c.Data, "Name"))
	return strings.Contains(idName, "gpu") && strings.Contains(idName, "dram")
}

// KindLabel returns "GPU Memory" for GPU DRAM entries.
func (c ComponentItem) KindLabel() string {
	if c.IsGPU() {
		return "GPU Memory"
	}
	return ""
}

// Name returns the display title for this component.
func (c ComponentItem) Name() string {
	base := ResourceName(c.Data, c.URL)
	if c.IsGPU() {
		return "GPU Memory · " + base
	}
	return base
}

// Summary returns a compact one-line summary.
func (c ComponentItem) Summary() string {
	if c.IsGPU() && c.Metrics != nil {
		return SummaryText(c.Metrics)
	}
	return SummaryText(c.Data)
}

// Properties returns prioritized summary rows.
func (c ComponentItem) Properties() []PropertyRow {
	return SummaryPairs(c.Data)
}

// AllProperties returns all flattened rows for detail inspection.
func (c ComponentItem) AllProperties() []PropertyRow {
	return Flatten(c.Data, "", nil)
}

// MetricsProperties returns flattened rows for GPU DRAM MemoryMetrics.
func (c ComponentItem) MetricsProperties() []PropertyRow {
	return Flatten(c.Metrics, "", nil)
}

// ComponentResult holds the items and errors for a component category query.
type ComponentResult struct {
	Key    string
	Items  []ComponentItem
	Errors []string
}

// ComponentCategory defines a browsable component category.
type ComponentCategory struct {
	Key   string
	Label string
}

// ComponentCategories lists all supported component categories in display order.
var ComponentCategories = []ComponentCategory{
	{Key: "system", Label: "Computer System"},
	{Key: "chassis", Label: "Chassis"},
	{Key: "bmc", Label: "BMC Controller"},
	{Key: "cpu", Label: "CPU Processors"},
	{Key: "gpu", Label: "GPU Processors"},
	{Key: "memory", Label: "Memory / GPU Memory"},
	{Key: "storage", Label: "Storage"},
	{Key: "network", Label: "Network Interfaces"},
	{Key: "pcie", Label: "PCIe Devices"},
	{Key: "bios", Label: "BIOS"},
	{Key: "fan", Label: "Fans"},
	{Key: "power", Label: "Power"},
	{Key: "sensor", Label: "Sensors"},
	{Key: "firmware", Label: "Firmware Inventory"},
	{Key: "account", Label: "Accounts"},
	{Key: "certificate", Label: "Certificates"},
	{Key: "event", Label: "Event Service"},
	{Key: "task", Label: "Tasks"},
}

// ComponentLabel returns the human label for a component key.
func ComponentLabel(key string) string {
	for _, cat := range ComponentCategories {
		if cat.Key == key {
			return cat.Label
		}
	}
	return key
}

// CollectionOptions controls concurrent collection fetching.
type CollectionOptions struct {
	Expand     bool
	Limit      int
	TailFirst  bool
	Workers    int
	Retries    *int
	OnProgress func(done, total int, url string)
}

// ConnectionProgress reports batch connection progress.
type ConnectionProgress struct {
	Completed int
	Total     int
	Host      string
}
