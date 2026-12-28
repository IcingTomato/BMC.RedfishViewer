package app

import (
	"context"
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/config"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/redfish"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/ui/metro"
)

func (a *App) startConnect() {
	a.mu.Lock()
	if a.connCancel != nil {
		a.connCancel()
	}
	port, err := strconv.Atoi(strings.TrimSpace(a.connPortEd.Text()))
	if err != nil || port < 1 || port > 65535 {
		a.connErr = "Port must be between 1 and 65535"
		a.mu.Unlock()
		return
	}
	timeoutSec, err := strconv.ParseFloat(strings.TrimSpace(a.connTimeoutEd.Text()), 64)
	if err != nil || timeoutSec <= 0 {
		a.connErr = "Timeout must be greater than 0 seconds"
		a.mu.Unlock()
		return
	}
	retries := parsePositiveInt(a.connRetriesEd.Text(), -1)
	workers := parsePositiveInt(a.connWorkersEd.Text(), 0)
	if retries < 0 || workers < 1 || workers > 64 {
		a.connErr = "Retries cannot be negative; concurrent hosts must be between 1 and 64"
		a.mu.Unlock()
		return
	}
	user := strings.TrimSpace(a.connUserEd.Text())
	if user == "" {
		user = "admin"
	}
	settings := config.ConnectionSettings{
		Scheme:         a.connScheme,
		Port:           port,
		TimeoutSeconds: timeoutSec,
		Retries:        retries,
		Workers:        workers,
		Insecure:       a.connInsecure.Value,
		UseProxy:       a.connUseProxy.Value,
		CAFilePath:     strings.TrimSpace(a.connCAEd.Text()),
		UserName:       user,
		AuthMode:       a.connAuthMode,
		Password:       a.connPassEd.Text(),
	}
	hostInput := a.connHostEd.Text()
	credFile := strings.TrimSpace(a.connCredEd.Text())

	ctx, cancel := context.WithCancel(context.Background())
	a.connCancel = cancel
	a.connBusy = true
	a.connErr = ""
	a.connStatus = "Connecting…"
	a.connProgress = ""
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			if a.connCancel != nil {
				a.connCancel = nil
			}
			a.connBusy = false
			a.connProgress = ""
			a.mu.Unlock()
			a.wake()
		}()
		results, cerr := a.session.ConnectAll(ctx, settings, hostInput, credFile, func(p redfish.ConnectionProgress) {
			a.mu.Lock()
			a.connProgress = fmt.Sprintf("%d/%d: %s", p.Completed, p.Total, p.Host)
			a.mu.Unlock()
			a.wake()
		})
		if cerr != nil {
			a.mu.Lock()
			a.connErr = formatErrMsg(cerr)
			a.connStatus = "Connection failed"
			a.mu.Unlock()
			return
		}
		_ = config.Save(settings)
		online := 0
		for _, h := range results {
			if h != nil && h.IsOnline {
				online++
			}
		}
		a.mu.Lock()
		a.connStatus = fmt.Sprintf("Connection complete: %d online, %d failed", online, len(results)-online)
		if len(results) > 0 {
			a.connSelectedHostIdx = 0
			for i, h := range results {
				if h != nil && h.IsOnline {
					a.connSelectedHostIdx = i
					break
				}
			}
		}
		if online == 0 {
			if len(results) == 1 && results[0] != nil && results[0].Error != "" {
				a.connErr = results[0].Error
			} else {
				a.connErr = "No BMC could be connected. Select a host on the left to inspect its error."
			}
		} else {
			a.postUI(func() {
				a.connPassEd.SetText("")
			})
		}
		a.mu.Unlock()
	}()
}

func (a *App) processConnectEvents(gtx layout.Context) {
	for {
		ev, ok := a.connPassEd.Update(gtx)
		if !ok {
			break
		}
		if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			a.startConnect()
		}
	}
	if a.connRevealBtn.Clicked(gtx) {
		a.connRevealPass = !a.connRevealPass
		if a.connRevealPass {
			a.connPassEd.Mask = 0
		} else {
			a.connPassEd.Mask = '●'
		}
	}
	if a.connSchemeBtn.Clicked(gtx) {
		if a.connScheme == "https" {
			a.connScheme = "http"
			if strings.TrimSpace(a.connPortEd.Text()) == "443" {
				a.connPortEd.SetText("80")
			}
		} else {
			a.connScheme = "https"
			if strings.TrimSpace(a.connPortEd.Text()) == "80" {
				a.connPortEd.SetText("443")
			}
		}
	}
	if a.connAuthBtn.Clicked(gtx) {
		switch a.connAuthMode {
		case config.AuthBasic:
			a.connAuthMode = config.AuthAuto
		case config.AuthAuto:
			a.connAuthMode = config.AuthSession
		default:
			a.connAuthMode = config.AuthBasic
		}
	}
	if a.connPickCredBtn.Clicked(gtx) {
		a.pickOpenFile("Choose Credential File", []string{".txt", ".csv"}, func(p string) {
			a.postUI(func() {
				a.connCredEd.SetText(p)
			})
		})
	}
	if a.connClearCredBtn.Clicked(gtx) {
		a.connCredEd.SetText("")
	}
	if a.connPickCABtn.Clicked(gtx) {
		a.pickOpenFile("Choose CA Certificate", []string{".pem", ".crt", ".cer", ".der"}, func(p string) {
			a.postUI(func() {
				a.connCAEd.SetText(p)
			})
		})
	}
	if a.connClearCABtn.Clicked(gtx) {
		a.connCAEd.SetText("")
	}
	if a.connConnectBtn.Clicked(gtx) {
		a.startConnect()
	}
	if a.connRetryInsecureBtn.Clicked(gtx) {
		a.connInsecure.Value = true
		a.startConnect()
	}
}

func isTLSError(msg string) bool {
	low := strings.ToLower(msg)
	return strings.Contains(low, "x509") || strings.Contains(low, "certificate") || strings.Contains(low, "tls:")
}

func (a *App) layoutConnectPage(gtx layout.Context) layout.Dimensions {
	a.processConnectEvents(gtx)
	a.mu.Lock()
	busy := a.connBusy
	status := a.connStatus
	errMsg := a.connErr
	prog := a.connProgress
	selIdx := a.connSelectedHostIdx
	a.mu.Unlock()

	hosts := a.session.Hosts()
	if len(a.connResultBtns) != len(hosts) {
		a.connResultBtns = make([]widget.Clickable, len(hosts))
	}
	for i := range a.connResultBtns {
		if a.connResultBtns[i].Clicked(gtx) {
			a.mu.Lock()
			a.connSelectedHostIdx = i
			a.mu.Unlock()
			selIdx = i
			a.selectHost(i)
		}
	}

	var selectedHost *redfish.HostSession
	if selIdx >= 0 && selIdx < len(hosts) {
		selectedHost = hosts[selIdx]
	}

	revealIcon := metro.IconEye
	if a.connRevealPass {
		revealIcon = metro.IconEyeOff
	}

	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		// Column 2: #F2F2F2 Configured Hosts master list
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.middleListPane(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(14), Top: unit.Dp(14), Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									lbl := material.Label(a.theme.Mat, unit.Sp(16), fmt.Sprintf("All hosts (%d)", len(hosts)))
									lbl.Font = a.theme.Font(font.Light)
									lbl.Color = metro.FgPrimary
									return lbl.Layout(gtx)
								}),
							)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if len(hosts) == 0 {
							return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(16), Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(a.theme.Mat, unit.Sp(12), "No hosts connected yet.\nFill in the form on the right and click Connect.")
								lbl.Color = metro.FgMuted
								return lbl.Layout(gtx)
							})
						}
						return material.List(a.theme.Mat, &a.connResultList).Layout(gtx, len(hosts), func(gtx layout.Context, i int) layout.Dimensions {
							h := hosts[i]
							if h == nil {
								return layout.Dimensions{}
							}
							ic := metro.IconCheck
							icCol := metro.Success
							meta := "OK"
							if !h.IsOnline {
								ic = metro.IconWarning
								icCol = metro.ErrorColor
								meta = "ERR"
							}
							return a.masterRow(gtx, &a.connResultBtns[i], i == selIdx, h.Host, h.StatusText(), meta, ic, icCol)
						})
					}),
				)
			})
		}),
		layout.Rigid(metro.VHairline),
		// Column 3: Granite card hosting the connection form
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			pad := unit.Dp(20)
			if gtx.Constraints.Max.X < gtx.Dp(560) {
				pad = unit.Dp(12)
			}
			return layout.Inset{Left: pad, Right: pad, Top: unit.Dp(16), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return metro.Card(gtx, func(gtx layout.Context) layout.Dimensions {
				innerW := gtx.Constraints.Max.X
				showTLSRetry := !a.connInsecure.Value && (isTLSError(errMsg) || (selectedHost != nil && !selectedHost.IsOnline && isTLSError(selectedHost.Error)))
				fieldLabel := func(gtx layout.Context, text string) layout.Dimensions {
					lbl := material.Label(a.theme.Mat, unit.Sp(11.5), text)
					lbl.Font = a.theme.Font(font.Medium)
					lbl.Color = metro.FgSecondary
					lbl.MaxLines = 1
					return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
				}
				items := []layout.Widget{
					// Header
					func(gtx layout.Context) layout.Dimensions {
						return metro.DetailHeadline(gtx, a.theme, "Connect to BMC")
					},
					func(gtx layout.Context) layout.Dimensions {
						lbl := material.Label(a.theme.Mat, unit.Sp(12), "HTTP/1.1 direct LAN connection with broad enterprise BMC TLS compatibility. Passwords are kept on failure and never saved to disk.")
						lbl.Color = metro.FgSecondary
						return lbl.Layout(gtx)
					},
					func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return metro.FieldLabel(gtx, a.theme, "BMC addresses (IP, hostname, IPv4/IPv6 range, CIDR; blank to use credential file)")
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.Y = gtx.Dp(58)
								return metro.TextInput(gtx, a.theme, &a.connHostEd, "e.g. 10.1.6.131, bmc-node-01.lab, 10.1.6.131-140, 10.1.7.0/24", true)
							}),
						)
					},
					func(gtx layout.Context) layout.Dimensions {
						userBlock := func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return fieldLabel(gtx, "Username")
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.TextInput(gtx, a.theme, &a.connUserEd, "admin", false)
								}),
							)
						}
						passBlock := func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return fieldLabel(gtx, "Password")
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6), Alignment: layout.Middle}.Layout(gtx,
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
											return metro.TextInput(gtx, a.theme, &a.connPassEd, "BMC password", false)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return metro.TopCircleButton(gtx, a.theme, &a.connRevealBtn, revealIcon, false)
										}),
									)
								}),
							)
						}
						if innerW < gtx.Dp(420) {
							return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(10)}.Layout(gtx,
								layout.Rigid(userBlock),
								layout.Rigid(passBlock),
							)
						}
						return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(12)}.Layout(gtx,
							layout.Flexed(1, userBlock),
							layout.Flexed(1.2, passBlock),
						)
					},
					// Prominent self-signed TLS toggle & optional system proxy toggle
					func(gtx layout.Context) layout.Dimensions {
						if innerW < gtx.Dp(520) {
							return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(8)}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.Toggle(gtx, a.theme, &a.connInsecure, "Allow self-signed TLS certificates")
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.Toggle(gtx, a.theme, &a.connUseProxy, "Use system HTTP proxy")
								}),
							)
						}
						return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(20), Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return metro.Toggle(gtx, a.theme, &a.connInsecure, "Allow self-signed TLS certificates")
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return metro.Toggle(gtx, a.theme, &a.connUseProxy, "Use system HTTP proxy")
							}),
						)
					},
					func(gtx layout.Context) layout.Dimensions {
						protoCol := func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return fieldLabel(gtx, "Protocol") }),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.Button(gtx, a.theme, &a.connSchemeBtn, strings.ToUpper(a.connScheme), metro.BtnNeutral)
								}),
							)
						}
						portCol := func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return fieldLabel(gtx, "Port") }),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.TextInput(gtx, a.theme, &a.connPortEd, "443", false)
								}),
							)
						}
						timeoutCol := func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return fieldLabel(gtx, "Timeout (s)") }),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.TextInput(gtx, a.theme, &a.connTimeoutEd, "15", false)
								}),
							)
						}
						retriesCol := func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return fieldLabel(gtx, "Retries") }),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.TextInput(gtx, a.theme, &a.connRetriesEd, "2", false)
								}),
							)
						}
						workersCol := func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return fieldLabel(gtx, "Workers") }),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.TextInput(gtx, a.theme, &a.connWorkersEd, "6", false)
								}),
							)
						}
						authCol := func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return fieldLabel(gtx, "Auth") }),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.Button(gtx, a.theme, &a.connAuthBtn, strings.ToUpper(a.connAuthMode), metro.BtnNeutral)
								}),
							)
						}
						if innerW < gtx.Dp(560) {
							return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(10)}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(10), Alignment: layout.End}.Layout(gtx,
										layout.Rigid(protoCol),
										layout.Flexed(1, portCol),
										layout.Rigid(authCol),
									)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(10), Alignment: layout.End}.Layout(gtx,
										layout.Flexed(1, timeoutCol),
										layout.Flexed(1, retriesCol),
										layout.Flexed(1, workersCol),
									)
								}),
							)
						}
						return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(10), Alignment: layout.End}.Layout(gtx,
							layout.Rigid(protoCol),
							layout.Flexed(1, portCol),
							layout.Flexed(1, timeoutCol),
							layout.Flexed(0.8, retriesCol),
							layout.Flexed(0.8, workersCol),
							layout.Rigid(authCol),
						)
					},
					func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return metro.FieldLabel(gtx, a.theme, "Credential file (Host/IP Username Password; CSV, Tab, or spaces)")
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6)}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return metro.TextInput(gtx, a.theme, &a.connCredEd, "Optional credential file path", false)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return metro.Button(gtx, a.theme, &a.connPickCredBtn, "Browse", metro.BtnNeutral)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return metro.Button(gtx, a.theme, &a.connClearCredBtn, "Clear", metro.BtnNeutral)
									}),
								)
							}),
						)
					},
					func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return metro.FieldLabel(gtx, a.theme, "Custom CA certificate bundle (PEM/DER, intermediate chains supported)")
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(6)}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return metro.TextInput(gtx, a.theme, &a.connCAEd, "Optional CA certificate path", false)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return metro.Button(gtx, a.theme, &a.connPickCABtn, "Browse", metro.BtnNeutral)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return metro.Button(gtx, a.theme, &a.connClearCABtn, "Clear", metro.BtnNeutral)
									}),
								)
							}),
						)
					},
					func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Gap: gtx.Dp(10), Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if busy {
									gtx = gtx.Disabled()
								}
								return metro.Button(gtx, a.theme, &a.connConnectBtn, "Connect", metro.BtnAccent)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if !showTLSRetry || busy {
									return layout.Dimensions{}
								}
								return metro.Button(gtx, a.theme, &a.connRetryInsecureBtn, "Allow Self-Signed & Retry", metro.BtnDanger)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								txt := status
								col := metro.FgSecondary
								if busy {
									txt = "Connecting… " + prog
									col = metro.Teal
								}
								lbl := material.Label(a.theme.Mat, unit.Sp(12), txt)
								lbl.Color = col
								return lbl.Layout(gtx)
							}),
						)
					},
					func(gtx layout.Context) layout.Dimensions {
						return metro.NoticeBanner(gtx, a.theme, errMsg, metro.ErrorColor, metro.ErrorBg)
					},
					func(gtx layout.Context) layout.Dimensions {
						if selectedHost == nil || selectedHost.IsOnline || selectedHost.Error == "" || selectedHost.Error == errMsg {
							return layout.Dimensions{}
						}
						return metro.NoticeBanner(gtx, a.theme, selectedHost.Host+": "+selectedHost.Error, metro.ErrorColor, metro.ErrorBg)
					},
				}
				return material.List(a.theme.Mat, &a.connFormList).Layout(gtx, len(items), func(gtx layout.Context, i int) layout.Dimensions {
					return layout.Inset{Bottom: unit.Dp(11), Right: unit.Dp(6)}.Layout(gtx, items[i])
				})
				})
			})
		}),
	)
}

func (a *App) layoutConnectAppBar(gtx layout.Context) layout.Dimensions {
	if a.connHeaderConnectBtn.Clicked(gtx) {
		a.startConnect()
	}
	if a.connCancelBtn.Clicked(gtx) {
		a.mu.Lock()
		fn := a.connCancel
		a.mu.Unlock()
		if fn != nil {
			fn()
		}
	}
	if a.connDisconnectBtn.Clicked(gtx) {
		a.cancelAllOps()
		a.stopKvm()
		a.session.DisconnectAll()
		a.mu.Lock()
		a.connStatus = "Disconnected all hosts"
		a.connErr = ""
		a.connSelectedHostIdx = -1
		a.ovRootRes = nil
		a.ovOwners = nil
		a.ovHost = ""
		a.ovPowerTarget = ""
		a.ovBmcTarget = ""
		a.ovHgxBmcTarget = ""
		a.logHost = ""
		a.cmpHost = ""
		a.brHost = ""
		a.mu.Unlock()
	}

	a.mu.Lock()
	busy := a.connBusy
	a.mu.Unlock()
	hasHosts := len(a.session.Hosts()) > 0
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(6)}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !hasHosts {
				gtx = gtx.Disabled()
			}
			return metro.HeaderPillButton(gtx, a.theme, &a.connDisconnectBtn, metro.IconDisconnect, "Disconnect", metro.BtnNeutral)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !busy {
				return layout.Dimensions{}
			}
			return metro.HeaderPillButton(gtx, a.theme, &a.connCancelBtn, metro.IconCancel, "Cancel", metro.BtnNeutral)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if busy {
				gtx = gtx.Disabled()
			}
			return metro.HeaderPillButton(gtx, a.theme, &a.connHeaderConnectBtn, metro.IconConnect, "Connect", metro.BtnAccent)
		}),
	)
}

var _ = color.NRGBA{}
