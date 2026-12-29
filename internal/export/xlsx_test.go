package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestBuildXLSXValidOOXMLAndSanitization(t *testing.T) {
	sheets := []XLSXSheet{
		{
			Name:    "Summary",
			Headers: []string{"Host", "Note"},
			Rows: [][]string{
				{"bmc-01", "A & B <tag> \"quote\"\x00\x07\tok"},
			},
		},
		{
			Name:    "Bad:Name/With?Chars*[Long]_1234567890",
			Headers: []string{"Field"},
			Rows:    [][]string{{"value"}},
		},
		{
			Name:    "Bad:Name/With?Chars*[Long]_1234567890",
			Headers: []string{"Field"},
			Rows:    [][]string{{"value2"}},
		},
	}

	data, err := BuildXLSX(sheets)
	if err != nil {
		t.Fatalf("BuildXLSX failed: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("invalid zip output: %v", err)
	}

	xmlFiles := make(map[string]string)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s failed: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s failed: %v", f.Name, err)
		}
		// Ensure every XML entry parses strictly.
		var doc any
		if err := xml.Unmarshal(b, &doc); err != nil {
			t.Fatalf("invalid XML in %s: %v\n%s", f.Name, err, string(b))
		}
		xmlFiles[f.Name] = string(b)
	}

	for _, req := range []string{
		"[Content_Types].xml",
		"_rels/.rels",
		"xl/workbook.xml",
		"xl/_rels/workbook.xml.rels",
		"xl/styles.xml",
		"xl/worksheets/sheet1.xml",
		"xl/worksheets/sheet2.xml",
		"xl/worksheets/sheet3.xml",
	} {
		if _, ok := xmlFiles[req]; !ok {
			t.Fatalf("missing required OOXML entry %s", req)
		}
	}

	s1 := xmlFiles["xl/worksheets/sheet1.xml"]
	if !strings.Contains(s1, "A &amp; B &lt;tag&gt;") {
		t.Fatalf("expected XML-escaped text in sheet1, got: %s", s1)
	}
	if strings.ContainsRune(s1, '\x00') || strings.ContainsRune(s1, '\x07') {
		t.Fatalf("illegal XML control char leaked into sheet1")
	}

	wb := xmlFiles["xl/workbook.xml"]
	if !strings.Contains(wb, " (2)") {
		t.Fatalf("expected deduplicated sheet name suffix in workbook.xml: %s", wb)
	}
}

func TestFormatBOMXLSX(t *testing.T) {
	res := BOMResult{
		TemplateHost: "10.1.6.101",
		Categories: []BOMCategorySpec{
			{Key: "cpu", Label: "CPU Processors", Fields: []string{"Model", "SerialNumber"}},
			{Key: "gpu", Label: "GPU Processors", Fields: []string{"UnusedGPUField"}},
			{Key: "memory", Label: "Memory / GPU Memory", Fields: []string{"CapacityMiB", "PartNumber", "Serial Number"}},
		},
		Hosts: []BOMHostResult{
			{
				Host: "10.1.6.101",
				Items: map[string][]BOMItem{
					"cpu":    {{Name: "CPU0", Values: []string{"Xeon 8558", "SN-CPU-0"}}},
					"memory": {{Name: "DIMM_A1", Values: []string{"65536", "M321R8GA0", "SN-MEM-0"}}},
				},
			},
			{
				Host:   "10.1.6.102",
				Errors: []string{"memory timeout"},
				Items: map[string][]BOMItem{
					"cpu": {{Name: "CPU0", Values: []string{"Xeon 8558", "SN-CPU-1"}}},
				},
			},
		},
	}

	data, err := FormatBOMXLSX(res)
	if err != nil {
		t.Fatalf("FormatBOMXLSX failed: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("invalid xlsx zip: %v", err)
	}
	contents := make(map[string]string)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s failed: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s failed: %v", f.Name, err)
		}
		var doc any
		if err := xml.Unmarshal(b, &doc); err != nil {
			t.Fatalf("invalid XML in %s: %v\n%s", f.Name, err, string(b))
		}
		contents[f.Name] = string(b)
	}

	if !strings.Contains(contents["xl/workbook.xml"], `name="BOM"`) {
		t.Fatalf("expected single sheet named BOM, got: %s", contents["xl/workbook.xml"])
	}
	if _, exists := contents["xl/worksheets/sheet2.xml"]; exists {
		t.Fatalf("expected exactly 1 worksheet, found sheet2.xml")
	}

	sheet1 := contents["xl/worksheets/sheet1.xml"]
	if !strings.Contains(sheet1, `<autoFilter ref="A1:`) {
		t.Fatalf("expected autoFilter element in sheet1.xml: %s", sheet1)
	}
	if strings.Contains(sheet1, "UnusedGPUField") {
		t.Fatalf("empty category should not add unused columns when other categories have items")
	}
	for _, want := range []string{"Host", "Category", "Item", "Model", "PartNumber", "SerialNumber", "CapacityMiB", "SN-CPU-0", "SN-CPU-1", "M321R8GA0", "SN-MEM-0", "Errors", "memory timeout"} {
		if !strings.Contains(sheet1, want) {
			t.Fatalf("missing %q in single BOM sheet: %s", want, sheet1)
		}
	}
	// Verify SerialNumber and "Serial Number" were deduplicated into a single header column.
	if strings.Count(sheet1, ">SerialNumber</t>") != 1 || strings.Contains(sheet1, ">Serial Number</t>") {
		t.Fatalf("expected SerialNumber and Serial Number to merge into one column: %s", sheet1)
	}
}

func TestEvalBOMRowFiltering(t *testing.T) {
	fields := []string{"Manufacturer", "Model", "Name", "Serial Number"}
	powerRows := []map[string]string{
		{"Name": "PowerSubsytem"},
		{"Name": "PS2_Status"},
		{"Manufacturer": "DELTA", "Model": "DPS-3000AB-25 H", "Name": "PS2_Status", "Serial Number": "MOWD2530044728"},
		{"Name": "P_12V"},
	}
	normRows := make([]map[string]string, len(powerRows))
	for i, r := range powerRows {
		nr := make(map[string]string, len(r))
		for k, v := range r {
			nr[NormalizeBOMKey(k)] = v
		}
		normRows[i] = nr
	}

	// 1. requireAll = true keeps ONLY the full DELTA PSU row.
	var keptAll []string
	for i := range powerRows {
		if vals, keep := EvalBOMRow(powerRows[i], normRows[i], fields, true, nil); keep {
			keptAll = append(keptAll, vals[3])
		}
	}
	if len(keptAll) != 1 || keptAll[0] != "MOWD2530044728" {
		t.Fatalf("expected only DELTA PSU row with requireAll=true, got %v", keptAll)
	}

	// 2. Specific required field (Serial Number) keeps only rows having Serial Number.
	var keptReq []string
	req := map[string]bool{"serialnumber": true}
	for i := range powerRows {
		if vals, keep := EvalBOMRow(powerRows[i], normRows[i], fields, false, req); keep {
			keptReq = append(keptReq, vals[3])
		}
	}
	if len(keptReq) != 1 || keptReq[0] != "MOWD2530044728" {
		t.Fatalf("expected only row with Serial Number required, got %v", keptReq)
	}

	// 3. Default OR mode drops completely empty rows and keeps rows with >= 1 non-empty field.
	emptyRow := map[string]string{"Name": "   "}
	emptyNorm := map[string]string{"name": "   "}
	if _, keep := EvalBOMRow(emptyRow, emptyNorm, fields, false, nil); keep {
		t.Fatalf("expected whitespace-only row to be skipped in default OR mode")
	}
	if _, keep := EvalBOMRow(powerRows[3], normRows[3], fields, false, nil); !keep {
		t.Fatalf("expected row with non-empty Name to be kept in default OR mode")
	}
}

func TestBOMScopeAndItemFilter(t *testing.T) {
	type item struct {
		url, id, name string
	}
	items := []item{
		{"/redfish/v1/Chassis/HGX_Chassis_0", "HGX_Chassis_0", "Chassis_0"},
		{"/redfish/v1/Chassis/HGX_BMC_0", "HGX_BMC_0", "HGX_BMC_0"},
		{"/redfish/v1/Chassis/HGX_ERoT_BMC_0", "HGX_ERoT_BMC_0", "HGX_ERoT_BMC_0"},
		{"/redfish/v1/Chassis/HGX_GPU_SXM_1", "HGX_GPU_SXM_1", "GPU_SXM_1"},
		{"/redfish/v1/Chassis/Self", "Self", "Computer System Chassis"},
		{"/redfish/v1/Systems/HGX_Baseboard_0", "HGX_Baseboard_0", "HGX_Baseboard_0"},
		{"/redfish/v1/Systems/Self", "Self", "System"},
		{"/redfish/v1/Managers/HGX_BMC_0", "HGX_BMC_0", "OpenBmc Manager"},
		{"/redfish/v1/Managers/Self", "Self", "Manager"},
	}

	match := func(scope, filter string) []string {
		var out []string
		for _, it := range items {
			if MatchesBOMScope(scope, filter, it.url, it.id, it.name) {
				out = append(out, it.url)
			}
		}
		return out
	}

	hostOnly := match("host", "")
	if len(hostOnly) != 3 {
		t.Fatalf("expected 3 host-only Self items, got %v", hostOnly)
	}
	for _, u := range hostOnly {
		if !strings.HasSuffix(u, "/Self") {
			t.Fatalf("unexpected HGX item in host scope: %s", u)
		}
	}

	hgxOnly := match("hgx", "")
	if len(hgxOnly) != 6 {
		t.Fatalf("expected 6 HGX items, got %v", hgxOnly)
	}
	for _, u := range hgxOnly {
		if strings.HasSuffix(u, "/Self") {
			t.Fatalf("unexpected Self item in hgx scope: %s", u)
		}
	}

	chassisPick := match("", "Self, HGX_Chassis_0")
	wantPick := map[string]bool{
		"/redfish/v1/Chassis/Self":          true,
		"/redfish/v1/Chassis/HGX_Chassis_0": true,
		"/redfish/v1/Systems/Self":          true,
		"/redfish/v1/Managers/Self":         true,
	}
	if len(chassisPick) != len(wantPick) {
		t.Fatalf("expected %d items for Self, HGX_Chassis_0, got %v", len(wantPick), chassisPick)
	}
	for _, u := range chassisPick {
		if !wantPick[u] {
			t.Fatalf("unexpected item %s for include filter", u)
		}
	}

	excluded := match("", "-ERoT, -Retimer")
	for _, u := range excluded {
		if strings.Contains(strings.ToLower(u), "erot") {
			t.Fatalf("ERoT item should have been excluded: %s", u)
		}
	}
	if len(excluded) != len(items)-1 {
		t.Fatalf("expected %d items after excluding ERoT, got %v", len(items)-1, excluded)
	}
}
