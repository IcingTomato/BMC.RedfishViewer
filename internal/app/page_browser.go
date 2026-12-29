package app

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/export"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/ui/metro"
)

func (a *App) loadResource(path string, addHistory, forceRefresh bool) {
	svc := a.session.CurrentService()
	if svc == nil {
		a.mu.Lock()
		a.brErr = "Connect to a BMC on the Hosts page first"
		a.mu.Unlock()
		return
	}
	a.mu.Lock()
	if a.brCancel != nil {
		a.brCancel()
	}
	prevURL := ""
	if a.brResource != nil {
		prevURL = a.brResource.URL
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.brCancel = cancel
	a.brBusy = true
	a.brErr = ""
	a.brStatus = "Reading " + path + "…"
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.brCancel = nil
			a.brBusy = false
			a.mu.Unlock()
			a.wake()
		}()
		res, err := svc.Client.Get(ctx, path, forceRefresh, nil)
		if err != nil {
			a.mu.Lock()
			a.brErr = formatErrMsg(err)
			a.brStatus = "Failed to load resource"
			a.mu.Unlock()
			return
		}
		props, links, clearTarget := parseBrowserView(res)
		patchTarget, patchETag, allowPatch := redfish.ResolvePatchTarget(res)
		editFields := redfish.ExtractEditableFields(res.Data)
		raw := res.Text
		if res.Data != nil {
			raw = redfish.RawJSON(res.Data)
		}
		a.mu.Lock()
		if addHistory && prevURL != "" && prevURL != res.URL {
			a.brHistory = append(a.brHistory, prevURL)
		}
		a.brHost = svc.Client.Host
		a.brResource = res
		a.brURL = res.URL
		a.brTitle = redfish.ResourceName(res.Data, res.URL)
		a.brHTTPStatus = fmt.Sprintf("HTTP %d", res.StatusCode)
		a.brAllow = res.Header("Allow")
		a.brProps = props
		a.brLinks = links
		a.brClearTarget = clearTarget
		a.brPatchTarget = patchTarget
		a.brPatchETag = patchETag
		a.brAllowPatch = allowPatch
		a.brEditFields = editFields
		a.brStatus = fmt.Sprintf("Loaded %s: %d properties, %d links", a.brTitle, len(props), len(links))
		resURL := res.URL
		a.mu.Unlock()
		a.postUI(func() {
			a.brPathEd.SetText(resURL)
			a.brRawEd.SetText(raw)
			a.initBrowserEditWidgets(editFields)
		})
	}()
}

func (a *App) goBackResource() {
	a.mu.Lock()
	if len(a.brHistory) == 0 {
		a.mu.Unlock()
		return
	}
	prev := a.brHistory[len(a.brHistory)-1]
	a.brHistory = a.brHistory[:len(a.brHistory)-1]
	a.mu.Unlock()

	svc := a.session.CurrentService()
	if svc == nil {
		return
	}
	a.mu.Lock()
	if a.brCancel != nil {
		a.brCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.brCancel = cancel
	a.brBusy = true
	a.brErr = ""
	a.brStatus = "Returning to " + prev + "…"
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.brCancel = nil
			a.brBusy = false
			a.mu.Unlock()
			a.wake()
		}()
		res, err := svc.Client.Get(ctx, prev, false, nil)
		if err != nil {
			a.mu.Lock()
			a.brHistory = append(a.brHistory, prev)
			a.brErr = formatErrMsg(err)
			a.brStatus = "Back navigation failed"
			a.mu.Unlock()
			return
		}
		props, links, clearTarget := parseBrowserView(res)
		patchTarget, patchETag, allowPatch := redfish.ResolvePatchTarget(res)
		editFields := redfish.ExtractEditableFields(res.Data)
		raw := res.Text
		if res.Data != nil {
			raw = redfish.RawJSON(res.Data)
		}
		a.mu.Lock()
		a.brHost = svc.Client.Host
		a.brResource = res
		a.brURL = res.URL
		a.brTitle = redfish.ResourceName(res.Data, res.URL)
		a.brHTTPStatus = fmt.Sprintf("HTTP %d", res.StatusCode)
		a.brAllow = res.Header("Allow")
		a.brProps = props
		a.brLinks = links
		a.brClearTarget = clearTarget
		a.brPatchTarget = patchTarget
		a.brPatchETag = patchETag
		a.brAllowPatch = allowPatch
		a.brEditFields = editFields
		a.brStatus = fmt.Sprintf("Loaded %s: %d properties, %d links", a.brTitle, len(props), len(links))
		resURL := res.URL
		a.mu.Unlock()
		a.postUI(func() {
			a.brPathEd.SetText(resURL)
			a.brRawEd.SetText(raw)
			a.initBrowserEditWidgets(editFields)
		})
	}()
}

func (a *App) execClearLog() {
	svc := a.session.CurrentService()
	a.mu.Lock()
	res := a.brResource
	a.mu.Unlock()
	if svc == nil || res == nil {
		return
	}
	a.mu.Lock()
	if a.brCancel != nil {
		a.brCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.brCancel = cancel
	a.brBusy = true
	a.brErr = ""
	a.brStatus = "Clearing log…"
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.brCancel = nil
			a.brBusy = false
			a.mu.Unlock()
			a.wake()
		}()
		if err := svc.Client.ClearLog(ctx, res); err != nil {
			a.mu.Lock()
			a.brErr = formatErrMsg(err)
			a.brStatus = "ClearLog failed"
			a.mu.Unlock()
			return
		}
		fresh, err := svc.Client.Get(ctx, res.URL, true, nil)
		if err != nil {
			a.mu.Lock()
			a.brStatus = "Log cleared (refresh failed: " + err.Error() + ")"
			a.mu.Unlock()
			return
		}
		props, links, clearTarget := parseBrowserView(fresh)
		patchTarget, patchETag, allowPatch := redfish.ResolvePatchTarget(fresh)
		editFields := redfish.ExtractEditableFields(fresh.Data)
		raw := fresh.Text
		if fresh.Data != nil {
			raw = redfish.RawJSON(fresh.Data)
		}
		a.mu.Lock()
		a.brResource = fresh
		a.brProps = props
		a.brLinks = links
		a.brClearTarget = clearTarget
		a.brPatchTarget = patchTarget
		a.brPatchETag = patchETag
		a.brAllowPatch = allowPatch
		a.brEditFields = editFields
		a.brStatus = "Log cleared and refreshed"
		a.mu.Unlock()
		a.postUI(func() {
			a.brRawEd.SetText(raw)
			a.initBrowserEditWidgets(editFields)
		})
	}()
}

func (a *App) initBrowserEditWidgets(fields []redfish.EditableField) {
	a.brEditMode = false
	a.brRawEd.ReadOnly = true
	a.brEditEnumOpen = -1
	a.brEditBools = make([]widget.Bool, len(fields))
	a.brEditEds = make([]widget.Editor, len(fields))
	a.brEditEnumBtns = make([]widget.Clickable, len(fields))
	a.brEditEnumOptBtns = nil
	for i, f := range fields {
		a.brEditBools[i].Value = f.OrigBool
		a.brEditEds[i].SingleLine = true
		a.brEditEds[i].SetText(f.OrigText)
	}
}

func (a *App) execPatchResource(target, etag string, payload []byte) {
	svc := a.session.CurrentService()
	if svc == nil || target == "" || len(payload) == 0 {
		return
	}
	a.mu.Lock()
	if a.brCancel != nil {
		a.brCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.brCancel = cancel
	a.brBusy = true
	a.brErr = ""
	a.brStatus = "Sending PATCH to " + target + "…"
	resURL := a.brURL
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.brCancel = nil
			a.brBusy = false
			a.mu.Unlock()
			a.wake()
		}()
		patchRes, err := svc.Client.Patch(ctx, target, payload, etag)
		if err != nil {
			a.mu.Lock()
			a.brErr = formatErrMsg(err)
			a.brStatus = "PATCH failed"
			a.mu.Unlock()
			return
		}
		extMsg := redfish.ExtendedInfoMessage(patchRes.Data)
		reloadTarget := resURL
		if reloadTarget == "" {
			reloadTarget = target
		}
		fresh, rerr := svc.Client.Get(ctx, reloadTarget, true, nil)
		if rerr != nil {
			msg := "PATCH accepted"
			if extMsg != "" {
				msg += ": " + extMsg
			}
			msg += " (refresh failed: " + rerr.Error() + ")"
			a.mu.Lock()
			a.brStatus = msg
			a.mu.Unlock()
			a.postUI(func() {
				a.brEditMode = false
				a.brRawEd.ReadOnly = true
			})
			return
		}
		props, links, clearTarget := parseBrowserView(fresh)
		pTarget, pETag, allowPatch := redfish.ResolvePatchTarget(fresh)
		editFields := redfish.ExtractEditableFields(fresh.Data)
		raw := fresh.Text
		if fresh.Data != nil {
			raw = redfish.RawJSON(fresh.Data)
		}
		msg := fmt.Sprintf("PATCH succeeded (HTTP %d) and refreshed", patchRes.StatusCode)
		if extMsg != "" {
			msg += " · " + extMsg
		}
		a.mu.Lock()
		a.brResource = fresh
		a.brURL = fresh.URL
		a.brTitle = redfish.ResourceName(fresh.Data, fresh.URL)
		a.brHTTPStatus = fmt.Sprintf("HTTP %d", fresh.StatusCode)
		a.brAllow = fresh.Header("Allow")
		a.brProps = props
		a.brLinks = links
		a.brClearTarget = clearTarget
		a.brPatchTarget = pTarget
		a.brPatchETag = pETag
		a.brAllowPatch = allowPatch
		a.brEditFields = editFields
		a.brStatus = msg
		a.mu.Unlock()
		a.postUI(func() {
			a.brRawEd.SetText(raw)
			a.initBrowserEditWidgets(editFields)
		})
	}()
}

func (a *App) prepareBrowserSave() {
	a.mu.Lock()
	target := a.brPatchTarget
	etag := a.brPatchETag
	fields := a.brEditFields
	a.mu.Unlock()
	if target == "" {
		a.mu.Lock()
		a.brErr = "No PATCH target URL available for this resource."
		a.mu.Unlock()
		return
	}

	var payload []byte
	var summary string
	if a.brTab == 1 {
		raw := strings.TrimSpace(a.brRawEd.Text())
		parsed, err := redfish.ParseJSON([]byte(raw))
		if err != nil {
			a.mu.Lock()
			a.brErr = "Invalid JSON: " + err.Error()
			a.mu.Unlock()
			return
		}
		payload = []byte(redfish.RawJSON(parsed))
		summary = "Apply custom Raw JSON PATCH to the resource below?"
	} else {
		edits := make([]redfish.FieldEdit, len(fields))
		for i, f := range fields {
			if i < len(a.brEditBools) {
				edits[i].BoolVal = a.brEditBools[i].Value
			}
			if i < len(a.brEditEds) {
				if f.Kind == "enum" {
					edits[i].TextVal = a.brEditEds[i].Text()
				} else {
					edits[i].TextVal = a.brEditEds[i].Text()
				}
			}
		}
		p, changed, err := redfish.BuildPatchPayload(fields, edits)
		if err != nil {
			a.mu.Lock()
			a.brErr = err.Error()
			a.mu.Unlock()
			return
		}
		if changed == 0 {
			a.mu.Lock()
			a.brStatus = "No fields were modified."
			a.brErr = ""
			a.mu.Unlock()
			return
		}
		payload = p
		summary = fmt.Sprintf("Send PATCH with %d modified field(s)?", changed)
	}
	msg := summary + "\n\n" + string(payload)
	if etag != "" {
		msg = fmt.Sprintf("%s\nIf-Match: %s\n\n%s", summary, etag, string(payload))
	}
	a.mu.Lock()
	a.brErr = ""
	a.mu.Unlock()
	a.showConfirm("Confirm Redfish PATCH", msg, target, "Save PATCH", true, func() {
		a.execPatchResource(target, etag, payload)
	})
}

func parseBrowserView(res *redfish.Resource) ([]redfish.PropertyRow, []browserLink, string) {
	var props []redfish.PropertyRow
	var links []browserLink
	clearTarget := ""
	switch data := res.Data.(type) {
	case map[string]any:
		if members, ok := data["Members"].([]any); ok {
			for i, m := range members {
				mURL := redfish.GetString(m, "@odata.id")
				if mURL != "" {
					links = append(links, browserLink{
						name: redfish.ResourceName(m, mURL),
						url:  mURL,
						desc: fmt.Sprintf("Member %d", i+1),
					})
				}
			}
		}
		if next := redfish.GetString(data, "Members@odata.nextLink"); next != "" {
			links = append(links, browserLink{name: "Next Page", url: next, desc: "Members@odata.nextLink"})
		}
		for _, k := range sortedBrowserKeys(data) {
			if k == "Members" || k == "Members@odata.nextLink" || k == "@odata.context" || k == "@odata.etag" {
				continue
			}
			val := data[k]
			if k == "Actions" {
				if actions, ok := val.(map[string]any); ok {
					props = append(props, redfish.PropertyRow{Name: "Actions", Value: "Only ClearLog can be executed after confirmation"})
					for _, ak := range sortedBrowserKeys(actions) {
						av := actions[ak]
						target := redfish.GetString(av, "target")
						if strings.HasSuffix(strings.ToLower(ak), "logservice.clearlog") && target != "" {
							clearTarget = target
						}
						props = append(props, redfish.PropertyRow{Name: "POST " + ak, Value: target})
						if info := redfish.GetProp(av, "@Redfish.ActionInfo"); info != nil {
							infoLink := redfish.GetString(info, "@odata.id")
							if infoLink == "" {
								if s, ok := info.(string); ok {
									infoLink = s
								}
							}
							if infoLink != "" {
								links = append(links, browserLink{name: ak + " Info", url: infoLink, desc: "ActionInfo"})
							}
						}
					}
					continue
				}
			}
			if link := redfish.GetString(val, "@odata.id"); link != "" {
				links = append(links, browserLink{
					name: redfish.Translated(k),
					url:  link,
					desc: redfish.ResourceName(val, link),
				})
				if obj, ok := val.(map[string]any); ok {
					rem := make(map[string]any)
					for ck, cv := range obj {
						if ck != "@odata.id" {
							rem[ck] = cv
						}
					}
					if len(rem) > 0 {
						props = append(props, redfish.Flatten(rem, k, nil)...)
					}
				}
				continue
			}
			props = append(props, redfish.Flatten(map[string]any{k: val}, "", nil)...)
		}
	case []any:
		props = append(props, redfish.Flatten(data, "", nil)...)
	default:
		if res.Text != "" {
			props = append(props, redfish.PropertyRow{Name: "Content (" + res.ContentType + ")", Value: res.Text})
		} else {
			props = append(props, redfish.PropertyRow{Name: "No parsable body", Value: res.ContentType})
		}
	}
	return props, links, clearTarget
}

func sortedBrowserKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for gap := len(keys) / 2; gap > 0; gap /= 2 {
		for i := gap; i < len(keys); i++ {
			tmp := keys[i]
			j := i
			for j >= gap && keys[j-gap] > tmp {
				keys[j] = keys[j-gap]
				j -= gap
			}
			keys[j] = tmp
		}
	}
	return keys
}

func (a *App) layoutBrowserPage(gtx layout.Context) layout.Dimensions {
	if a.brOpenBtn.Clicked(gtx) {
		a.loadResource(strings.TrimSpace(a.brPathEd.Text()), true, false)
	}
	for {
		ev, ok := a.brPathEd.Update(gtx)
		if !ok {
			break
		}
		if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			a.loadResource(strings.TrimSpace(a.brPathEd.Text()), true, false)
		}
	}
	if a.brTabPropsBtn.Clicked(gtx) {
		a.brTab = 0
		a.brEditEnumOpen = -1
	}
	if a.brTabRawBtn.Clicked(gtx) {
		a.brTab = 1
		a.brEditEnumOpen = -1
	}
	if a.brEditToggleBtn.Clicked(gtx) {
		a.brEditMode = !a.brEditMode
		a.brEditEnumOpen = -1
		a.brRawEd.ReadOnly = !a.brEditMode
		a.mu.Lock()
		a.brErr = ""
		if a.brEditMode {
			a.brStatus = "Edit mode active. Adjust fields below and click Save."
		}
		a.mu.Unlock()
	}
	if a.brSavePatchBtn.Clicked(gtx) {
		a.prepareBrowserSave()
	}

	a.mu.Lock()
	busy := a.brBusy
	status := a.brStatus
	errMsg := a.brErr
	title := a.brTitle
	resURL := a.brURL
	httpStatus := a.brHTTPStatus
	allow := a.brAllow
	props := a.brProps
	links := a.brLinks
	hasRes := a.brResource != nil
	patchTarget := a.brPatchTarget
	editFields := a.brEditFields
	allowPatch := a.brAllowPatch
	a.mu.Unlock()

	if a.brEditMode && a.brTab == 0 {
		for i := range a.brEditEnumBtns {
			if i >= len(editFields) || editFields[i].Kind != "enum" {
				continue
			}
			if a.brEditEnumBtns[i].Clicked(gtx) {
				if a.brEditEnumOpen == i {
					a.brEditEnumOpen = -1
				} else {
					a.brEditEnumOpen = i
					a.brEditEnumOptBtns = make([]widget.Clickable, len(editFields[i].Allowable))
				}
			}
		}
		if a.brEditEnumOpen >= 0 && a.brEditEnumOpen < len(editFields) {
			ef := editFields[a.brEditEnumOpen]
			if len(a.brEditEnumOptBtns) != len(ef.Allowable) {
				a.brEditEnumOptBtns = make([]widget.Clickable, len(ef.Allowable))
			}
			for j, val := range ef.Allowable {
				if a.brEditEnumOptBtns[j].Clicked(gtx) {
					if a.brEditEnumOpen < len(a.brEditEds) {
						a.brEditEds[a.brEditEnumOpen].SetText(val)
					}
					a.brEditEnumOpen = -1
					break
				}
			}
		}
	}

	if len(a.brLinkBtns) != len(links) {
		a.brLinkBtns = make([]widget.Clickable, len(links))
	}
	for i := range a.brLinkBtns {
		if a.brLinkBtns[i].Clicked(gtx) {
			a.detailAnim.Trigger(220 * time.Millisecond)
			a.loadResource(links[i].url, true, false)
		}
	}
	if hasRes && a.brCopyJSONBtn.Clicked(gtx) {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(a.brRawEd.Text()))})
		a.mu.Lock()
		a.brStatus = "Copied raw JSON to clipboard"
		a.mu.Unlock()
	}

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		// Column 2: #F2F2F2 Links & collection members
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.middleListPane(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(14), Top: unit.Dp(14), Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Label(a.theme.Mat, unit.Sp(16), fmt.Sprintf("Links (%d)", len(links)))
							lbl.Font = a.theme.Font(font.Light)
							lbl.Color = metro.FgPrimary
							return lbl.Layout(gtx)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if len(links) == 0 {
							return layout.Inset{Left: unit.Dp(18), Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(12), "No child links.")
								lbl.Color = metro.FgMuted
								return lbl.Layout(gtx)
							})
						}
						return material.List(a.theme.Mat, &a.brLinkList).Layout(gtx, len(links), func(gtx layout.Context, i int) layout.Dimensions {
							lk := links[i]
							return a.masterRow(gtx, &a.brLinkBtns[i], false, lk.name, lk.url, lk.desc, metro.IconOpenInNew, metro.FgMuted)
						})
					}),
				)
			})
		}),
		layout.Rigid(metro.VHairline),
		// Column 3: Granite card Resource Inspector
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			pad := unit.Dp(20)
			if gtx.Constraints.Max.X < gtx.Dp(560) {
				pad = unit.Dp(12)
			}
			return layout.Inset{Left: pad, Right: pad, Top: unit.Dp(16), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return metro.Card(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					// Address bar + top-right Teal circle controls
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(8), Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return metro.TextInput(gtx, a.theme, &a.brPathEd, "/redfish/v1/", true)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return metro.Button(gtx, a.theme, &a.brOpenBtn, "Open", metro.BtnAccent)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if !hasRes {
									return layout.Dimensions{}
								}
								return metro.TopCircleButton(gtx, a.theme, &a.brCopyJSONBtn, metro.IconCopy, false)
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						col := metro.FgSecondary
						if busy {
							col = metro.Teal
						}
						lbl := material.Label(a.theme.Mat, unit.Sp(11.5), status)
						lbl.Color = col
						return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return metro.NoticeBanner(gtx, a.theme, errMsg, metro.ErrorColor, metro.ErrorBg)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if !hasRes {
							lbl := material.Label(a.theme.Mat, unit.Sp(13), "Enter a Redfish path above and click Open.")
							lbl.Color = metro.FgMuted
							return lbl.Layout(gtx)
						}
						return a.detailAnim.SlideX(gtx, unit.Dp(14), func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return metro.DetailHeadline(gtx, a.theme, title)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if httpStatus == "" {
											return layout.Dimensions{}
										}
										return metro.Badge(gtx, a.theme, httpStatus, metro.Teal, metro.TealLight)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if allow == "" {
											return layout.Dimensions{}
										}
										return metro.Badge(gtx, a.theme, allow, metro.FgSecondary, metro.BgSurface)
									}),
								)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(11), resURL)
								lbl.Font = a.theme.MonoFont()
								lbl.Color = metro.FgMuted
								return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, lbl.Layout)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									btns := []layout.FlexChild{
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											st := metro.BtnNeutral
											if a.brTab == 0 {
												st = metro.BtnAccent
											}
											return metro.Button(gtx, a.theme, &a.brTabPropsBtn, "Properties", st)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											st := metro.BtnNeutral
											if a.brTab == 1 {
												st = metro.BtnAccent
											}
											return metro.Button(gtx, a.theme, &a.brTabRawBtn, "Raw JSON", st)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											st := metro.BtnNeutral
											label := "Edit"
											if a.brEditMode {
												st = metro.BtnAccent
												label = "Exit Edit"
											}
											return metro.Button(gtx, a.theme, &a.brEditToggleBtn, label, st)
										}),
									}
									if a.brEditMode {
										btns = append(btns, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return metro.Button(gtx, a.theme, &a.brSavePatchBtn, "Save", metro.BtnAccent)
										}))
									}
									return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6), Alignment: layout.Middle}.Layout(gtx, btns...)
								})
							}),
							layout.Rigid(metro.Hairline),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								if a.brTab == 1 {
									return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return metro.MonoBox(gtx, a.theme, &a.brRawEd, "")
									})
								}
								if a.brEditMode {
									return a.layoutBrowserEditPane(gtx, patchTarget, allowPatch, editFields)
								}
								return layout.Inset{Top: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return material.List(a.theme.Mat, &a.brPropList).Layout(gtx, len(props), func(gtx layout.Context, i int) layout.Dimensions {
										return layout.Inset{Bottom: unit.Dp(5), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return a.kvRow(gtx, props[i].Name, props[i].Value)
										})
									})
								})
							}),
						)
						})
					}),
				)
				})
			})
		}),
	)
}

func (a *App) layoutBrowserAppBar(gtx layout.Context) layout.Dimensions {
	a.mu.Lock()
	canBack := len(a.brHistory) > 0
	busy := a.brBusy
	clearTarget := a.brClearTarget
	res := a.brResource
	host := a.brHost
	a.mu.Unlock()

	if a.brBackBtn.Clicked(gtx) {
		a.detailAnim.Trigger(220 * time.Millisecond)
		a.goBackResource()
	}
	if a.brRefreshBtn.Clicked(gtx) {
		target := strings.TrimSpace(a.brPathEd.Text())
		if res != nil && res.URL != "" {
			target = res.URL
		}
		a.loadResource(target, false, true)
	}
	if a.brCancelBtn.Clicked(gtx) {
		a.mu.Lock()
		fn := a.brCancel
		a.mu.Unlock()
		if fn != nil {
			fn()
		}
	}
	if a.brClearLogBtn.Clicked(gtx) && clearTarget != "" {
		a.showConfirm(
			"Confirm Log Clear",
			"This action cannot be undone. All entries in the current log service will be permanently deleted. Export a JSON backup first.",
			clearTarget,
			"Clear Log",
			true,
			a.execClearLog,
		)
	}
	if a.brExportTxtBtn.Clicked(gtx) && res != nil {
		txt := export.FormatResource(host, res)
		a.exportTextFile("bmc_"+export.SafeFileHost(host)+"_resource", txt, false, func(m string) {
			a.mu.Lock()
			a.brStatus = m
			a.mu.Unlock()
		})
	}
	if a.brExportJSONBtn.Clicked(gtx) && res != nil && res.Data != nil {
		js := redfish.RawJSON(res.Data)
		a.exportTextFile("bmc_"+export.SafeFileHost(host)+"_resource", js, true, func(m string) {
			a.mu.Lock()
			a.brStatus = m
			a.mu.Unlock()
		})
	}

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(5)}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !canBack {
				gtx = gtx.Disabled()
			}
			return metro.HeaderIconButton(gtx, a.theme, &a.brBackBtn, metro.IconBack, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if clearTarget == "" {
				return layout.Dimensions{}
			}
			return metro.HeaderPillButton(gtx, a.theme, &a.brClearLogBtn, metro.IconClear, "Clear Log", metro.BtnDanger)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !busy {
				return layout.Dimensions{}
			}
			return metro.HeaderIconButton(gtx, a.theme, &a.brCancelBtn, metro.IconCancel, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.brExportTxtBtn, metro.IconExport, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.brExportJSONBtn, metro.IconSave, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderPillButton(gtx, a.theme, &a.brRefreshBtn, metro.IconSync, "Sync", metro.BtnAccent)
		}),
	)
}

func (a *App) layoutBrowserEditPane(gtx layout.Context, patchTarget string, allowPatch bool, fields []redfish.EditableField) layout.Dimensions {
	if len(fields) == 0 {
		return layout.Inset{Top: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Label(a.theme.Mat, unit.Sp(12.5), "No properties found for inline editing. Switch to Raw JSON to send a custom PATCH.")
			lbl.Color = metro.FgMuted
			return lbl.Layout(gtx)
		})
	}
	bannerMsg := "PATCH -> " + patchTarget + "   (grey boxes are read-only)"
	bannerCol := metro.Accent
	bannerBg := metro.AccentLight
	if !allowPatch {
		bannerMsg = "PATCH not advertised in Allow header (grey boxes are read-only): " + patchTarget
		bannerCol = metro.Warning
		bannerBg = metro.WarningBg
	}
	return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(8)}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return metro.NoticeBanner(gtx, a.theme, bannerMsg, bannerCol, bannerBg)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return material.List(a.theme.Mat, &a.brEditList).Layout(gtx, len(fields), func(gtx layout.Context, i int) layout.Dimensions {
					f := fields[i]
					if i >= len(a.brEditBools) || i >= len(a.brEditEds) || i >= len(a.brEditEnumBtns) {
						return layout.Dimensions{}
					}
					modified := false
					if !f.ReadOnly {
						switch f.Kind {
						case "bool":
							modified = a.brEditBools[i].Value != f.OrigBool
						default:
							modified = a.brEditEds[i].Text() != f.OrigText
						}
					}
					keyW := gtx.Dp(260)
					if avail := gtx.Constraints.Max.X; avail > 0 {
						prop := avail * 42 / 100
						if prop > keyW {
							keyW = prop
						}
						if maxW := gtx.Dp(340); keyW > maxW {
							keyW = maxW
						}
						if avail < gtx.Dp(520) {
							keyW = max(gtx.Dp(130), avail*44/100)
						}
					}
					return layout.Inset{Bottom: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(4)}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(10)}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										gtx.Constraints.Min.X = keyW
										gtx.Constraints.Max.X = keyW
										return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(6)}.Layout(gtx,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												if !modified {
													return layout.Dimensions{}
												}
												return metro.StatusSquare(gtx, metro.Accent, 7)
											}),
											layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
												lbl := material.Label(a.theme.Mat, unit.Sp(11.5), f.Key)
												if f.ReadOnly {
													lbl.Color = metro.FgMuted
												} else {
													lbl.Color = metro.FgSecondary
												}
												return lbl.Layout(gtx)
											}),
										)
									}),
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										if f.ReadOnly {
											r := gtx.Dp(6)
											val := f.OrigText
											if val == "" {
												val = "-"
											}
											return layout.Background{}.Layout(gtx,
												func(gtx layout.Context) layout.Dimensions {
													metro.FillRRect(gtx, gtx.Constraints.Min, r, metro.BgSurfaceAlt)
													metro.StrokeRRect(gtx, gtx.Constraints.Min, r, 1, metro.Divider)
													return layout.Dimensions{Size: gtx.Constraints.Min}
												},
												func(gtx layout.Context) layout.Dimensions {
													return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
														lbl := material.Label(a.theme.Mat, unit.Sp(12), val)
														lbl.Color = metro.FgMuted
														return lbl.Layout(gtx)
													})
												},
											)
										}
										switch f.Kind {
										case "bool":
											txt := "false"
											if a.brEditBools[i].Value {
												txt = "true"
											}
											return metro.Toggle(gtx, a.theme, &a.brEditBools[i], txt)
										case "enum":
											return metro.DropdownButton(gtx, a.theme, &a.brEditEnumBtns[i], a.brEditEds[i].Text(), a.brEditEnumOpen == i)
										default:
											hint := f.Kind
											if f.Kind == "string_list" {
												hint = "comma-separated values"
											}
											return metro.TextInput(gtx, a.theme, &a.brEditEds[i], hint, true)
										}
									}),
								)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if f.ReadOnly || f.Kind != "enum" || a.brEditEnumOpen != i {
									return layout.Dimensions{}
								}
								return layout.Inset{Left: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									r := gtx.Dp(6)
									return layout.Background{}.Layout(gtx,
										func(gtx layout.Context) layout.Dimensions {
											metro.FillRRect(gtx, gtx.Constraints.Min, r, metro.BgCard)
											metro.StrokeRRect(gtx, gtx.Constraints.Min, r, 1, metro.CardBorder)
											return layout.Dimensions{Size: gtx.Constraints.Min}
										},
										func(gtx layout.Context) layout.Dimensions {
											rows := make([]layout.FlexChild, 0, len(f.Allowable))
											cur := a.brEditEds[i].Text()
											for j, val := range f.Allowable {
												idx := j
												v := val
												if idx >= len(a.brEditEnumOptBtns) {
													break
												}
												rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													return a.dropdownOptionRow(gtx, &a.brEditEnumOptBtns[idx], v, "", cur == v)
												}))
											}
											return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(2)}.Layout(gtx, rows...)
											})
										},
									)
								})
							}),
						)
					})
				})
			}),
		)
	})
}
