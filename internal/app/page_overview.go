package app

import (
	"context"
	"fmt"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/export"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/ui/metro"
)

func (a *App) loadOverview(refresh bool) {
	svc := a.session.CurrentService()
	if svc == nil {
		a.mu.Lock()
		a.ovErr = "Connect to a BMC on the Hosts page first"
		a.mu.Unlock()
		return
	}
	a.mu.Lock()
	if a.ovCancel != nil {
		a.ovCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.ovCancel = cancel
	a.ovBusy = true
	a.ovErr = ""
	a.ovStatus = "Loading system, chassis, and BMC status…"
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			if a.ovCancel != nil {
				a.ovCancel = nil
			}
			a.ovBusy = false
			a.mu.Unlock()
			a.wake()
		}()
		if refresh {
			svc.Reset()
		}
		rootRes, err := svc.Client.Get(ctx, "/redfish/v1/", refresh, nil)
		if err != nil {
			a.mu.Lock()
			a.ovErr = formatErrMsg(err)
			a.ovStatus = "Failed to load overview"
			a.mu.Unlock()
			return
		}
		owners, err := svc.Owners(ctx, refresh)
		if err != nil {
			a.mu.Lock()
			a.ovErr = formatErrMsg(err)
			a.ovStatus = "Failed to load owners"
			a.mu.Unlock()
			return
		}
		powerTarget := redfish.DiscoverPowerResetTarget(owners)
		bmcTarget := svc.DiscoverBmcResetTarget(ctx, owners)
		hgxBmcTarget := svc.DiscoverHgxBmcResetTarget(ctx, owners)
		a.mu.Lock()
		a.ovHost = svc.Client.Host
		a.ovRootRes = rootRes
		a.ovOwners = owners
		a.ovPowerTarget = powerTarget
		a.ovBmcTarget = bmcTarget
		a.ovHgxBmcTarget = hgxBmcTarget
		if a.ovSelectedIdx < 0 || a.ovSelectedIdx > len(owners) {
			a.ovSelectedIdx = 0
		}
		a.ovReadErrors = svc.DiscoveryErrors()
		a.ovStatus = fmt.Sprintf("Updated %s: %d resources", svc.Client.Host, len(owners))
		a.mu.Unlock()
	}()
}

func (a *App) execPowerReset(resetType string) {
	svc := a.session.CurrentService()
	a.mu.Lock()
	target := a.ovPowerTarget
	a.mu.Unlock()
	if svc == nil || target == "" {
		return
	}
	a.mu.Lock()
	if a.ovCancel != nil {
		a.ovCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.ovCancel = cancel
	a.ovBusy = true
	a.ovErr = ""
	a.ovStatus = "Sending " + resetType + "…"
	a.mu.Unlock()
	go func() {
		defer func() {
			a.mu.Lock()
			a.ovCancel = nil
			a.ovBusy = false
			a.mu.Unlock()
			a.wake()
		}()
		if err := svc.Client.ResetSystem(ctx, target, resetType); err != nil {
			a.mu.Lock()
			a.ovErr = formatErrMsg(err)
			a.ovStatus = "Power operation failed"
			a.mu.Unlock()
			return
		}
		a.mu.Lock()
		a.ovStatus = fmt.Sprintf("Sent %s. Sync to confirm the actual power state.", resetType)
		a.mu.Unlock()
	}()
}

func (a *App) execBmcReset() {
	svc := a.session.CurrentService()
	a.mu.Lock()
	target := a.ovBmcTarget
	a.mu.Unlock()
	if svc == nil || target == "" {
		return
	}
	a.mu.Lock()
	if a.ovCancel != nil {
		a.ovCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.ovCancel = cancel
	a.ovBusy = true
	a.ovErr = ""
	a.ovStatus = "Sending BMC ForceRestart…"
	a.mu.Unlock()
	go func() {
		defer func() {
			a.mu.Lock()
			a.ovCancel = nil
			a.ovBusy = false
			a.mu.Unlock()
			a.wake()
		}()
		if err := svc.Client.ResetManager(ctx, target); err != nil {
			a.mu.Lock()
			a.ovErr = formatErrMsg(err)
			a.ovStatus = "BMC restart failed"
			a.mu.Unlock()
			return
		}
		a.mu.Lock()
		a.ovStatus = "BMC restart accepted. Management connection may drop briefly; sync or reconnect later."
		a.mu.Unlock()
	}()
}

func (a *App) execHgxBmcReset() {
	svc := a.session.CurrentService()
	a.mu.Lock()
	target := a.ovHgxBmcTarget
	a.mu.Unlock()
	if svc == nil || target == "" {
		return
	}
	a.mu.Lock()
	if a.ovCancel != nil {
		a.ovCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.ovCancel = cancel
	a.ovBusy = true
	a.ovErr = ""
	a.ovStatus = "Sending HGX BMC ForceRestart…"
	a.mu.Unlock()
	go func() {
		defer func() {
			a.mu.Lock()
			a.ovCancel = nil
			a.ovBusy = false
			a.mu.Unlock()
			a.wake()
		}()
		if err := svc.Client.ResetManager(ctx, target); err != nil {
			a.mu.Lock()
			a.ovErr = formatErrMsg(err)
			a.ovStatus = "HGX BMC reset failed"
			a.mu.Unlock()
			return
		}
		a.mu.Lock()
		a.ovStatus = "HGX BMC reset accepted. GPU telemetry and HGX logs may be temporarily unavailable."
		a.mu.Unlock()
	}()
}

func (a *App) layoutOverviewPage(gtx layout.Context) layout.Dimensions {
	a.mu.Lock()
	host := a.ovHost
	rootRes := a.ovRootRes
	owners := a.ovOwners
	busy := a.ovBusy
	status := a.ovStatus
	errMsg := a.ovErr
	readErrs := a.ovReadErrors
	selIdx := a.ovSelectedIdx
	a.mu.Unlock()

	type ovEntry struct {
		title   string
		kind    string
		url     string
		health  string
		pairs   []redfish.PropertyRow
		allRows []redfish.PropertyRow
	}
	var entries []ovEntry
	if rootRes != nil {
		entries = append(entries, ovEntry{
			title:   "Service Root",
			kind:    "Redfish Entry",
			url:     rootRes.URL,
			health:  "OK",
			pairs:   redfish.SummaryPairs(rootRes.Data),
			allRows: redfish.Flatten(rootRes.Data, "", nil),
		})
	}
	for _, o := range owners {
		health := "Unknown"
		if st := redfish.GetProp(o.Data, "Status"); st != nil {
			if hr := redfish.GetProp(st, "HealthRollup"); hr != nil {
				health = redfish.ScalarText(hr, "HealthRollup")
			} else if h := redfish.GetProp(st, "Health"); h != nil {
				health = redfish.ScalarText(h, "Health")
			}
		} else if ps := redfish.GetProp(o.Data, "PowerState"); ps != nil {
			health = redfish.ScalarText(ps, "PowerState")
		}
		kindLabel := redfish.RootLabels[o.Kind]
		if kindLabel == "" {
			kindLabel = o.Kind
		}
		entries = append(entries, ovEntry{
			title:   o.Name(),
			kind:    kindLabel,
			url:     o.URL,
			health:  health,
			pairs:   redfish.SummaryPairs(o.Data),
			allRows: redfish.Flatten(o.Data, "", nil),
		})
	}

	if len(a.ovCardBtns) != len(entries) {
		a.ovCardBtns = make([]widget.Clickable, len(entries))
	}
	for i := range a.ovCardBtns {
		if a.ovCardBtns[i].Clicked(gtx) {
			a.mu.Lock()
			if a.ovSelectedIdx != i {
				a.detailAnim.Trigger(220 * time.Millisecond)
			}
			a.ovSelectedIdx = i
			a.mu.Unlock()
			selIdx = i
		}
	}
	if selIdx < 0 || selIdx >= len(entries) {
		selIdx = 0
	}

	if a.ovOpenResBtn.Clicked(gtx) && selIdx < len(entries) {
		a.openResourceURL(entries[selIdx].url)
	}

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		// Column 2: #F2F2F2 Systems / Chassis / Managers master list
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.middleListPane(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(14), Top: unit.Dp(14), Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Label(a.theme.Mat, unit.Sp(16), fmt.Sprintf("Overview (%d)", len(entries)))
							lbl.Font = a.theme.Font(font.Light)
							lbl.Color = metro.FgPrimary
							return lbl.Layout(gtx)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if len(entries) == 0 {
							return layout.Inset{Left: unit.Dp(18), Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(12), "No resources loaded.")
								lbl.Color = metro.FgMuted
								return lbl.Layout(gtx)
							})
						}
						return material.List(a.theme.Mat, &a.ovScrollList).Layout(gtx, len(entries), func(gtx layout.Context, i int) layout.Dimensions {
							e := entries[i]
							fg, _ := metro.StatusColors(e.health)
							ic := metro.IconInfo
							if fg == metro.Success {
								ic = metro.IconCheck
							} else if fg == metro.ErrorColor || fg == metro.Warning {
								ic = metro.IconWarning
							}
							return a.masterRow(gtx, &a.ovCardBtns[i], i == selIdx, e.title, e.kind, e.health, ic, fg)
						})
					}),
				)
			})
		}),
		layout.Rigid(metro.VHairline),
		// Column 3: Granite card detail pane
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			pad := unit.Dp(20)
			if gtx.Constraints.Max.X < gtx.Dp(560) {
				pad = unit.Dp(12)
			}
			return layout.Inset{Left: pad, Right: pad, Top: unit.Dp(16), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return metro.Card(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								meta := host
								if busy {
									meta = "Syncing… " + status
								} else if status != "" {
									meta = status
								}
								lbl := material.Label(a.theme.Mat, unit.Sp(12), meta)
								lbl.Color = metro.FgSecondary
								lbl.MaxLines = 1
								return lbl.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if len(entries) == 0 {
									return layout.Dimensions{}
								}
								return metro.TopCircleButton(gtx, a.theme, &a.ovOpenResBtn, metro.IconOpenInNew, false)
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return metro.NoticeBanner(gtx, a.theme, errMsg, metro.ErrorColor, metro.ErrorBg)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(readErrs) == 0 {
							return layout.Dimensions{}
						}
						msg := readErrs[0]
						if len(readErrs) > 1 {
							msg = fmt.Sprintf("%s (+%d more)", msg, len(readErrs)-1)
						}
						return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return metro.NoticeBanner(gtx, a.theme, msg, metro.Warning, metro.WarningBg)
						})
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if len(entries) == 0 {
							lbl := material.Label(a.theme.Mat, unit.Sp(13), "Connect to a BMC on the Hosts page, then click Sync.")
							lbl.Color = metro.FgMuted
							return lbl.Layout(gtx)
						}
						e := entries[selIdx]
						fg, bg := metro.StatusColors(e.health)
						rows := make([]layout.Widget, 0, len(e.allRows)+6)
						rows = append(rows,
							func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(10)}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return metro.DetailHeadline(gtx, a.theme, e.title)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return metro.Badge(gtx, a.theme, e.health, fg, bg)
									}),
								)
							},
							func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(11.5), e.kind+"  ·  "+e.url)
								lbl.Font = a.theme.MonoFont()
								lbl.Color = metro.FgMuted
								return lbl.Layout(gtx)
							},
							func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(8)}.Layout(gtx, metro.Hairline)
							},
							func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(13), "Summary")
								lbl.Font = a.theme.Font(font.SemiBold)
								lbl.Color = metro.FgPrimary
								return lbl.Layout(gtx)
							},
						)
						for _, pr := range e.pairs {
							p := pr
							rows = append(rows, func(gtx layout.Context) layout.Dimensions {
								return a.kvRow(gtx, p.Name, p.Value)
							})
						}
						rows = append(rows,
							func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(10), Bottom: unit.Dp(6)}.Layout(gtx, metro.Hairline)
							},
							func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(13), "All Properties")
								lbl.Font = a.theme.Font(font.SemiBold)
								lbl.Color = metro.FgPrimary
								return lbl.Layout(gtx)
							},
						)
						for _, pr := range e.allRows {
							p := pr
							rows = append(rows, func(gtx layout.Context) layout.Dimensions {
								return a.kvRow(gtx, p.Name, p.Value)
							})
						}
						return a.detailAnim.SlideX(gtx, unit.Dp(14), func(gtx layout.Context) layout.Dimensions {
							return material.List(a.theme.Mat, &a.ovDetailList).Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
								return layout.Inset{Bottom: unit.Dp(5), Right: unit.Dp(8)}.Layout(gtx, rows[i])
							})
						})
					}),
				)
				})
			})
		}),
	)
}

func (a *App) kvRow(gtx layout.Context, k, v string) layout.Dimensions {
	keyW := gtx.Dp(260)
	if avail := gtx.Constraints.Max.X; avail > 0 {
		prop := avail * 42 / 100
		if prop > keyW {
			keyW = prop
		}
		if maxW := gtx.Dp(360); keyW > maxW {
			keyW = maxW
		}
		if avail < gtx.Dp(520) {
			keyW = max(gtx.Dp(140), avail*44/100)
		}
	}
	return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start, Gap: gtx.Dp(12)}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = keyW
				gtx.Constraints.Max.X = keyW
				lbl := material.Label(a.theme.Mat, unit.Sp(11.5), k)
				lbl.Color = metro.FgSecondary
				return lbl.Layout(gtx)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Label(a.theme.Mat, unit.Sp(12), v)
				lbl.Color = metro.FgPrimary
				return lbl.Layout(gtx)
			}),
		)
	})
}

func (a *App) layoutOverviewAppBar(gtx layout.Context) layout.Dimensions {
	a.mu.Lock()
	hasPower := a.ovPowerTarget != ""
	powerTarget := a.ovPowerTarget
	hasBmc := a.ovBmcTarget != ""
	bmcTarget := a.ovBmcTarget
	hasHgxBmc := a.ovHgxBmcTarget != ""
	hgxBmcTarget := a.ovHgxBmcTarget
	busy := a.ovBusy
	rootRes := a.ovRootRes
	owners := a.ovOwners
	host := a.ovHost
	readErrs := a.ovReadErrors
	a.mu.Unlock()

	if a.ovRefreshBtn.Clicked(gtx) {
		a.loadOverview(true)
	}
	if a.ovCancelBtn.Clicked(gtx) {
		a.mu.Lock()
		fn := a.ovCancel
		a.mu.Unlock()
		if fn != nil {
			fn()
		}
	}
	if a.ovExportTxtBtn.Clicked(gtx) && rootRes != nil {
		txt := export.FormatOverview(host, rootRes, owners, readErrs)
		a.exportTextFile("bmc_"+export.SafeFileHost(host)+"_summary", txt, false, func(m string) {
			a.mu.Lock()
			a.ovStatus = m
			a.mu.Unlock()
		})
	}
	if a.ovExportJSONBtn.Clicked(gtx) && rootRes != nil {
		js := export.FormatOverviewJSON(rootRes, owners)
		a.exportTextFile("bmc_"+export.SafeFileHost(host)+"_summary", js, true, func(m string) {
			a.mu.Lock()
			a.ovStatus = m
			a.mu.Unlock()
		})
	}
	for i := range a.ovPowerActions {
		if a.ovPowerActions[i].btn.Clicked(gtx) {
			act := a.ovPowerActions[i]
			danger := act.resetType == "ForceOff" || act.resetType == "ForceRestart" || act.resetType == "PowerCycle"
			a.showConfirm(
				"Confirm "+act.label,
				act.desc+". Continue? This may interrupt services. Forced actions can cause data loss.",
				powerTarget,
				act.label,
				danger,
				func() { a.execPowerReset(act.resetType) },
			)
		}
	}
	if a.ovBmcResetBtn.Clicked(gtx) {
		a.showConfirm(
			"Confirm BMC Restart",
			"This restarts the BMC management controller, not the server OS. Redfish, KVM, and power controls will be temporarily unavailable.",
			bmcTarget,
			"Restart BMC",
			true,
			a.execBmcReset,
		)
	}
	if a.ovHgxBmcResetBtn.Clicked(gtx) {
		a.showConfirm(
			"Confirm HGX BMC Reset",
			"This resets the NVIDIA HGX BMC (HMC) management controller, not the host BMC or server OS. GPU telemetry and HGX logs will be temporarily unavailable.",
			hgxBmcTarget,
			"Reset HGX BMC",
			true,
			a.execHgxBmcReset,
		)
	}

	var items []layout.FlexChild
	if hasPower {
		for i := range a.ovPowerActions {
			idx := i
			items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				danger := a.ovPowerActions[idx].resetType == "ForceOff"
				return metro.HeaderIconButton(gtx, a.theme, &a.ovPowerActions[idx].btn, a.ovPowerActions[idx].icon, false, danger)
			}))
		}
	}
	if hasBmc {
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderPillButton(gtx, a.theme, &a.ovBmcResetBtn, metro.IconBmc, "Reset BMC", metro.BtnNeutral)
		}))
	}
	if hasHgxBmc {
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderPillButton(gtx, a.theme, &a.ovHgxBmcResetBtn, metro.IconBmc, "Reset HGX", metro.BtnNeutral)
		}))
	}
	if busy {
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.ovCancelBtn, metro.IconCancel, false, false)
		}))
	}
	items = append(items,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.ovExportTxtBtn, metro.IconExport, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.ovExportJSONBtn, metro.IconSave, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderPillButton(gtx, a.theme, &a.ovRefreshBtn, metro.IconSync, "Sync", metro.BtnAccent)
		}),
	)
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(5)}.Layout(gtx, items...)
}
