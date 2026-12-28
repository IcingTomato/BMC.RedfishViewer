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
		a.brStatus = fmt.Sprintf("Loaded %s: %d properties, %d links", a.brTitle, len(props), len(links))
		resURL := res.URL
		a.mu.Unlock()
		a.postUI(func() {
			a.brPathEd.SetText(resURL)
			a.brRawEd.SetText(raw)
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
		a.brStatus = fmt.Sprintf("Loaded %s: %d properties, %d links", a.brTitle, len(props), len(links))
		resURL := res.URL
		a.mu.Unlock()
		a.postUI(func() {
			a.brPathEd.SetText(resURL)
			a.brRawEd.SetText(raw)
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
		raw := fresh.Text
		if fresh.Data != nil {
			raw = redfish.RawJSON(fresh.Data)
		}
		a.mu.Lock()
		a.brResource = fresh
		a.brProps = props
		a.brLinks = links
		a.brClearTarget = clearTarget
		a.brStatus = "Log cleared and refreshed"
		a.mu.Unlock()
		a.postUI(func() {
			a.brRawEd.SetText(raw)
		})
	}()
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
	}
	if a.brTabRawBtn.Clicked(gtx) {
		a.brTab = 1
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
	a.mu.Unlock()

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
									return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6)}.Layout(gtx,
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
									)
								})
							}),
							layout.Rigid(metro.Hairline),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								if a.brTab == 1 {
									return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return metro.MonoBox(gtx, a.theme, &a.brRawEd, "")
									})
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
