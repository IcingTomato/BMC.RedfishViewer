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

func (a *App) resetLogsForHost() {
	a.mu.Lock()
	if a.logCancel != nil {
		a.logCancel()
		a.logCancel = nil
	}
	a.logBusy = false
	a.logHost = a.currentHostName()
	a.logServices = nil
	a.logSelectedSvc = ""
	a.logSvcCycleIdx = -1
	a.logModeMenuOpen = false
	a.logSvcMenuOpen = false
	a.logSevMenuOpen = false
	a.logAllRecords = nil
	a.logFiltered = nil
	a.logReadErrors = nil
	a.logSelectedIdx = -1
	a.logRawForIdx = -1
	a.logRawEd.SetText("")
	a.logErr = ""
	a.logProgress = ""
	a.logStatus = "Select a log type and query; HGX reads only the specified EventLog"
	a.mu.Unlock()
}

func (a *App) discoverLogServices(refresh bool) {
	svc := a.session.CurrentService()
	if svc == nil {
		a.mu.Lock()
		a.logErr = "Connect to a BMC on the Hosts page first"
		a.mu.Unlock()
		return
	}
	a.mu.Lock()
	if a.logCancel != nil {
		a.logCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.logCancel = cancel
	a.logBusy = true
	a.logErr = ""
	a.logStatus = "Discovering log services…"
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.logCancel = nil
			a.logBusy = false
			a.mu.Unlock()
			a.wake()
		}()
		if refresh {
			svc.Reset()
		}
		services, err := svc.LogServices(ctx, refresh)
		if err != nil {
			a.mu.Lock()
			a.logErr = formatErrMsg(err)
			a.logStatus = "Failed to discover log services"
			a.mu.Unlock()
			return
		}
		a.mu.Lock()
		a.logHost = svc.Client.Host
		a.logServices = services
		a.logSelectedSvc = ""
		a.logSvcCycleIdx = -1
		a.logReadErrors = svc.DiscoveryErrors()
		a.logStatus = fmt.Sprintf("Discovered %d log services. Click Query.", len(services))
		a.mu.Unlock()
	}()
}

func (a *App) queryLogs() {
	svc := a.session.CurrentService()
	if svc == nil {
		a.mu.Lock()
		a.logErr = "Connect to a BMC on the Hosts page first"
		a.mu.Unlock()
		return
	}
	limit := parsePositiveInt(a.logLimitEd.Text(), -1)
	if limit < 0 {
		a.mu.Lock()
		a.logErr = "The log limit must be a non-negative integer; 0 means all"
		a.mu.Unlock()
		return
	}
	filter, err := redfish.BuildFilter(redfish.FilterInput{
		ExactDate: a.logExactDateEd.Text(),
		ExactTime: a.logExactTimeEd.Text(),
		StartDate: a.logStartDateEd.Text(),
		StartTime: a.logStartTimeEd.Text(),
		EndDate:   a.logEndDateEd.Text(),
		EndTime:   a.logEndTimeEd.Text(),
		Duration:  a.logDurationEd.Text(),
	}, time.Now())
	if err != nil {
		a.mu.Lock()
		a.logErr = err.Error()
		a.mu.Unlock()
		return
	}

	mode := logModes[a.logMode].value
	specURL := ""
	if mode != "hgx" {
		specURL = a.logSelectedSvc
	}

	a.mu.Lock()
	if a.logCancel != nil {
		a.logCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.logCancel = cancel
	a.logBusy = true
	a.logErr = ""
	a.logProgress = ""
	a.logStatus = "Reading logs…"
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.logCancel = nil
			a.logBusy = false
			a.logProgress = ""
			a.mu.Unlock()
			a.wake()
		}()
		res, qerr := svc.CollectLogs(ctx, mode, filter, limit, specURL, func(name string, cnt int) {
			a.mu.Lock()
			a.logProgress = fmt.Sprintf("Reading %s; %d matches so far", name, cnt)
			a.mu.Unlock()
			a.wake()
		})
		if qerr != nil {
			a.mu.Lock()
			a.logErr = formatErrMsg(qerr)
			a.logStatus = "Log query failed"
			a.mu.Unlock()
			return
		}
		a.mu.Lock()
		a.logHost = svc.Client.Host
		a.logAllRecords = res.Records
		if mode == "hgx" {
			a.logReadErrors = res.Errors
		} else {
			a.logReadErrors = append(append([]string(nil), res.Errors...), svc.DiscoveryErrors()...)
		}
		noRecordsWithErrs := len(res.Errors) > 0 && len(res.Records) == 0
		a.mu.Unlock()
		a.postUI(func() {
			a.mu.Lock()
			a.applyLogClientFiltersLocked()
			if noRecordsWithErrs {
				a.logStatus = "Logs could not be read. Cannot determine whether any logs exist."
			}
			a.mu.Unlock()
		})
	}()
}

func (a *App) applyLogClientFiltersLocked() {
	needle := strings.ToLower(strings.TrimSpace(a.logSearchEd.Text()))
	sev := a.logSeverity
	var out []redfish.LogRecord
	for _, r := range a.logAllRecords {
		if sev != "All" && !strings.EqualFold(r.Severity, sev) {
			continue
		}
		if needle != "" {
			hay := strings.ToLower(r.Timestamp + " " + r.Severity + " " + r.EntryID + " " + r.Message + " " + r.Service.DisplayName())
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		out = append(out, r)
	}
	a.logFiltered = out
	if len(out) == 0 {
		a.logSelectedIdx = -1
		a.logRawForIdx = -1
		a.logRawEd.SetText("")
		a.logStatus = "No matching log entries"
	} else {
		if a.logSelectedIdx < 0 || a.logSelectedIdx >= len(out) {
			a.logSelectedIdx = 0
		}
		a.logRawForIdx = a.logSelectedIdx
		a.logRawEd.SetText(out[a.logSelectedIdx].RawJSON)
		a.logStatus = fmt.Sprintf("%d matching logs; showing %d", len(a.logAllRecords), len(out))
	}
}

func (a *App) processLogEvents(gtx layout.Context) {
	if a.logModeMenuBtn.Clicked(gtx) {
		a.logModeMenuOpen = !a.logModeMenuOpen
		a.filterAnim.Trigger(180 * time.Millisecond)
	}
	for i := range a.logModeBtns {
		if a.logModeBtns[i].Clicked(gtx) {
			a.logModeMenuOpen = false
			changed := a.logMode != i
			a.logMode = i
			if i == 1 {
				if strings.TrimSpace(a.logLimitEd.Text()) == "200" {
					a.logLimitEd.SetText("50")
				}
				a.logSelectedSvc = ""
				a.logSvcCycleIdx = -1
				a.logSvcMenuOpen = false
			} else if len(a.logServices) == 0 && a.session.IsConnected() {
				a.discoverLogServices(false)
			}
			if changed && a.session.IsConnected() {
				a.queryLogs()
			}
		}
	}
	if a.logSearchToggleBtn.Clicked(gtx) {
		a.logSearchOpen = !a.logSearchOpen
		a.filterAnim.Trigger(180 * time.Millisecond)
	}
	if a.logSvcBtn.Clicked(gtx) {
		a.logSvcMenuOpen = !a.logSvcMenuOpen
		a.logSevMenuOpen = false
		a.filterAnim.Trigger(180 * time.Millisecond)
		if a.logSvcMenuOpen && len(a.logServices) == 0 && a.session.IsConnected() {
			a.discoverLogServices(false)
		}
	}
	if a.logSvcAutoBtn.Clicked(gtx) {
		a.logSelectedSvc = ""
		a.logSvcCycleIdx = -1
		a.logSvcMenuOpen = false
	}
	if a.logSevBtn.Clicked(gtx) {
		a.logSevMenuOpen = !a.logSevMenuOpen
		a.logSvcMenuOpen = false
		a.filterAnim.Trigger(180 * time.Millisecond)
	}
	for i, sev := range logSeverities {
		if a.logSevOptBtns[i].Clicked(gtx) {
			a.logSeverity = sev
			a.logSevMenuOpen = false
			a.mu.Lock()
			a.applyLogClientFiltersLocked()
			a.mu.Unlock()
		}
	}
	if a.logQueryBtn.Clicked(gtx) {
		a.queryLogs()
	}
	for {
		if _, ok := a.logSearchEd.Update(gtx); !ok {
			break
		}
		a.mu.Lock()
		a.applyLogClientFiltersLocked()
		a.mu.Unlock()
	}
}

func (a *App) layoutLogsPage(gtx layout.Context) layout.Dimensions {
	a.processLogEvents(gtx)
	a.mu.Lock()
	busy := a.logBusy
	status := a.logStatus
	prog := a.logProgress
	errMsg := a.logErr
	readErrs := a.logReadErrors
	filtered := a.logFiltered
	selIdx := a.logSelectedIdx
	svcs := a.logServices
	selSvcURL := a.logSelectedSvc
	a.mu.Unlock()

	if len(a.logRowBtns) != len(filtered) {
		a.logRowBtns = make([]widget.Clickable, len(filtered))
	}
	for i := range a.logRowBtns {
		if a.logRowBtns[i].Clicked(gtx) {
			a.mu.Lock()
			if a.logSelectedIdx != i {
				a.detailAnim.Trigger(220 * time.Millisecond)
			}
			a.logSelectedIdx = i
			a.logRawForIdx = i
			a.logRawEd.SetText(filtered[i].RawJSON)
			a.mu.Unlock()
			selIdx = i
		}
	}

	if selIdx >= 0 && selIdx < len(filtered) {
		rec := filtered[selIdx]
		if a.logOpenResBtn.Clicked(gtx) && rec.URL != "" {
			a.openResourceURL(rec.URL)
		}
		if a.logCopyJSONBtn.Clicked(gtx) {
			gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(rec.RawJSON))})
			a.mu.Lock()
			a.logStatus = "Copied log JSON to clipboard"
			a.mu.Unlock()
		}
	}

	if len(a.logSvcOptBtns) != len(svcs) {
		a.logSvcOptBtns = make([]widget.Clickable, len(svcs))
	}
	for i := range a.logSvcOptBtns {
		if a.logSvcOptBtns[i].Clicked(gtx) {
			a.logSelectedSvc = svcs[i].URL
			a.logSvcCycleIdx = i
			a.logSvcMenuOpen = false
			selSvcURL = svcs[i].URL
		}
	}

	svcLabel := "Auto"
	if selSvcURL != "" {
		for _, s := range svcs {
			if s.URL == selSvcURL {
				svcLabel = s.DisplayName()
				break
			}
		}
	}

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		// Column 2: #F2F2F2 Master Log List (like Outlook's "All ⌄  🔍" column)
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.middleListPane(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(14), Top: unit.Dp(12), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									btn := &a.logModeMenuBtn
									return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										if btn.Hovered() {
											pointer.CursorPointer.Add(gtx.Ops)
										}
										bg := color.NRGBA{}
										if a.logModeMenuOpen {
											bg = metro.BgSidebarActive
										} else if btn.Hovered() {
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
															lbl := material.Label(a.theme.Mat, unit.Sp(15.5), logModes[a.logMode].label)
															lbl.Font = a.theme.Font(font.Medium)
															lbl.Color = metro.FgPrimary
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
									return a.logSearchToggleBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										if a.logSearchToggleBtn.Hovered() {
											pointer.CursorPointer.Add(gtx.Ops)
										}
										return metro.DrawIcon(gtx, metro.IconBrowser, gtx.Dp(20), metro.FgPrimary)
									})
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !a.logModeMenuOpen {
							return layout.Dimensions{}
						}
						return a.filterAnim.SlideY(gtx, unit.Dp(10), func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								r := gtx.Dp(6)
								return layout.Background{}.Layout(gtx,
									func(gtx layout.Context) layout.Dimensions {
										metro.FillRRect(gtx, gtx.Constraints.Min, r, metro.BgCard)
										metro.StrokeRRect(gtx, gtx.Constraints.Min, r, 1, metro.CardBorder)
										return layout.Dimensions{Size: gtx.Constraints.Min}
									},
									func(gtx layout.Context) layout.Dimensions {
										rows := make([]layout.FlexChild, 0, len(logModes))
										for i := range logModes {
											idx := i
											m := logModes[idx]
											active := idx == a.logMode
											rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return a.dropdownOptionRow(gtx, &a.logModeBtns[idx], m.label, m.desc, active)
											}))
										}
										return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(2)}.Layout(gtx, rows...)
										})
									},
								)
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !a.logSearchOpen {
							return layout.Dimensions{}
						}
						return a.filterAnim.SlideY(gtx, unit.Dp(10), func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(14), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return metro.TextInput(gtx, a.theme, &a.logSearchEd, "Search logs…", true)
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if len(filtered) == 0 {
							return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(16), Top: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(12), "No log entries.\nClick Query in the header bar.")
								lbl.Color = metro.FgMuted
								return lbl.Layout(gtx)
							})
						}
						return material.List(a.theme.Mat, &a.logList).Layout(gtx, len(filtered), func(gtx layout.Context, i int) layout.Dimensions {
							rec := filtered[i]
							fg, _ := metro.StatusColors(rec.Severity)
							ic := metro.IconInfo
							if fg == metro.Success {
								ic = metro.IconCheck
							} else if fg == metro.ErrorColor || fg == metro.Warning {
								ic = metro.IconWarning
							}
							shortTs := rec.Timestamp
							if len(shortTs) > 16 {
								shortTs = shortTs[:16]
							}
							return a.masterRow(gtx, &a.logRowBtns[i], i == selIdx, rec.EntryID+" · "+rec.Service.Name(), rec.Message, shortTs, ic, fg)
						})
					}),
				)
			})
		}),
		layout.Rigid(metro.VHairline),
		// Column 3: Granite card hosting filter panel + Log Detail
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			pad := unit.Dp(20)
			if gtx.Constraints.Max.X < gtx.Dp(560) {
				pad = unit.Dp(12)
			}
			return layout.Inset{Left: pad, Right: pad, Top: unit.Dp(16), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return metro.Card(gtx, func(gtx layout.Context) layout.Dimensions {
					innerW := gtx.Constraints.Max.X
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						txt := status
						col := metro.FgSecondary
						if busy {
							txt = prog
							if txt == "" {
								txt = status
							}
							col = metro.Teal
						}
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(11.5), txt)
								lbl.Color = col
								lbl.MaxLines = 1
								return lbl.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if selIdx < 0 || selIdx >= len(filtered) {
									return layout.Dimensions{}
								}
								return metro.TopCircleButton(gtx, a.theme, &a.logCopyJSONBtn, metro.IconCopy, false)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if selIdx < 0 || selIdx >= len(filtered) {
									return layout.Dimensions{}
								}
								return metro.TopCircleButton(gtx, a.theme, &a.logOpenResBtn, metro.IconOpenInNew, false)
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !a.logFilterExpanded {
							return layout.Dimensions{}
						}
						return a.filterAnim.SlideY(gtx, unit.Dp(14), func(gtx layout.Context) layout.Dimensions {
							return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Background{}.Layout(gtx,
								func(gtx layout.Context) layout.Dimensions {
									metro.FillRect(gtx, gtx.Constraints.Min, metro.BgSurface)
									metro.StrokeRect(gtx, gtx.Constraints.Min, 1, metro.Divider)
									return layout.Dimensions{Size: gtx.Constraints.Min}
								},
								func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(8)}.Layout(gtx,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												svcItem := func(gtx layout.Context) layout.Dimensions {
													if a.logMode == 1 {
														lbl := material.Label(a.theme.Mat, unit.Sp(11), redfish.HgxLogEntriesURL)
														lbl.Font = a.theme.MonoFont()
														lbl.Color = metro.FgMuted
														lbl.MaxLines = 1
														return lbl.Layout(gtx)
													}
													return metro.DropdownButton(gtx, a.theme, &a.logSvcBtn, "Service: "+svcLabel, a.logSvcMenuOpen)
												}
												sevItem := func(gtx layout.Context) layout.Dimensions {
													return metro.DropdownButton(gtx, a.theme, &a.logSevBtn, "Severity: "+a.logSeverity, a.logSevMenuOpen)
												}
												limitItem := func(gtx layout.Context) layout.Dimensions {
													w := gtx.Dp(74)
													gtx.Constraints.Min.X = w
													gtx.Constraints.Max.X = w
													return metro.TextInput(gtx, a.theme, &a.logLimitEd, "Limit", true)
												}
												queryItem := func(gtx layout.Context) layout.Dimensions {
													return metro.Button(gtx, a.theme, &a.logQueryBtn, "Query", metro.BtnAccent)
												}
												if innerW < gtx.Dp(480) {
													return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(6)}.Layout(gtx,
														layout.Rigid(func(gtx layout.Context) layout.Dimensions {
															return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6), Alignment: layout.Middle}.Layout(gtx,
																layout.Rigid(svcItem),
																layout.Rigid(sevItem),
															)
														}),
														layout.Rigid(func(gtx layout.Context) layout.Dimensions {
															return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6), Alignment: layout.Middle}.Layout(gtx,
																layout.Rigid(limitItem),
																layout.Rigid(queryItem),
															)
														}),
													)
												}
												return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6), Alignment: layout.Middle}.Layout(gtx,
													layout.Rigid(svcItem),
													layout.Rigid(sevItem),
													layout.Rigid(limitItem),
													layout.Rigid(queryItem),
												)
											}),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												if !a.logSvcMenuOpen || a.logMode == 1 {
													return layout.Dimensions{}
												}
												r := gtx.Dp(6)
												return layout.Background{}.Layout(gtx,
													func(gtx layout.Context) layout.Dimensions {
														metro.FillRRect(gtx, gtx.Constraints.Min, r, metro.BgCard)
														metro.StrokeRRect(gtx, gtx.Constraints.Min, r, 1, metro.CardBorder)
														return layout.Dimensions{Size: gtx.Constraints.Min}
													},
													func(gtx layout.Context) layout.Dimensions {
														rows := make([]layout.FlexChild, 0, len(svcs)+2)
														rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
															return a.dropdownOptionRow(gtx, &a.logSvcAutoBtn, "Auto (All matching)", "Use services matching selected mode", selSvcURL == "")
														}))
														if len(svcs) == 0 {
															rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
																return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(4), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
																	lbl := material.Label(a.theme.Mat, unit.Sp(11.5), "Discovering log services…")
																	lbl.Color = metro.FgMuted
																	return lbl.Layout(gtx)
																})
															}))
														} else {
															for i := range svcs {
																idx := i
																s := svcs[idx]
																rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
																	return a.dropdownOptionRow(gtx, &a.logSvcOptBtns[idx], s.DisplayName(), s.URL, selSvcURL == s.URL)
																}))
															}
														}
														return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
															return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(2)}.Layout(gtx, rows...)
														})
													},
												)
											}),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												if !a.logSevMenuOpen {
													return layout.Dimensions{}
												}
												r := gtx.Dp(6)
												return layout.Background{}.Layout(gtx,
													func(gtx layout.Context) layout.Dimensions {
														metro.FillRRect(gtx, gtx.Constraints.Min, r, metro.BgCard)
														metro.StrokeRRect(gtx, gtx.Constraints.Min, r, 1, metro.CardBorder)
														return layout.Dimensions{Size: gtx.Constraints.Min}
													},
													func(gtx layout.Context) layout.Dimensions {
														btns := make([]layout.FlexChild, 0, len(logSeverities))
														for i, sev := range logSeverities {
															idx := i
															s := sev
															st := metro.BtnNeutral
															if a.logSeverity == s {
																st = metro.BtnAccent
															}
															btns = append(btns, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
																return metro.Button(gtx, a.theme, &a.logSevOptBtns[idx], s, st)
															}))
														}
														return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
															if innerW < gtx.Dp(560) && len(btns) > 4 {
																return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(6)}.Layout(gtx,
																	layout.Rigid(func(gtx layout.Context) layout.Dimensions {
																		return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6), Alignment: layout.Middle}.Layout(gtx, btns[:4]...)
																	}),
																	layout.Rigid(func(gtx layout.Context) layout.Dimensions {
																		return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6), Alignment: layout.Middle}.Layout(gtx, btns[4:]...)
																	}),
																)
															}
															return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6), Alignment: layout.Middle}.Layout(gtx, btns...)
														})
													},
												)
											}),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6)}.Layout(gtx,
													layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
														return metro.TextInput(gtx, a.theme, &a.logExactDateEd, "Exact YYYY-MM-DD", true)
													}),
													layout.Flexed(0.85, func(gtx layout.Context) layout.Dimensions {
														return metro.TextInput(gtx, a.theme, &a.logExactTimeEd, "Time H:mm[:ss]", true)
													}),
													layout.Flexed(0.85, func(gtx layout.Context) layout.Dimensions {
														return metro.TextInput(gtx, a.theme, &a.logDurationEd, "Window (30m / 2h)", true)
													}),
												)
											}),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												startDate := func(gtx layout.Context) layout.Dimensions {
													return metro.TextInput(gtx, a.theme, &a.logStartDateEd, "Start YYYY-MM-DD", true)
												}
												startTime := func(gtx layout.Context) layout.Dimensions {
													return metro.TextInput(gtx, a.theme, &a.logStartTimeEd, "Start H:mm", true)
												}
												endDate := func(gtx layout.Context) layout.Dimensions {
													return metro.TextInput(gtx, a.theme, &a.logEndDateEd, "End YYYY-MM-DD", true)
												}
												endTime := func(gtx layout.Context) layout.Dimensions {
													return metro.TextInput(gtx, a.theme, &a.logEndTimeEd, "End H:mm", true)
												}
												if innerW < gtx.Dp(480) {
													return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(6)}.Layout(gtx,
														layout.Rigid(func(gtx layout.Context) layout.Dimensions {
															return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6)}.Layout(gtx,
																layout.Flexed(1, startDate),
																layout.Flexed(0.75, startTime),
															)
														}),
														layout.Rigid(func(gtx layout.Context) layout.Dimensions {
															return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6)}.Layout(gtx,
																layout.Flexed(1, endDate),
																layout.Flexed(0.75, endTime),
															)
														}),
													)
												}
												return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6)}.Layout(gtx,
													layout.Flexed(1, startDate),
													layout.Flexed(0.75, startTime),
													layout.Flexed(1, endDate),
													layout.Flexed(0.75, endTime),
												)
											}),
										)
									})
								},
							)
						})
						})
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
					layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if selIdx < 0 || selIdx >= len(filtered) {
							lbl := material.Label(a.theme.Mat, unit.Sp(13), "Select a log entry on the left to inspect its details and raw JSON.")
							lbl.Color = metro.FgMuted
							return lbl.Layout(gtx)
						}
						rec := filtered[selIdx]
						fg, bg := metro.StatusColors(rec.Severity)
						detailRows := []layout.Widget{
							func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(10)}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return metro.DetailHeadline(gtx, a.theme, "Entry "+rec.EntryID)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return metro.Badge(gtx, a.theme, rec.Severity, fg, bg)
									}),
								)
							},
							func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(13.5), rec.Message)
								lbl.Color = metro.FgPrimary
								return lbl.Layout(gtx)
							},
							func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, metro.Hairline)
							},
							func(gtx layout.Context) layout.Dimensions { return a.kvRow(gtx, "Service", rec.Service.DisplayName()) },
							func(gtx layout.Context) layout.Dimensions { return a.kvRow(gtx, "Timestamp", rec.Timestamp) },
							func(gtx layout.Context) layout.Dimensions { return a.kvRow(gtx, "Message ID", rec.MessageID) },
							func(gtx layout.Context) layout.Dimensions { return a.kvRow(gtx, "Source", rec.Origin) },
							func(gtx layout.Context) layout.Dimensions { return a.kvRow(gtx, "Resolution", rec.Resolution) },
							func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									gtx.Constraints.Min.Y = gtx.Dp(200)
									return metro.MonoBox(gtx, a.theme, &a.logRawEd, "")
								})
							},
						}
						return a.detailAnim.SlideX(gtx, unit.Dp(14), func(gtx layout.Context) layout.Dimensions {
							return material.List(a.theme.Mat, &a.logDetailList).Layout(gtx, len(detailRows), func(gtx layout.Context, i int) layout.Dimensions {
								return layout.Inset{Bottom: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, detailRows[i])
							})
						})
					}),
				)
				})
			})
		}),
	)
}

func (a *App) layoutLogsAppBar(gtx layout.Context) layout.Dimensions {
	if a.logFilterToggleBtn.Clicked(gtx) {
		a.logFilterExpanded = !a.logFilterExpanded
		a.filterAnim.Trigger(180 * time.Millisecond)
	}
	if a.logClearFiltersBtn.Clicked(gtx) {
		a.logExactDateEd.SetText("")
		a.logExactTimeEd.SetText("")
		a.logStartDateEd.SetText("")
		a.logStartTimeEd.SetText("")
		a.logEndDateEd.SetText("")
		a.logEndTimeEd.SetText("")
		a.logDurationEd.SetText("")
		a.logSearchEd.SetText("")
		a.logSeverity = "All"
		a.logSelectedSvc = ""
		a.logSvcCycleIdx = -1
		a.logSvcMenuOpen = false
		a.logSevMenuOpen = false
		a.mu.Lock()
		a.applyLogClientFiltersLocked()
		a.mu.Unlock()
	}
	if a.logHeaderQueryBtn.Clicked(gtx) {
		a.queryLogs()
	}

	a.mu.Lock()
	busy := a.logBusy
	filtered := a.logFiltered
	readErrs := a.logReadErrors
	host := a.logHost
	modeLabel := logModes[a.logMode].label
	a.mu.Unlock()

	if a.logRefreshBtn.Clicked(gtx) {
		if a.logMode == 1 {
			if svc := a.session.CurrentService(); svc != nil {
				svc.Client.ClearCache()
			}
			a.queryLogs()
		} else {
			a.discoverLogServices(true)
		}
	}
	if a.logCancelBtn.Clicked(gtx) {
		a.mu.Lock()
		fn := a.logCancel
		a.mu.Unlock()
		if fn != nil {
			fn()
		}
	}
	if a.logExportTxtBtn.Clicked(gtx) && len(filtered) > 0 {
		txt := export.FormatLogs(host, modeLabel, filtered, readErrs)
		a.exportTextFile("bmc_"+export.SafeFileHost(host)+"_logs", txt, false, func(m string) {
			a.mu.Lock()
			a.logStatus = m
			a.mu.Unlock()
		})
	}
	if a.logExportJSONBtn.Clicked(gtx) && len(filtered) > 0 {
		js := export.FormatLogsJSON(filtered)
		a.exportTextFile("bmc_"+export.SafeFileHost(host)+"_logs", js, true, func(m string) {
			a.mu.Lock()
			a.logStatus = m
			a.mu.Unlock()
		})
	}

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(5)}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.logFilterToggleBtn, metro.IconFilter, a.logFilterExpanded, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.logClearFiltersBtn, metro.IconClear, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !busy {
				return layout.Dimensions{}
			}
			return metro.HeaderIconButton(gtx, a.theme, &a.logCancelBtn, metro.IconCancel, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.logExportTxtBtn, metro.IconExport, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.logExportJSONBtn, metro.IconSave, false, false)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderPillButton(gtx, a.theme, &a.logHeaderQueryBtn, metro.IconBrowser, "Query", metro.BtnAccent)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderIconButton(gtx, a.theme, &a.logRefreshBtn, metro.IconSync, false, false)
		}),
	)
}

func (a *App) dropdownOptionRow(gtx layout.Context, btn *widget.Clickable, title, desc string, active bool) layout.Dimensions {
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if btn.Hovered() {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		bg := color.NRGBA{}
		fg := metro.FgPrimary
		subCol := metro.FgMuted
		if active {
			bg = metro.Accent
			fg = metro.FgOnTeal
			subCol = color.NRGBA{R: 0xE8, G: 0xF2, B: 0xFD, A: 0xFF}
		} else if btn.Hovered() {
			bg = metro.BgListHover
		}
		return layout.Background{}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				if bg.A > 0 {
					metro.FillRRect(gtx, gtx.Constraints.Min, gtx.Dp(5), bg)
				}
				return layout.Dimensions{Size: gtx.Constraints.Min}
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(1)}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Label(a.theme.Mat, unit.Sp(12.5), title)
									lbl.Font = a.theme.Font(font.Medium)
									lbl.Color = fg
									return lbl.Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if desc == "" {
										return layout.Dimensions{}
									}
									lbl := material.Label(a.theme.Mat, unit.Sp(10.5), desc)
									lbl.Color = subCol
									return lbl.Layout(gtx)
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !active {
								return layout.Dimensions{}
							}
							return metro.DrawIcon(gtx, metro.IconCheck, gtx.Dp(14), fg)
						}),
					)
				})
			},
		)
	})
}
