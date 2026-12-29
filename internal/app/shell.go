package app

import (
	"image/color"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/ui/metro"
)

func (a *App) isActivePageBusy() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch a.activePage {
	case PageConnect:
		return a.connBusy
	case PageOverview:
		return a.ovBusy
	case PageKvm:
		if a.kvmClient == nil {
			return false
		}
		_, fw, _, _ := a.kvmClient.LatestFrame()
		return fw == 0
	case PageLogs:
		return a.logBusy
	case PageComponents:
		return a.cmpBusy
	case PageBrowser:
		return a.brBusy
	case PageBOM:
		return a.bomBusy
	default:
		return false
	}
}

// Layout renders the elementary OS (Pantheon / Granite) desktop shell:
//   - Top 50dp silver HeaderBar with contextual actions + 2dp Blueberry progress bar
//   - Left 216dp Granite SourceList (#EFEFEF) with uppercase headers & rounded selection pills
//   - Right workspace (#F4F5F7) hosting master list (#FAFAFA) and rounded white cards (#FFFFFF)
func (a *App) Layout(gtx layout.Context) layout.Dimensions {
	a.drainUI()

	if a.confirm.open {
		if a.confirmCancel.Clicked(gtx) {
			a.confirm.open = false
		}
		if a.confirmOK.Clicked(gtx) {
			fn := a.confirm.onConfirm
			a.confirm.open = false
			if fn != nil {
				fn()
			}
		}
	}
	for i := range a.navBtns {
		if a.navBtns[i].Clicked(gtx) {
			a.switchPage(Page(i))
		}
	}
	if a.aboutBtn.Clicked(gtx) {
		a.showConfirm(
			"BMC Redfish Viewer",
			"Pure Go + Gio cross-platform client styled after elementary OS (Pantheon / Granite).\nInter + Adwaita Mono typography & Material symbolic icons.\nAuthor: Github@IcingTomato · https://icing.fun",
			"https://github.com/IcingTomato/BMC.RedfishViewer",
			"Close",
			false,
			nil,
		)
	}

	if a.confirm.open || a.fileBrowser.open {
		for {
			ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
			if !ok {
				break
			}
			if kev, ok := ev.(key.Event); ok {
				a.handleGlobalKey(kev)
			}
		}
	}

	curHost := a.session.SelectedHost()
	busy := a.isActivePageBusy()

	return layout.Stack{}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				// Top elementary OS HeaderBar (50dp)
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return metro.HeaderBar(gtx,
						func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(10)}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.DrawIcon(gtx, metro.IconConnect, gtx.Dp(18), metro.Accent)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									lbl := material.Label(a.theme.Mat, unit.Sp(13.5), "BMC Redfish Viewer")
									lbl.Font = a.theme.Font(font.Bold)
									lbl.Color = metro.FgPrimary
									lbl.MaxLines = 1
									return lbl.Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if curHost == nil {
										return layout.Dimensions{}
									}
									fg, bg := metro.StatusColors(curHost.StatusText())
									return metro.Badge(gtx, a.theme, curHost.Host, fg, bg)
								}),
							)
						},
						func(gtx layout.Context) layout.Dimensions {
							return a.appBarAnim.SlideY(gtx, unit.Dp(8), a.layoutActiveHeaderActions)
						},
						busy,
					)
				}),
				// Main Workspace (SourceList | Active Page)
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						// Column 1: #EFEFEF Granite SourceList
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							railW := gtx.Dp(204)
							if gtx.Constraints.Max.X < 1200 {
								railW = gtx.Dp(176)
							}
							gtx.Constraints.Min.X = railW
							gtx.Constraints.Max.X = railW
							return a.layoutNavSidebar(gtx)
						}),
						layout.Rigid(metro.VHairline),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Background{}.Layout(gtx,
								func(gtx layout.Context) layout.Dimensions {
									metro.FillRect(gtx, gtx.Constraints.Max, metro.BgCanvas)
									return layout.Dimensions{Size: gtx.Constraints.Max}
								},
								func(gtx layout.Context) layout.Dimensions {
									return a.pageAnim.SlideX(gtx, unit.Dp(18), a.layoutActivePage)
								},
							)
						}),
					)
				}),
			)
		}),
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			if a.confirm.open {
				return metro.ConfirmModal(gtx, a.theme, &a.modalAnim, a.confirm.title, a.confirm.message, a.confirm.target, a.confirm.primaryText, a.confirm.danger, &a.confirmCancel, &a.confirmOK)
			}
			if a.fileBrowser.open {
				return a.layoutFileBrowserModal(gtx)
			}
			return layout.Dimensions{}
		}),
	)
}

func (a *App) sidebarSectionHeader(gtx layout.Context, title string) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(12), Top: unit.Dp(14), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := material.Label(a.theme.Mat, unit.Sp(10.5), title)
		lbl.Font = a.theme.Font(font.Bold)
		lbl.Color = metro.FgMuted
		lbl.MaxLines = 1
		return lbl.Layout(gtx)
	})
}

func (a *App) layoutNavSidebar(gtx layout.Context) layout.Dimensions {
	hosts := a.session.Hosts()
	selHostIdx := a.session.SelectedIndex()
	if len(a.hostBtns) != len(hosts) {
		a.hostBtns = make([]widget.Clickable, len(hosts))
	}
	for i := range a.hostBtns {
		if a.hostBtns[i].Clicked(gtx) {
			a.selectHost(i)
		}
	}

	a.mu.Lock()
	logCnt := len(a.logFiltered)
	cmpCnt := len(a.cmpFiltered)
	a.mu.Unlock()

	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			metro.FillRect(gtx, gtx.Constraints.Max, metro.BgSidebar)
			return layout.Dimensions{Size: gtx.Constraints.Max}
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.sidebarSectionHeader(gtx, "VIEWS")
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.sidebarNavRow(gtx, &a.navBtns[PageConnect], metro.IconConnect, "Hosts", len(hosts), a.activePage == PageConnect)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.sidebarNavRow(gtx, &a.navBtns[PageOverview], metro.IconOverview, "Overview", 0, a.activePage == PageOverview)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.sidebarNavRow(gtx, &a.navBtns[PageKvm], metro.IconKvm, "Native KVM", 0, a.activePage == PageKvm)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.sidebarNavRow(gtx, &a.navBtns[PageLogs], metro.IconLogs, "Log Center", logCnt, a.activePage == PageLogs)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.sidebarNavRow(gtx, &a.navBtns[PageComponents], metro.IconComponents, "Components", cmpCnt, a.activePage == PageComponents)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.sidebarNavRow(gtx, &a.navBtns[PageBrowser], metro.IconBrowser, "Browser", 0, a.activePage == PageBrowser)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.sidebarNavRow(gtx, &a.navBtns[PageBOM], metro.IconBom, "BOM Collector", 0, a.activePage == PageBOM)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.sidebarSectionHeader(gtx, "CONNECTED HOSTS")
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if len(hosts) == 0 {
						return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(12), Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Label(a.theme.Mat, unit.Sp(11.5), "No active BMCs")
							lbl.Color = metro.FgMuted
							return lbl.Layout(gtx)
						})
					}
					return material.List(a.theme.Mat, &a.hostList).Layout(gtx, len(hosts), func(gtx layout.Context, i int) layout.Dimensions {
						h := hosts[i]
						if h == nil {
							return layout.Dimensions{}
						}
						btn := &a.hostBtns[i]
						selected := i == selHostIdx
						bg := color.NRGBA{}
						fg := metro.FgSecondary
						if selected {
							bg = metro.BgSidebarActive
							fg = metro.FgSidebarActive
						} else if btn.Hovered() {
							bg = metro.BgSidebarHover
							fg = metro.FgPrimary
						}
						return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								if btn.Hovered() {
									pointer.CursorPointer.Add(gtx.Ops)
								}
								return metro.WithPressScale(gtx, btn.Pressed(), 0.98, func(gtx layout.Context) layout.Dimensions {
									return layout.Background{}.Layout(gtx,
										func(gtx layout.Context) layout.Dimensions {
											if bg.A > 0 {
												metro.FillRRect(gtx, gtx.Constraints.Min, gtx.Dp(6), bg)
											}
											return layout.Dimensions{Size: gtx.Constraints.Min}
										},
										func(gtx layout.Context) layout.Dimensions {
											return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												ic := metro.IconCheck
												icCol := metro.Success
												if !h.IsOnline {
													ic = metro.IconWarning
													icCol = metro.ErrorColor
												}
												return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
													layout.Rigid(func(gtx layout.Context) layout.Dimensions {
														return metro.DrawIcon(gtx, ic, gtx.Dp(14), icCol)
													}),
													layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
														lbl := material.Label(a.theme.Mat, unit.Sp(12), h.Host)
														if selected {
															lbl.Font = a.theme.Font(font.SemiBold)
														}
														lbl.Color = fg
														lbl.MaxLines = 1
														return lbl.Layout(gtx)
													}),
												)
											})
										},
									)
								})
							})
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, metro.Hairline)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return a.aboutBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							if a.aboutBtn.Hovered() {
								pointer.CursorPointer.Add(gtx.Ops)
							}
							bg := color.NRGBA{}
							if a.aboutBtn.Hovered() {
								bg = metro.BgSidebarHover
							}
							return layout.Background{}.Layout(gtx,
								func(gtx layout.Context) layout.Dimensions {
									if bg.A > 0 {
										metro.FillRRect(gtx, gtx.Constraints.Min, gtx.Dp(6), bg)
									}
									return layout.Dimensions{Size: gtx.Constraints.Min}
								},
								func(gtx layout.Context) layout.Dimensions {
									return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return metro.DrawIcon(gtx, metro.IconInfo, gtx.Dp(15), metro.FgSecondary)
											}),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												lbl := material.Label(a.theme.Mat, unit.Sp(12), "About")
												lbl.Color = metro.FgSecondary
												return lbl.Layout(gtx)
											}),
										)
									})
								},
							)
						})
					})
				}),
			)
		},
	)
}

func (a *App) sidebarNavRow(gtx layout.Context, btn *widget.Clickable, icon metro.IconKind, label string, count int, active bool) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if btn.Hovered() {
				pointer.CursorPointer.Add(gtx.Ops)
			}
			bg := color.NRGBA{}
			fg := metro.FgPrimary
			icCol := metro.FgSecondary
			if active {
				bg = metro.BgSidebarActive
				fg = metro.FgSidebarActive
				icCol = metro.Accent
			} else if btn.Hovered() {
				bg = metro.BgSidebarHover
			}
			return metro.WithPressScale(gtx, btn.Pressed(), 0.98, func(gtx layout.Context) layout.Dimensions {
				return layout.Background{}.Layout(gtx,
					func(gtx layout.Context) layout.Dimensions {
						if bg.A > 0 {
							metro.FillRRect(gtx, gtx.Constraints.Min, gtx.Dp(6), bg)
						}
						return layout.Dimensions{Size: gtx.Constraints.Min}
					},
					func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(9)}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.DrawIcon(gtx, icon, gtx.Dp(16), icCol)
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									lbl := material.Label(a.theme.Mat, unit.Sp(12.5), label)
									lbl.Color = fg
									if active {
										lbl.Font = a.theme.Font(font.SemiBold)
									} else {
										lbl.Font = a.theme.Font(font.Medium)
									}
									lbl.MaxLines = 1
									return lbl.Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if count <= 0 {
										return layout.Dimensions{}
									}
									badgeBg := metro.BgSurfaceAlt
									badgeFg := metro.FgSecondary
									if active {
										badgeBg = metro.Accent
										badgeFg = metro.FgOnTeal
									}
									return layout.Background{}.Layout(gtx,
										func(gtx layout.Context) layout.Dimensions {
											metro.FillRRect(gtx, gtx.Constraints.Min, gtx.Dp(8), badgeBg)
											return layout.Dimensions{Size: gtx.Constraints.Min}
										},
										func(gtx layout.Context) layout.Dimensions {
											return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												lbl := material.Label(a.theme.Mat, unit.Sp(10.5), itoa(count))
												lbl.Font = a.theme.Font(font.SemiBold)
												lbl.Color = badgeFg
												return lbl.Layout(gtx)
											})
										},
									)
								}),
							)
						})
					},
				)
			})
		})
	})
}

func (a *App) layoutActivePage(gtx layout.Context) layout.Dimensions {
	switch a.activePage {
	case PageConnect:
		return a.layoutConnectPage(gtx)
	case PageOverview:
		return a.layoutOverviewPage(gtx)
	case PageKvm:
		return a.layoutKvmPage(gtx)
	case PageLogs:
		return a.layoutLogsPage(gtx)
	case PageComponents:
		return a.layoutComponentsPage(gtx)
	case PageBrowser:
		return a.layoutBrowserPage(gtx)
	case PageBOM:
		return a.layoutBomPage(gtx)
	default:
		return a.layoutConnectPage(gtx)
	}
}

func (a *App) layoutActiveHeaderActions(gtx layout.Context) layout.Dimensions {
	switch a.activePage {
	case PageConnect:
		return a.layoutConnectAppBar(gtx)
	case PageOverview:
		return a.layoutOverviewAppBar(gtx)
	case PageKvm:
		return a.layoutKvmAppBar(gtx)
	case PageLogs:
		return a.layoutLogsAppBar(gtx)
	case PageComponents:
		return a.layoutComponentsAppBar(gtx)
	case PageBrowser:
		return a.layoutBrowserAppBar(gtx)
	case PageBOM:
		return a.layoutBomAppBar(gtx)
	default:
		return a.layoutConnectAppBar(gtx)
	}
}

// middleListPane wraps a Column 2 (#FAFAFA) master list with responsive width.
func (a *App) middleListPane(gtx layout.Context, content layout.Widget) layout.Dimensions {
	w := gtx.Dp(280)
	if gtx.Constraints.Max.X < 960 {
		w = gtx.Dp(224)
	}
	if gtx.Constraints.Max.X < 740 {
		w = gtx.Dp(196)
	}
	gtx.Constraints.Min.X = w
	gtx.Constraints.Max.X = w
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			metro.FillRect(gtx, gtx.Constraints.Max, metro.BgList)
			return layout.Dimensions{Size: gtx.Constraints.Max}
		},
		content,
	)
}

// masterRow renders an elementary OS Granite master list item:
// selected row gets an inset 6dp rounded Blueberry (#3689E6) pill with crisp white text.
func (a *App) masterRow(gtx layout.Context, btn *widget.Clickable, selected bool, title, preview, meta string, rightIcon metro.IconKind, iconCol color.NRGBA) layout.Dimensions {
	bg := color.NRGBA{}
	titleCol := metro.FgPrimary
	subCol := metro.FgSecondary
	metaCol := metro.FgMuted
	if selected {
		bg = metro.Accent
		titleCol = metro.FgOnTeal
		subCol = color.NRGBA{R: 0xE8, G: 0xF2, B: 0xFD, A: 0xFF}
		metaCol = color.NRGBA{R: 0xDC, G: 0xEC, B: 0xFC, A: 0xFF}
		iconCol = metro.FgOnTeal
	} else if btn.Hovered() {
		bg = metro.BgListHover
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if btn.Hovered() {
						pointer.CursorPointer.Add(gtx.Ops)
					}
					return metro.WithPressScale(gtx, btn.Pressed(), 0.985, func(gtx layout.Context) layout.Dimensions {
						return layout.Background{}.Layout(gtx,
							func(gtx layout.Context) layout.Dimensions {
								if bg.A > 0 {
									metro.FillRRect(gtx, gtx.Constraints.Min, gtx.Dp(6), bg)
								}
								return layout.Dimensions{Size: gtx.Constraints.Min}
							},
							func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(10), Top: unit.Dp(9), Bottom: unit.Dp(9)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
											return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(2)}.Layout(gtx,
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													lbl := material.Label(a.theme.Mat, unit.Sp(13), title)
													lbl.Font = a.theme.Font(font.SemiBold)
													lbl.Color = titleCol
													lbl.MaxLines = 2
													return lbl.Layout(gtx)
												}),
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													if preview == "" {
														return layout.Dimensions{}
													}
													lbl := material.Label(a.theme.Mat, unit.Sp(11.5), preview)
													lbl.Color = subCol
													lbl.MaxLines = 1
													return lbl.Layout(gtx)
												}),
											)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return layout.Flex{Axis: layout.Vertical, Alignment: layout.End, Gap: gtx.Dp(3)}.Layout(gtx,
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													if iconCol.A == 0 {
														return layout.Dimensions{}
													}
													return metro.DrawIcon(gtx, rightIcon, gtx.Dp(14), iconCol)
												}),
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													if meta == "" {
														return layout.Dimensions{}
													}
													lbl := material.Label(a.theme.Mat, unit.Sp(10.5), meta)
													lbl.Color = metaCol
													lbl.MaxLines = 1
													return lbl.Layout(gtx)
												}),
											)
										}),
									)
								})
							},
						)
					})
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if selected {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(18)}.Layout(gtx, metro.Hairline)
		}),
	)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
