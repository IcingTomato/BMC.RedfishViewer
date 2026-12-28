package app

import (
	"context"
	"fmt"
	"image/color"
	"io"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/export"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/ui/metro"
)

func (a *App) loadComponents(refresh bool) {
	svc := a.session.CurrentService()
	if svc == nil {
		a.mu.Lock()
		a.cmpErr = "Connect to a BMC on the Hosts page first"
		a.mu.Unlock()
		return
	}
	limit := parsePositiveInt(a.cmpLimitEd.Text(), -1)
	if limit < 0 {
		a.mu.Lock()
		a.cmpErr = "The component limit must be a non-negative integer; 0 means all"
		a.mu.Unlock()
		return
	}
	cat := redfish.ComponentCategories[a.cmpSelectedCat]

	a.mu.Lock()
	if a.cmpCancel != nil {
		a.cmpCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cmpCancel = cancel
	a.cmpBusy = true
	a.cmpErr = ""
	a.cmpStatus = "Reading " + cat.Label + "…"
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.cmpCancel = nil
			a.cmpBusy = false
			a.mu.Unlock()
			a.wake()
		}()
		if refresh {
			svc.Reset()
		}
		res, err := svc.GetComponent(ctx, cat.Key, limit)
		if err != nil {
			a.mu.Lock()
			a.cmpErr = formatErrMsg(err)
			a.cmpStatus = "Failed to read " + cat.Label
			a.mu.Unlock()
			return
		}
		a.mu.Lock()
		a.cmpHost = svc.Client.Host
		a.cmpAllItems = res.Items
		a.cmpReadErrors = append(append([]string(nil), res.Errors...), svc.DiscoveryErrors()...)
		a.mu.Unlock()
		a.postUI(func() {
			a.mu.Lock()
			a.applyComponentFilterLocked()
			a.mu.Unlock()
		})
	}()
}

func (a *App) applyComponentFilterLocked() {
	needle := strings.ToLower(strings.TrimSpace(a.cmpSearchEd.Text()))
	var out []redfish.ComponentItem
	for _, it := range a.cmpAllItems {
		if needle != "" {
			hay := strings.ToLower(it.Name() + " " + it.Summary() + " " + it.URL)
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		out = append(out, it)
	}
	a.cmpFiltered = out
	cat := redfish.ComponentCategories[a.cmpSelectedCat]
	if len(out) == 0 {
		a.cmpSelectedIdx = -1
		a.cmpRawForIdx = -1
		a.cmpRawEd.SetText("")
		a.cmpMetricsEd.SetText("")
	} else {
		if a.cmpSelectedIdx < 0 || a.cmpSelectedIdx >= len(out) {
			a.cmpSelectedIdx = 0
		}
		a.setComponentDetailEditorsLocked(a.cmpSelectedIdx)
	}
	a.cmpStatus = fmt.Sprintf("%s: %d items; showing %d", cat.Label, len(a.cmpAllItems), len(out))
}

func (a *App) setComponentDetailEditorsLocked(idx int) {
	a.cmpRawForIdx = idx
	if idx < 0 || idx >= len(a.cmpFiltered) {
		a.cmpRawEd.SetText("")
		a.cmpMetricsEd.SetText("")
		return
	}
	it := a.cmpFiltered[idx]
	a.cmpRawEd.SetText(redfish.RawJSON(it.Data))
	if it.IsGPU() && it.Metrics != nil {
		a.cmpMetricsEd.SetText(redfish.RawJSON(it.Metrics))
	} else {
		a.cmpMetricsEd.SetText("")
	}
}

func (a *App) layoutComponentsPage(gtx layout.Context) layout.Dimensions {
	if a.cmpCatMenuBtn.Clicked(gtx) {
		a.cmpCatMenuOpen = !a.cmpCatMenuOpen
		a.filterAnim.Trigger(180 * time.Millisecond)
	}
	if a.cmpSearchToggle.Clicked(gtx) {
		a.cmpSearchOpen = !a.cmpSearchOpen
		a.filterAnim.Trigger(180 * time.Millisecond)
	}
	for i := range a.cmpCatBtns {
		if a.cmpCatBtns[i].Clicked(gtx) {
			a.cmpCatMenuOpen = false
			if a.cmpSelectedCat != i {
				a.cmpSelectedCat = i
				a.cmpSelectedIdx = -1
				a.loadComponents(false)
			}
		}
	}
	for {
		if _, ok := a.cmpSearchEd.Update(gtx); !ok {
			break
		}
		a.mu.Lock()
		a.applyComponentFilterLocked()
		a.mu.Unlock()
	}

	a.mu.Lock()
	busy := a.cmpBusy
	status := a.cmpStatus
	errMsg := a.cmpErr
	readErrs := a.cmpReadErrors
	filtered := a.cmpFiltered
	selIdx := a.cmpSelectedIdx
	selCat := a.cmpSelectedCat
	a.mu.Unlock()

	if len(a.cmpItemBtns) != len(filtered) {
		a.cmpItemBtns = make([]widget.Clickable, len(filtered))
	}
	for i := range a.cmpItemBtns {
		if a.cmpItemBtns[i].Clicked(gtx) {
			a.mu.Lock()
			if a.cmpSelectedIdx != i {
				a.detailAnim.Trigger(220 * time.Millisecond)
			}
			a.cmpSelectedIdx = i
			a.setComponentDetailEditorsLocked(i)
			a.mu.Unlock()
			selIdx = i
		}
	}

	if selIdx >= 0 && selIdx < len(filtered) {
		it := filtered[selIdx]
		if a.cmpOpenResBtn.Clicked(gtx) && it.URL != "" {
			a.openResourceURL(it.URL)
		}
		if a.cmpCopyJSONBtn.Clicked(gtx) {
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(redfish.RawJSON(it.Data)))})
			a.mu.Lock()
			a.cmpStatus = "Copied component JSON to clipboard"
			a.mu.Unlock()
		}
	}

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		// Column 2: #F2F2F2 Category dropdown header + component items list
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.middleListPane(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(14), Top: unit.Dp(12), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return a.cmpCatMenuBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										if a.cmpCatMenuBtn.Hovered() {
											pointer.CursorPointer.Add(gtx.Ops)
										}
										bg := color.NRGBA{}
										if a.cmpCatMenuOpen {
											bg = metro.BgSidebarActive
										} else if a.cmpCatMenuBtn.Hovered() {
											bg = metro.BgListHover
										}
										return layout.Background{}.Layout(gtx,
											func(gtx layout.Context) layout.Dimensions {
												if bg.A > 0 {
													metro.FillRRect(gtx, gtx.Constraints.Min, gtx.Dp(6), bg)
												}
												return layout.Dimensions{Size: gtx.Constraints.Min}
											},
											func(gtx layout.Context) layout.Dimensions {
												return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
													return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(4)}.Layout(gtx,
														layout.Rigid(func(gtx layout.Context) layout.Dimensions {
															lbl := material.Label(a.theme.Mat, unit.Sp(15.5), redfish.ComponentCategories[selCat].Label)
															lbl.Font = a.theme.Font(font.Medium)
															lbl.Color = metro.FgPrimary
															lbl.MaxLines = 1
															return lbl.Layout(gtx)
														}),
														layout.Rigid(func(gtx layout.Context) layout.Dimensions {
															return metro.DrawIcon(gtx, metro.IconExpandMore, gtx.Dp(18), metro.FgSecondary)
														}),
													)
												})
											},
										)
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return a.cmpSearchToggle.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										if a.cmpSearchToggle.Hovered() {
											pointer.CursorPointer.Add(gtx.Ops)
										}
										return metro.DrawIcon(gtx, metro.IconBrowser, gtx.Dp(20), metro.FgPrimary)
									})
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !a.cmpSearchOpen {
							return layout.Dimensions{}
						}
						return a.filterAnim.SlideY(gtx, unit.Dp(10), func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(14), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return metro.TextInput(gtx, a.theme, &a.cmpSearchEd, "Search components…", true)
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if a.cmpCatMenuOpen {
							return a.filterAnim.SlideY(gtx, unit.Dp(14), func(gtx layout.Context) layout.Dimensions {
								return material.List(a.theme.Mat, &a.cmpCatList).Layout(gtx, len(redfish.ComponentCategories), func(gtx layout.Context, i int) layout.Dimensions {
									cat := redfish.ComponentCategories[i]
									return a.masterRow(gtx, &a.cmpCatBtns[i], i == selCat, cat.Label, "", "", metro.IconComponents, metro.FgMuted)
								})
							})
						}
						if len(filtered) == 0 {
							return layout.Inset{Left: unit.Dp(18), Top: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(12), "No components in this category.")
								lbl.Color = metro.FgMuted
								return lbl.Layout(gtx)
							})
						}
						return material.List(a.theme.Mat, &a.cmpItemList).Layout(gtx, len(filtered), func(gtx layout.Context, i int) layout.Dimensions {
							it := filtered[i]
							ic := metro.IconComponents
							if it.IsGPU() {
								ic = metro.IconKvm
							}
							return a.masterRow(gtx, &a.cmpItemBtns[i], i == selIdx, it.Name(), it.Summary(), "", ic, metro.FgMuted)
						})
					}),
				)
			})
		}),
		layout.Rigid(metro.VHairline),
		// Column 3: Granite card component inspector
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			pad := unit.Dp(20)
			if gtx.Constraints.Max.X < gtx.Dp(560) {
				pad = unit.Dp(12)
			}
			return layout.Inset{Left: pad, Right: pad, Top: unit.Dp(16), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return metro.Card(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						col := metro.FgSecondary
						if busy {
							col = metro.Teal
						}
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(11.5), status)
								lbl.Color = col
								lbl.MaxLines = 1
								return lbl.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if selIdx < 0 || selIdx >= len(filtered) {
									return layout.Dimensions{}
								}
								return metro.TopCircleButton(gtx, a.theme, &a.cmpCopyJSONBtn, metro.IconCopy, false)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if selIdx < 0 || selIdx >= len(filtered) {
									return layout.Dimensions{}
								}
								return metro.TopCircleButton(gtx, a.theme, &a.cmpOpenResBtn, metro.IconOpenInNew, false)
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return metro.NoticeBanner(gtx, a.theme, errMsg, metro.ErrorColor, metro.ErrorBg)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if len(readErrs) == 0 {
							return layout.Dimensions{}
						}
						msg := readErrs[0]
						if len(readErrs) > 1 {
							msg = fmt.Sprintf("%s (+%d more)", msg, len(readErrs)-1)
						}
						return metro.NoticeBanner(gtx, a.theme, msg, metro.Warning, metro.WarningBg)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if selIdx < 0 || selIdx >= len(filtered) {
							lbl := material.Label(a.theme.Mat, unit.Sp(13), "Select a component on the left to view properties and raw JSON.")
							lbl.Color = metro.FgMuted
							return lbl.Layout(gtx)
						}
						it := filtered[selIdx]
						var rows []layout.Widget
						rows = append(rows,
							func(gtx layout.Context) layout.Dimensions {
								return metro.DetailHeadline(gtx, a.theme, it.Name())
							},
							func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(11), it.URL)
								lbl.Font = a.theme.MonoFont()
								lbl.Color = metro.FgMuted
								return lbl.Layout(gtx)
							},
							func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(6)}.Layout(gtx, metro.Hairline)
							},
						)
						if it.IsGPU() && it.Metrics != nil {
							rows = append(rows, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(13.5), "GPU Memory Metrics (MemoryMetrics)")
								lbl.Font = a.theme.Font(font.SemiBold)
								lbl.Color = metro.Teal
								return lbl.Layout(gtx)
							})
							for _, pr := range it.MetricsProperties() {
								p := pr
								rows = append(rows, func(gtx layout.Context) layout.Dimensions { return a.kvRow(gtx, p.Name, p.Value) })
							}
							rows = append(rows, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.Y = gtx.Dp(120)
								return metro.MonoBox(gtx, a.theme, &a.cmpMetricsEd, "")
							})
						}
						rows = append(rows, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Label(a.theme.Mat, unit.Sp(13), "All Properties")
							lbl.Font = a.theme.Font(font.SemiBold)
							lbl.Color = metro.FgPrimary
							return lbl.Layout(gtx)
						})
						for _, pr := range it.AllProperties() {
							p := pr
							rows = append(rows, func(gtx layout.Context) layout.Dimensions { return a.kvRow(gtx, p.Name, p.Value) })
						}
						rows = append(rows, func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.Y = gtx.Dp(180)
								return metro.MonoBox(gtx, a.theme, &a.cmpRawEd, "")
							})
						})
						return a.detailAnim.SlideX(gtx, unit.Dp(14), func(gtx layout.Context) layout.Dimensions {
							return material.List(a.theme.Mat, &a.cmpDetailList).Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
								return layout.Inset{Bottom: unit.Dp(5), Right: unit.Dp(6)}.Layout(gtx, rows[i])
							})
						})
					}),
				)
				})
			})
		}),
	)
}

func (a *App) layoutComponentsAppBar(gtx layout.Context) layout.Dimensions {
	if a.cmpHeaderCatBtn.Clicked(gtx) {
		a.cmpCatMenuOpen = !a.cmpCatMenuOpen
		a.filterAnim.Trigger(180 * time.Millisecond)
	}

	a.mu.Lock()
	busy := a.cmpBusy
	filtered := a.cmpFiltered
	readErrs := a.cmpReadErrors
	host := a.cmpHost
	key := redfish.ComponentCategories[a.cmpSelectedCat].Key
	a.mu.Unlock()

	if a.cmpRefreshBtn.Clicked(gtx) {
		a.loadComponents(true)
	}
	if a.cmpCancelBtn.Clicked(gtx) {
		a.mu.Lock()
		fn := a.cmpCancel
		a.mu.Unlock()
		if fn != nil {
			fn()
		}
	}
	if a.cmpExportTxtBtn.Clicked(gtx) && len(filtered) > 0 {
		txt := export.FormatComponents(host, key, filtered, readErrs)
		a.exportTextFile("bmc_"+export.SafeFileHost(host)+"_"+key, txt, false, func(m string) {
			a.mu.Lock()
			a.cmpStatus = m
			a.mu.Unlock()
		})
	}
	if a.cmpExportJSONBtn.Clicked(gtx) && len(filtered) > 0 {
		js := export.FormatComponentsJSON(filtered)
		a.exportTextFile("bmc_"+export.SafeFileHost(host)+"_"+key, js, true, func(m string) {
			a.mu.Lock()
			a.cmpStatus = m
			a.mu.Unlock()
		})
	}

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(5)}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderPillButton(gtx, a.theme, &a.cmpHeaderCatBtn, metro.IconComponents, "Categories", metro.BtnNeutral)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !busy {
				return layout.Dimensions{}
			}
			return metro.HeaderIconButton(gtx, a.theme, &a.cmpCancelBtn, metro.IconCancel, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.cmpExportTxtBtn, metro.IconExport, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.cmpExportJSONBtn, metro.IconSave, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderPillButton(gtx, a.theme, &a.cmpRefreshBtn, metro.IconSync, "Sync", metro.BtnAccent)
		}),
	)
}
