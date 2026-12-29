package redfish

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// EditableField describes a single leaf property on a Redfish resource.
// ReadOnly fields are shown in a grey disabled box in Edit mode and excluded from PATCH payloads.
type EditableField struct {
	Path        []string
	Key         string // dotted display path, e.g. "Boot.BootSourceOverrideTarget"
	Kind        string // "bool", "enum", "number", "string", "string_list"
	ReadOnly    bool
	OrigBool    bool
	OrigText    string
	OrigNum     float64
	OrigItems   []string
	IsInt       bool
	Allowable   []string
	ArrayGroup  string // e.g. "IPv4StaticAddresses[0]"
	ArrayParent string // e.g. "IPv4StaticAddresses"
	ArrayField  string // e.g. "Address", "SubnetMask", "Gateway"
}

// FieldEdit holds the current UI edit state corresponding to an EditableField.
type FieldEdit struct {
	BoolVal bool
	TextVal string
}

// ResolvePatchTarget determines the effective PATCH target URL, ETag, and whether PATCH is advertised.
// When Allow does not advertise PATCH but @Redfish.Settings.SettingsObject is present (e.g. BIOS),
// SettingsObject is returned as the target.
func ResolvePatchTarget(res *Resource) (targetURL, etag string, allowPatch bool) {
	if res == nil {
		return "", "", false
	}
	targetURL = res.URL
	etag = strings.TrimSpace(res.Header("ETag"))
	if etag == "" && res.Data != nil {
		etag = strings.TrimSpace(GetString(res.Data, "@odata.etag"))
	}
	allow := strings.ToUpper(res.Header("Allow"))
	for _, part := range strings.Split(allow, ",") {
		if strings.TrimSpace(part) == "PATCH" {
			allowPatch = true
			break
		}
	}
	if !allowPatch && res.Data != nil {
		if settings := GetProp(res.Data, "@Redfish.Settings"); settings != nil {
			if so := GetProp(settings, "SettingsObject"); so != nil {
				if link := strings.TrimSpace(GetString(so, "@odata.id")); link != "" {
					targetURL = link
					allowPatch = true
				}
			}
		}
	}
	return targetURL, etag, allowPatch
}

var readOnlyLeafNames = map[string]bool{
	"id":                      true,
	"name":                    true,
	"description":             true,
	"uuid":                    true,
	"serialnumber":            true,
	"partnumber":              true,
	"sku":                     true,
	"manufacturer":            true,
	"model":                   true,
	"firmwareversion":         true,
	"biosversion":             true,
	"redfishversion":          true,
	"powerstate":              true,
	"systemtype":              true,
	"chassistype":             true,
	"managertype":             true,
	"lastresettime":           true,
	"serviceentrypointuuid":   true,
	"permanentmacaddress":     true,
	"linkstatus":              true,
	"maxipv6staticaddresses":  true,
	"maxconcurrentsessions":   true,
	"connecttypessupported":   true,
	"nameservers":             true,
	"hostingroles":            true,
	"fullduplex":              true,
	"speedmbps":               true,
	"architectureid":          true,
	"privateenterpriseid":     true,
	"otpprovisioned":          true,
	"firmwarebuildtype":       true,
	"totalsystemmemorygib":    true,
	"totalsystempersistentmemorygib": true,
	"count":                   true,
	"corecount":               true,
	"health":                  true,
	"healthrollup":            true,
	"state":                   true,
	"date":                    true,
	"created":                 true,
}

var knownEnums = map[string][]string{
	"DHCPv6.OperatingMode":     {"Stateful", "Stateless", "Disabled"},
	"Oem.Ami.HostNameSetting":  {"Manual", "Automatic"},
	"PowerRestorePolicy":       {"AlwaysOn", "AlwaysOff", "LastState"},
	"Oem.Ami.PowerSaveMode":    {"Enable", "Disable"},
	"Boot.BootSourceOverrideEnabled": {"Disabled", "Once", "Continuous"},
	"Boot.BootSourceOverrideMode":    {"Legacy", "UEFI"},
	"SNMP.AuthenticationProtocol":    {"Account", "CommunityString"},
	"SNMP.EncryptionProtocol":        {"Account", "None"},
}

var writableNullableKeys = map[string]bool{
	"HostName":                     true,
	"AssetTag":                     true,
	"IPv6DefaultGateway":           true,
	"BootNext":                     true,
	"UefiTargetBootSourceOverride": true,
	"HttpBootUri":                  true,
	"IPv6Router":                   true,
}

// ExtractEditableFields recursively walks a Redfish JSON object and returns editable
// properties first (sorted), followed by read-only properties (sorted) so the UI can
// display non-editable properties in grey disabled boxes.
func ExtractEditableFields(data any) []EditableField {
	root, ok := data.(map[string]any)
	if !ok {
		return nil
	}
	odataType := strings.ToLower(GetString(root, "@odata.type"))
	isEth := strings.Contains(odataType, "ethernetinterface")

	var out []EditableField
	walkEditableFields(root, nil, &out)

	// Special BMC IP support on EthernetInterface: always expose static IPv4 settings
	// even when currently running DHCP (pre-filled from IPv4Addresses[0]).
	if isEth {
		injectStaticIPv4Fields(root, &out)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ReadOnly != out[j].ReadOnly {
			return !out[i].ReadOnly
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func injectStaticIPv4Fields(root map[string]any, out *[]EditableField) {
	existing := make(map[string]bool, len(*out))
	for _, f := range *out {
		existing[f.Key] = true
	}

	var addr, mask, gw string
	if arr, ok := root["IPv4StaticAddresses"].([]any); ok && len(arr) > 0 {
		if obj, ok := arr[0].(map[string]any); ok {
			addr = GetString(obj, "Address")
			mask = GetString(obj, "SubnetMask")
			gw = GetString(obj, "Gateway")
		}
	}
	if addr == "" && mask == "" && gw == "" {
		if arr, ok := root["IPv4Addresses"].([]any); ok && len(arr) > 0 {
			if obj, ok := arr[0].(map[string]any); ok {
				addr = GetString(obj, "Address")
				mask = GetString(obj, "SubnetMask")
				gw = GetString(obj, "Gateway")
			}
		}
	}

	specs := []struct {
		field string
		val   string
	}{
		{"Address", addr},
		{"SubnetMask", mask},
		{"Gateway", gw},
	}
	for _, sp := range specs {
		key := "IPv4StaticAddresses[0]." + sp.field
		if existing[key] {
			continue
		}
		*out = append(*out, EditableField{
			Path:        []string{"IPv4StaticAddresses", "0", sp.field},
			Key:         key,
			Kind:        "string",
			ReadOnly:    false,
			OrigText:    sp.val,
			ArrayGroup:  "IPv4StaticAddresses[0]",
			ArrayParent: "IPv4StaticAddresses",
			ArrayField:  sp.field,
		})
	}

	// Expose existing IPv6StaticAddresses entries if present.
	if arr, ok := root["IPv6StaticAddresses"].([]any); ok {
		for idx, item := range arr {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			grp := fmt.Sprintf("IPv6StaticAddresses[%d]", idx)
			if !existing[grp+".Address"] {
				*out = append(*out, EditableField{
					Path:        []string{"IPv6StaticAddresses", strconv.Itoa(idx), "Address"},
					Key:         grp + ".Address",
					Kind:        "string",
					ReadOnly:    false,
					OrigText:    GetString(obj, "Address"),
					ArrayGroup:  grp,
					ArrayParent: "IPv6StaticAddresses",
					ArrayField:  "Address",
				})
			}
			if pl, ok := obj["PrefixLength"]; ok && pl != nil && !existing[grp+".PrefixLength"] {
				orig := ScalarText(pl, "PrefixLength")
				var numVal float64
				switch pv := pl.(type) {
				case json.Number:
					numVal, _ = pv.Float64()
				case float64:
					numVal = pv
				}
				*out = append(*out, EditableField{
					Path:        []string{"IPv6StaticAddresses", strconv.Itoa(idx), "PrefixLength"},
					Key:         grp + ".PrefixLength",
					Kind:        "number",
					ReadOnly:    false,
					OrigNum:     numVal,
					OrigText:    orig,
					IsInt:       true,
					ArrayGroup:  grp,
					ArrayParent: "IPv6StaticAddresses",
					ArrayField:  "PrefixLength",
				})
			}
		}
	}
}

func isReadOnlyPath(path []string, key string) bool {
	if len(path) == 0 {
		return true
	}
	top := path[0]
	if top == "Status" || top == "MemorySummary" || top == "ProcessorSummary" {
		return true
	}
	if strings.HasPrefix(top, "IPv4Addresses") || strings.HasPrefix(top, "IPv6Addresses") {
		return true
	}
	if len(path) >= 2 && path[0] == "SNMP" && path[1] == "EngineId" {
		return true
	}
	return readOnlyLeafNames[strings.ToLower(key)]
}

func walkEditableFields(obj map[string]any, prefix []string, out *[]EditableField) {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		if strings.HasPrefix(k, "@odata.") || strings.HasPrefix(k, "@Redfish.") || strings.Contains(k, "@") {
			continue
		}
		if k == "Actions" || k == "Links" || k == "Members" {
			continue
		}

		v := obj[k]
		path := make([]string, len(prefix)+1)
		copy(path, prefix)
		path[len(prefix)] = k
		displayKey := strings.Join(path, ".")
		allow := allowableValues(obj, k)
		if len(allow) == 0 {
			allow = knownEnums[displayKey]
		}
		ro := isReadOnlyPath(path, k) && len(allow) == 0

		switch val := v.(type) {
		case nil:
			if writableNullableKeys[k] || len(allow) > 0 {
				kind := "string"
				if len(allow) > 0 {
					kind = "enum"
				}
				*out = append(*out, EditableField{
					Path:      path,
					Key:       displayKey,
					Kind:      kind,
					ReadOnly:  false,
					OrigText:  "",
					Allowable: allow,
				})
			} else {
				*out = append(*out, EditableField{
					Path:     path,
					Key:      displayKey,
					Kind:     "string",
					ReadOnly: true,
					OrigText: "",
				})
			}
		case bool:
			*out = append(*out, EditableField{
				Path:     path,
				Key:      displayKey,
				Kind:     "bool",
				ReadOnly: ro,
				OrigBool: val,
				OrigText: strconv.FormatBool(val),
			})
		case json.Number:
			origText := val.String()
			numVal, _ := val.Float64()
			isInt := !strings.ContainsAny(origText, ".eE")
			*out = append(*out, EditableField{
				Path:     path,
				Key:      displayKey,
				Kind:     "number",
				ReadOnly: ro,
				OrigNum:  numVal,
				OrigText: origText,
				IsInt:    isInt,
			})
		case float64:
			isInt := val == float64(int64(val)) && !strings.ContainsRune(strconv.FormatFloat(val, 'f', -1, 64), '.')
			origText := strconv.FormatFloat(val, 'f', -1, 64)
			if isInt {
				origText = strconv.FormatInt(int64(val), 10)
			}
			*out = append(*out, EditableField{
				Path:     path,
				Key:      displayKey,
				Kind:     "number",
				ReadOnly: ro,
				OrigNum:  val,
				OrigText: origText,
				IsInt:    isInt,
			})
		case string:
			kind := "string"
			if len(allow) > 0 {
				kind = "enum"
			}
			*out = append(*out, EditableField{
				Path:      path,
				Key:       displayKey,
				Kind:      kind,
				ReadOnly:  ro,
				OrigText:  val,
				Allowable: allow,
			})
		case map[string]any:
			if isPureOdataLink(val) {
				continue
			}
			if len(path) < 4 {
				walkEditableFields(val, path, out)
			}
		case []any:
			// Handle string arrays (e.g. StaticNameServers, NTP.NTPServers, Boot.BootOrder)
			if items, ok := stringSliceFromAny(val); ok {
				roArr := ro || k == "NameServers" || k == "ConnectTypesSupported" || k == "HostingRoles"
				*out = append(*out, EditableField{
					Path:      path,
					Key:       displayKey,
					Kind:      "string_list",
					ReadOnly:  roArr,
					OrigItems: items,
					OrigText:  strings.Join(items, ", "),
				})
				continue
			}
			// Show IPv4Addresses / IPv6Addresses entries explicitly as read-only reference boxes.
			if k == "IPv4Addresses" || k == "IPv6Addresses" {
				for idx, item := range val {
					objItem, ok := item.(map[string]any)
					if !ok {
						continue
					}
					for _, subK := range sortedMapKeys(objItem) {
						subVal := objItem[subK]
						subKey := fmt.Sprintf("%s[%d].%s", displayKey, idx, subK)
						*out = append(*out, EditableField{
							Path:     []string{k, strconv.Itoa(idx), subK},
							Key:      subKey,
							Kind:     "string",
							ReadOnly: true,
							OrigText: ScalarText(subVal, subK),
						})
					}
				}
			}
		}
	}
}

func stringSliceFromAny(arr []any) ([]string, bool) {
	if len(arr) == 0 {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if item == nil {
			continue
		}
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func allowableValues(parent map[string]any, key string) []string {
	raw, ok := parent[key+"@Redfish.AllowableValues"].([]any)
	if !ok || len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func isPureOdataLink(m map[string]any) bool {
	if _, hasID := m["@odata.id"]; !hasID {
		return false
	}
	for k := range m {
		if !strings.HasPrefix(k, "@odata.") {
			return false
		}
	}
	return true
}

// BuildPatchPayload constructs a minimal nested JSON PATCH body containing only modified
// editable fields, preserving original JSON types. Handles IPv4StaticAddresses[0] grouping
// (automatically disabling DHCPv4.DHCPEnabled when a static IP is modified) and string_list arrays.
func BuildPatchPayload(fields []EditableField, edits []FieldEdit) ([]byte, int, error) {
	if len(fields) != len(edits) {
		return nil, 0, fmt.Errorf("edit count mismatch: %d fields vs %d edits", len(fields), len(edits))
	}
	patch := make(map[string]any)
	changed := 0
	dirtyGroups := make(map[string]bool)
	groupParent := make(map[string]string)

	for i, f := range fields {
		if f.ReadOnly {
			continue
		}
		e := edits[i]
		if f.ArrayGroup != "" {
			if e.TextVal != f.OrigText {
				dirtyGroups[f.ArrayGroup] = true
				groupParent[f.ArrayGroup] = f.ArrayParent
			}
			continue
		}
		switch f.Kind {
		case "bool":
			if e.BoolVal != f.OrigBool {
				setNested(patch, f.Path, e.BoolVal)
				changed++
			}
		case "number":
			raw := strings.TrimSpace(e.TextVal)
			if raw == f.OrigText {
				continue
			}
			if raw == "" {
				return nil, 0, fmt.Errorf("field %s cannot be empty", f.Key)
			}
			if f.IsInt {
				iv, err := strconv.ParseInt(raw, 10, 64)
				if err == nil {
					setNested(patch, f.Path, iv)
					changed++
					continue
				}
			}
			fv, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				return nil, 0, fmt.Errorf("field %s expects a number, got %q", f.Key, raw)
			}
			setNested(patch, f.Path, fv)
			changed++
		case "string_list":
			parts := splitCSVItems(e.TextVal)
			if slicesEqual(parts, f.OrigItems) {
				continue
			}
			setNested(patch, f.Path, parts)
			changed++
		default: // "string", "enum"
			if e.TextVal != f.OrigText {
				setNested(patch, f.Path, e.TextVal)
				changed++
			}
		}
	}

	// Emit complete static IP object(s) for any modified ArrayGroup.
	if len(dirtyGroups) > 0 {
		parentObjs := make(map[string][]map[string]any)
		for grp, parent := range groupParent {
			if !dirtyGroups[grp] {
				continue
			}
			obj := make(map[string]any)
			for i, f := range fields {
				if f.ArrayGroup != grp {
					continue
				}
				raw := strings.TrimSpace(edits[i].TextVal)
				if raw == "" {
					continue
				}
				if f.Kind == "number" {
					if iv, err := strconv.ParseInt(raw, 10, 64); err == nil {
						obj[f.ArrayField] = iv
					} else if fv, err := strconv.ParseFloat(raw, 64); err == nil {
						obj[f.ArrayField] = fv
					} else {
						return nil, 0, fmt.Errorf("field %s expects a number, got %q", f.Key, raw)
					}
				} else {
					obj[f.ArrayField] = raw
				}
				if edits[i].TextVal != f.OrigText {
					changed++
				}
			}
			if len(obj) > 0 {
				parentObjs[parent] = append(parentObjs[parent], obj)
			}
		}
		for parent, arr := range parentObjs {
			patch[parent] = arr
			// Auto-disable DHCPv4 when applying a static IPv4 address if DHCP was enabled.
			if parent == "IPv4StaticAddresses" {
				for _, f := range fields {
					if f.Key == "DHCPv4.DHCPEnabled" && f.OrigBool {
						if _, alreadySet := patch["DHCPv4"]; !alreadySet {
							patch["DHCPv4"] = map[string]any{"DHCPEnabled": false}
						}
						break
					}
				}
			}
		}
	}

	if changed == 0 {
		return nil, 0, nil
	}
	b, err := json.MarshalIndent(patch, "", "  ")
	if err != nil {
		return nil, 0, err
	}
	return b, changed, nil
}

func splitCSVItems(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		t := strings.TrimSpace(p)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func setNested(root map[string]any, path []string, val any) {
	cur := root
	for i := 0; i < len(path)-1; i++ {
		seg := path[i]
		next, ok := cur[seg].(map[string]any)
		if !ok {
			next = make(map[string]any)
			cur[seg] = next
		}
		cur = next
	}
	cur[path[len(path)-1]] = val
}

// ExtendedInfoMessage extracts readable messages from Redfish @Message.ExtendedInfo if present.
func ExtendedInfoMessage(data any) string {
	arr, ok := GetProp(data, "@Message.ExtendedInfo").([]any)
	if !ok || len(arr) == 0 {
		return ""
	}
	parts := make([]string, 0, len(arr))
	for _, item := range arr {
		m := strings.TrimSpace(GetString(item, "Message"))
		if m != "" {
			parts = append(parts, m)
		}
	}
	return strings.Join(parts, "; ")
}
