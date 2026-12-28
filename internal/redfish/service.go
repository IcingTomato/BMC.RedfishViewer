package redfish

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
)

const (
	HgxLogServiceURL = "/redfish/v1/Systems/HGX_Baseboard_0/LogServices/EventLog"
	HgxLogEntriesURL = "/redfish/v1/Systems/HGX_Baseboard_0/LogServices/EventLog/Entries"
)

// Service provides higher-level Redfish discovery for owners, logs, and components.
type Service struct {
	Client *Client

	mu              sync.Mutex
	owners          []OwnerResource
	logServices     []LogService
	discoveryErrors []string
}

// NewService wraps a Redfish Client.
func NewService(client *Client) *Service {
	return &Service{Client: client}
}

// Reset clears cached discovery state and HTTP cache.
func (s *Service) Reset() {
	s.Client.ClearCache()
	s.mu.Lock()
	s.owners = nil
	s.logServices = nil
	s.discoveryErrors = nil
	s.mu.Unlock()
}

// DiscoveryErrors returns a snapshot of discovery errors encountered so far.
func (s *Service) DiscoveryErrors() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.discoveryErrors))
	copy(out, s.discoveryErrors)
	return out
}

func (s *Service) addDiscoveryError(msg string) {
	s.mu.Lock()
	s.discoveryErrors = append(s.discoveryErrors, msg)
	s.mu.Unlock()
}

// Root fetches /redfish/v1/.
func (s *Service) Root(ctx context.Context, refresh bool) (any, error) {
	return s.Client.GetJSON(ctx, "/redfish/v1/", refresh, nil)
}

// Owners concurrently fetches Systems, Chassis, and Managers collections.
func (s *Service) Owners(ctx context.Context, refresh bool) ([]OwnerResource, error) {
	s.mu.Lock()
	if s.owners != nil && !refresh {
		cached := s.owners
		s.mu.Unlock()
		return cached, nil
	}
	if refresh {
		s.discoveryErrors = nil
	}
	s.mu.Unlock()

	root, err := s.Root(ctx, refresh)
	if err != nil {
		return nil, err
	}

	kinds := []string{"Systems", "Chassis", "Managers"}
	type result struct {
		idx   int
		items []OwnerResource
	}
	results := make([]result, len(kinds))
	var wg sync.WaitGroup
	for i, kind := range kinds {
		link := GetLink(root, kind)
		if link == "" {
			continue
		}
		wg.Add(1)
		go func(idx int, k, l string) {
			defer wg.Done()
			members, merr := s.Client.GetCollection(ctx, l, CollectionOptions{Expand: true})
			if merr != nil {
				s.addDiscoveryError(k + ": " + merr.Error())
			}
			items := make([]OwnerResource, 0, len(members))
			for _, m := range members {
				items = append(items, OwnerResource{Kind: k, URL: m.URL, Data: m.Data})
			}
			results[idx] = result{idx: idx, items: items}
		}(i, kind, link)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var owners []OwnerResource
	for _, r := range results {
		owners = append(owners, r.items...)
	}
	s.mu.Lock()
	s.owners = owners
	s.mu.Unlock()
	return owners, nil
}

// LogServices discovers all LogServices across Systems, Chassis, and Managers.
func (s *Service) LogServices(ctx context.Context, refresh bool) ([]LogService, error) {
	s.mu.Lock()
	if s.logServices != nil && !refresh {
		cached := s.logServices
		s.mu.Unlock()
		return cached, nil
	}
	s.mu.Unlock()

	owners, err := s.Owners(ctx, refresh)
	if err != nil {
		return nil, err
	}
	var services []LogService
	for _, owner := range owners {
		link := GetLink(owner.Data, "LogServices")
		if link == "" {
			continue
		}
		members, merr := s.Client.GetCollection(ctx, link, CollectionOptions{Expand: true})
		if merr != nil {
			s.addDiscoveryError(owner.Name() + "/LogServices: " + merr.Error())
		}
		for _, m := range members {
			services = append(services, LogService{
				Owner: owner.Kind + "/" + owner.Name(),
				URL:   m.URL,
				Data:  m.Data,
			})
		}
	}
	s.mu.Lock()
	s.logServices = services
	s.mu.Unlock()
	return services, nil
}

// CollectLogs fetches logs for mode ("sel", "hgx", "all") or a specificServiceURL.
// When limit > 0 and no time filter is active, TailFirst slices the newest N entries.
func (s *Service) CollectLogs(
	ctx context.Context,
	mode string,
	filter LogFilter,
	limit int,
	specificServiceURL string,
	onProgress func(serviceName string, count int),
) (LogQueryResult, error) {
	var services []LogService
	if mode == "hgx" {
		services = []LogService{{
			Owner: "Systems/HGX_Baseboard_0",
			URL:   HgxLogServiceURL,
			Data: map[string]any{
				"Id":      "EventLog",
				"Name":    "HGX EventLog",
				"Entries": map[string]any{"@odata.id": HgxLogEntriesURL},
			},
		}}
	} else {
		available, err := s.LogServices(ctx, false)
		if err != nil {
			return LogQueryResult{}, err
		}
		if specificServiceURL != "" {
			for _, svc := range available {
				if svc.URL == specificServiceURL {
					services = append(services, svc)
				}
			}
			if len(services) == 0 {
				return LogQueryResult{}, &Error{Message: "The specified log service was not found", URL: specificServiceURL}
			}
		} else {
			services, err = selectLogServices(available, mode)
			if err != nil {
				return LogQueryResult{}, err
			}
		}
	}

	var records []LogRecord
	var errs []string
	var retries *int
	if mode == "hgx" {
		zero := 0
		retries = &zero
	}

	for _, svc := range services {
		if err := ctx.Err(); err != nil {
			return LogQueryResult{}, err
		}
		link := GetLink(svc.Data, "Entries")
		if link == "" {
			continue
		}
		fetchLimit := 0
		tailFirst := false
		if limit > 0 && !filter.IsActive() {
			fetchLimit = limit
			tailFirst = true
		}
		members, merr := s.Client.GetCollection(ctx, link, CollectionOptions{
			Expand:    true,
			Limit:     fetchLimit,
			TailFirst: tailFirst,
			Retries:   retries,
		})
		if merr != nil {
			errs = append(errs, svc.Name()+": "+merr.Error())
		}
		for _, m := range members {
			ts := EntryTimestamp(m.Data)
			if !filter.Matches(ts) {
				continue
			}
			sev := "Unknown"
			if v := GetProp(m.Data, "Severity"); v != nil {
				sev = ScalarText(v, "Severity")
			}
			id := ResourceName(m.Data, m.URL)
			if v := GetProp(m.Data, "Id"); v != nil {
				id = ScalarText(v, "Id")
			}
			msg := SummaryText(m.Data)
			if v := GetProp(m.Data, "Message"); v != nil {
				msg = ScalarText(v, "Message")
			} else if v := GetProp(m.Data, "MessageId"); v != nil {
				msg = ScalarText(v, "MessageId")
			}
			originProp := GetProp(m.Data, "OriginOfCondition")
			if originProp == nil {
				originProp = GetProp(GetProp(m.Data, "Links"), "OriginOfCondition")
			}
			records = append(records, LogRecord{
				Service:    svc,
				URL:        m.URL,
				Data:       m.Data,
				Timestamp:  ts,
				SortKey:    TimestampSortKey(ts),
				Severity:   sev,
				EntryID:    id,
				Message:    msg,
				MessageID:  GetString(m.Data, "MessageId"),
				Origin:     OriginText(originProp),
				Resolution: GetString(m.Data, "Resolution"),
				RawJSON:    RawJSON(m.Data),
			})
		}
		if onProgress != nil {
			onProgress(svc.Name(), len(records))
		}
	}

	// Sort newest first, then trim to limit if across multiple services.
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].SortKey > records[j].SortKey
	})
	if limit > 0 && len(records) > limit {
		records = records[:limit]
	}
	return LogQueryResult{Records: records, Errors: errs}, nil
}

// DiscoverBmcResetTarget finds /redfish/v1/Managers/Self or a single non-HGX primary manager
// that advertises Manager.Reset.
func (s *Service) DiscoverBmcResetTarget(ctx context.Context, owners []OwnerResource) string {
	for _, owner := range owners {
		if owner.Kind != "Managers" {
			continue
		}
		if u, err := s.Client.MakeURL(owner.URL); err == nil && strings.EqualFold(u.Path, "/redfish/v1/Managers/Self") {
			if target := ActionTarget(owner.Data, "Manager.Reset"); target != "" {
				return target
			}
		}
	}
	// Extra single check for /redfish/v1/Managers/Self when not listed in Owners.
	zero := 0
	if res, err := s.Client.Get(ctx, "/redfish/v1/Managers/Self", false, &zero); err == nil {
		if target := ActionTarget(res.Data, "Manager.Reset"); target != "" {
			return target
		}
	}
	// Fallback: allow a single non-HGX/non-FabricManager manager if it advertises Manager.Reset.
	var candidates []string
	for _, owner := range owners {
		if owner.Kind != "Managers" {
			continue
		}
		lowURL := strings.ToLower(owner.URL)
		lowName := strings.ToLower(owner.Name())
		if strings.Contains(lowURL, "hgx") || strings.Contains(lowName, "hgx") ||
			strings.Contains(lowURL, "fabricmanager") || strings.Contains(lowName, "fabricmanager") {
			continue
		}
		if target := ActionTarget(owner.Data, "Manager.Reset"); target != "" {
			candidates = append(candidates, target)
		}
	}
	if len(candidates) == 1 {
		return candidates[0]
	}
	return ""
}

// DiscoverHgxBmcResetTarget finds /redfish/v1/Managers/HGX_BMC_0 (or a manager containing "hgx_bmc"
// and not "fabricmanager") that advertises Manager.Reset. Never returns Self or FabricManager.
func (s *Service) DiscoverHgxBmcResetTarget(ctx context.Context, owners []OwnerResource) string {
	for _, owner := range owners {
		if owner.Kind != "Managers" {
			continue
		}
		if u, err := s.Client.MakeURL(owner.URL); err == nil && strings.EqualFold(u.Path, "/redfish/v1/Managers/HGX_BMC_0") {
			if target := ActionTarget(owner.Data, "Manager.Reset"); target != "" {
				return target
			}
		}
	}
	for _, owner := range owners {
		if owner.Kind != "Managers" {
			continue
		}
		lowURL := strings.ToLower(owner.URL)
		if strings.Contains(lowURL, "hgx_bmc") && !strings.Contains(lowURL, "fabricmanager") {
			if target := ActionTarget(owner.Data, "Manager.Reset"); target != "" {
				return target
			}
		}
	}
	zero := 0
	if res, err := s.Client.Get(ctx, "/redfish/v1/Managers/HGX_BMC_0", false, &zero); err == nil {
		if target := ActionTarget(res.Data, "Manager.Reset"); target != "" {
			return target
		}
	}
	return ""
}

// DiscoverPowerResetTarget prefers /redfish/v1/Systems/Self, then the first non-HGX system,
// then the first system advertising ComputerSystem.Reset.
func DiscoverPowerResetTarget(owners []OwnerResource) string {
	for _, o := range owners {
		if o.Kind != "Systems" {
			continue
		}
		if strings.HasSuffix(strings.ToLower(o.URL), "/systems/self") {
			if t := ActionTarget(o.Data, "ComputerSystem.Reset"); t != "" {
				return t
			}
		}
	}
	for _, o := range owners {
		if o.Kind != "Systems" {
			continue
		}
		lowURL := strings.ToLower(o.URL)
		if strings.Contains(lowURL, "hgx") {
			continue
		}
		if t := ActionTarget(o.Data, "ComputerSystem.Reset"); t != "" {
			return t
		}
	}
	for _, o := range owners {
		if o.Kind != "Systems" {
			continue
		}
		if t := ActionTarget(o.Data, "ComputerSystem.Reset"); t != "" {
			return t
		}
	}
	return ""
}

// GetComponent queries any of the 18 Redfish component categories, including concurrent GPU MemoryMetrics.
func (s *Service) GetComponent(ctx context.Context, key string, limit int) (ComponentResult, error) {
	var items []ComponentItem
	var errs []string
	seen := make(map[string]struct{})

	add := func(rawURL string, data any) {
		if data == nil {
			return
		}
		if rawURL != "" {
			if _, exists := seen[rawURL]; exists {
				return
			}
		}
		if limit > 0 && len(items) >= limit {
			return
		}
		if rawURL != "" {
			seen[rawURL] = struct{}{}
		}
		items = append(items, ComponentItem{URL: rawURL, Data: data})
	}

	addCollection := func(link string, pred func(data any, url string) bool) {
		if link == "" || (limit > 0 && len(items) >= limit) {
			return
		}
		members, err := s.Client.GetCollection(ctx, link, CollectionOptions{Expand: true})
		if err != nil {
			errs = append(errs, err.Error())
		}
		for _, m := range members {
			if pred == nil || pred(m.Data, m.URL) {
				add(m.URL, m.Data)
			}
			if limit > 0 && len(items) >= limit {
				break
			}
		}
	}

	switch key {
	case "system", "chassis", "bmc":
		kind := "Systems"
		if key == "chassis" {
			kind = "Chassis"
		} else if key == "bmc" {
			kind = "Managers"
		}
		owners, err := s.Owners(ctx, false)
		if err != nil {
			return ComponentResult{}, err
		}
		for _, o := range owners {
			if o.Kind == kind {
				add(o.URL, o.Data)
			}
		}
		return ComponentResult{Key: key, Items: items, Errors: errs}, nil
	}

	root, err := s.Root(ctx, false)
	if err != nil {
		return ComponentResult{}, err
	}

	if key == "firmware" {
		if updateURL := GetLink(root, "UpdateService"); updateURL != "" {
			data, err := s.Client.GetJSON(ctx, updateURL, false, nil)
			if err != nil {
				errs = append(errs, err.Error())
			} else {
				addCollection(GetLink(data, "FirmwareInventory"), nil)
			}
		}
		return ComponentResult{Key: key, Items: items, Errors: errs}, nil
	}

	if key == "account" || key == "certificate" || key == "event" || key == "task" {
		rootKey, childKey := "TaskService", "Tasks"
		switch key {
		case "account":
			rootKey, childKey = "AccountService", "Accounts"
		case "certificate":
			rootKey, childKey = "CertificateService", ""
		case "event":
			rootKey, childKey = "EventService", ""
		}
		if svcURL := GetLink(root, rootKey); svcURL != "" {
			data, err := s.Client.GetJSON(ctx, svcURL, false, nil)
			if err != nil {
				errs = append(errs, err.Error())
			} else {
				add(svcURL, data)
				if childKey != "" {
					addCollection(GetLink(data, childKey), nil)
				}
			}
		}
		return ComponentResult{Key: key, Items: items, Errors: errs}, nil
	}

	owners, err := s.Owners(ctx, false)
	if err != nil {
		return ComponentResult{}, err
	}

	type propSpec struct {
		name string
		pred func(any, string) bool
	}
	for _, owner := range owners {
		if err := ctx.Err(); err != nil {
			return ComponentResult{}, err
		}
		if limit > 0 && len(items) >= limit {
			break
		}
		var specs []propSpec
		switch key {
		case "cpu", "gpu":
			if owner.Kind == "Systems" {
				specs = append(specs, propSpec{"Processors", func(d any, u string) bool { return matchesProcessor(key, d, u) }})
			}
		case "memory":
			if owner.Kind == "Systems" {
				specs = append(specs, propSpec{"Memory", nil})
			}
		case "storage":
			if owner.Kind == "Systems" {
				specs = append(specs, propSpec{"Storage", nil}, propSpec{"SimpleStorage", nil})
			}
		case "network":
			if owner.Kind == "Systems" || owner.Kind == "Managers" {
				specs = append(specs, propSpec{"EthernetInterfaces", nil})
			} else if owner.Kind == "Chassis" {
				specs = append(specs, propSpec{"NetworkAdapters", nil})
			}
		case "pcie":
			if owner.Kind == "Systems" || owner.Kind == "Chassis" {
				specs = append(specs, propSpec{"PCIeDevices", nil})
			}
		case "bios":
			if owner.Kind == "Systems" {
				specs = append(specs, propSpec{"Bios", nil})
			}
		case "fan":
			if owner.Kind == "Chassis" {
				specs = append(specs, propSpec{"ThermalSubsystem", nil}, propSpec{"Thermal", nil})
			}
		case "power":
			if owner.Kind == "Chassis" {
				specs = append(specs, propSpec{"PowerSubsystem", nil}, propSpec{"Power", nil})
			}
		case "sensor":
			if owner.Kind == "Chassis" {
				specs = append(specs, propSpec{"Sensors", nil})
			}
		}

		for _, sp := range specs {
			link := GetLink(owner.Data, sp.name)
			if link == "" {
				continue
			}
			switch key {
			case "fan", "power":
				data, err := s.Client.GetJSON(ctx, link, false, nil)
				if err != nil {
					errs = append(errs, err.Error())
					continue
				}
				if key == "power" {
					add(link, data)
				}
				childKeys := []string{"Fans"}
				if key == "power" {
					childKeys = []string{"PowerSupplies", "Voltages", "PowerControl"}
				}
				for _, ck := range childKeys {
					child := GetProp(data, ck)
					if childObj, ok := child.(map[string]any); ok {
						if childLink := GetString(childObj, "@odata.id"); childLink != "" {
							addCollection(childLink, nil)
						} else if len(childObj) > 1 {
							add("", childObj)
						}
					} else if childArr, ok := child.([]any); ok {
						for _, elem := range childArr {
							elemObj, ok := elem.(map[string]any)
							if !ok {
								continue
							}
							mURL := GetString(elemObj, "@odata.id")
							var mData any = elemObj
							if mURL != "" && needsExpand(elemObj) {
								fetched, ferr := s.Client.GetJSON(ctx, mURL, false, nil)
								if ferr != nil {
									errs = append(errs, ferr.Error())
									continue
								}
								mData = fetched
							}
							add(mURL, mData)
						}
					}
				}
			case "bios":
				data, err := s.Client.GetJSON(ctx, link, false, nil)
				if err != nil {
					errs = append(errs, err.Error())
				} else {
					add(link, data)
				}
			default:
				addCollection(link, sp.pred)
			}
		}
	}

	if key == "memory" {
		s.loadGPUMemoryMetrics(ctx, items, &errs)
	}
	return ComponentResult{Key: key, Items: items, Errors: errs}, nil
}

func (s *Service) loadGPUMemoryMetrics(ctx context.Context, items []ComponentItem, errs *[]string) {
	var idxs []int
	for i := range items {
		if items[i].IsGPU() && items[i].URL != "" {
			idxs = append(idxs, i)
		}
	}
	if len(idxs) == 0 {
		return
	}
	workers := s.Client.Settings.Workers
	if workers <= 0 {
		workers = defaultColWork
	}
	if workers > 8 {
		workers = 8
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	var errMu sync.Mutex
	for _, idx := range idxs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			link := GetLink(items[i].Data, "MemoryMetrics")
			if link == "" {
				link = strings.TrimRight(items[i].URL, "/") + "/MemoryMetrics"
			}
			metrics, err := s.Client.GetJSON(ctx, link, false, nil)
			if err != nil {
				errMu.Lock()
				*errs = append(*errs, items[i].Name()+" MemoryMetrics: "+err.Error())
				errMu.Unlock()
				return
			}
			items[i].Metrics = metrics
		}(idx)
	}
	wg.Wait()
}

func selectLogServices(services []LogService, mode string) ([]LogService, error) {
	if mode == "all" {
		return services, nil
	}
	var selected []LogService
	for _, svc := range services {
		id := strings.ToLower(GetString(svc.Data, "Id"))
		name := strings.ToLower(GetString(svc.Data, "Name"))
		u := strings.ToLower(strings.TrimRight(svc.URL, "/"))
		if mode == "sel" {
			if id == "sel" || name == "sel" || name == "ipmi sel" || name == "sel log" || strings.HasSuffix(u, "/logservices/sel") {
				selected = append(selected, svc)
			}
		} else if strings.Contains(strings.ToLower(svc.Owner+" "+svc.URL), "hgx") {
			selected = append(selected, svc)
		}
	}
	if len(selected) == 0 {
		names := make([]string, 0, len(services))
		for _, svc := range services {
			names = append(names, svc.Name())
		}
		avail := "none"
		if len(names) > 0 {
			avail = strings.Join(names, ", ")
		}
		return nil, &Error{Message: fmt.Sprintf("No %s log service was found. Available services: %s", strings.ToUpper(mode), avail)}
	}
	return selected, nil
}

// matchesProcessor prioritizes structured ProcessorType before disambiguated Id/Name/URL.
func matchesProcessor(key string, data any, rawURL string) bool {
	ptype := strings.ToLower(GetString(data, "ProcessorType"))
	if ptype != "" {
		return strings.Contains(ptype, key)
	}
	id := strings.ToLower(GetString(data, "Id"))
	name := strings.ToLower(GetString(data, "Name"))
	u := strings.ToLower(rawURL)
	if key == "gpu" {
		return strings.Contains(id, "gpu") || strings.Contains(name, "gpu") || strings.Contains(u, "/gpu")
	}
	// For CPU, avoid matching GPU-named processors if no ProcessorType is present.
	if strings.Contains(id, "gpu") || strings.Contains(name, "gpu") {
		return false
	}
	return strings.Contains(id, "cpu") || strings.Contains(name, "cpu") || strings.Contains(u, "/cpu")
}
