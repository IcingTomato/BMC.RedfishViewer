package app

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/ui/metro"
)

type fileBrowserEntry struct {
	name  string
	isDir bool
	size  int64
}

type fileBrowserState struct {
	open        bool
	saveMode    bool
	title       string
	dir         string
	exts        []string
	filterExts  bool
	showHidden  bool
	entries     []fileBrowserEntry
	selectedIdx int
	errMsg      string
	onSubmit    func(string)

	dirEd      widget.Editor
	nameEd     widget.Editor
	list       widget.List
	upBtn      widget.Clickable
	homeBtn    widget.Clickable
	goBtn      widget.Clickable
	filterBtn  widget.Clickable
	hiddenBtn  widget.Clickable
	cancelBtn  widget.Clickable
	confirmBtn widget.Clickable
	rowBtns    []widget.Clickable
}

func (a *App) openFileBrowser(title string, saveMode bool, exts []string, suggestedName string, onSubmit func(string)) {
	fb := &a.fileBrowser
	fb.open = true
	fb.saveMode = saveMode
	fb.title = title
	fb.exts = append([]string(nil), exts...)
	fb.filterExts = len(exts) > 0 && !saveMode
	fb.errMsg = ""
	fb.selectedIdx = -1
	fb.onSubmit = onSubmit
	fb.dirEd.SingleLine = true
	fb.dirEd.Submit = true
	fb.nameEd.SingleLine = true
	fb.nameEd.Submit = true
	fb.list.Axis = layout.Vertical

	if fb.dir == "" {
		if wd, err := os.Getwd(); err == nil && wd != "" {
			fb.dir = wd
		} else if home, err := os.UserHomeDir(); err == nil && home != "" {
			fb.dir = home
		} else {
			fb.dir = "/"
		}
	}
	fb.dirEd.SetText(fb.dir)
	if saveMode {
		fb.nameEd.SetText(suggestedName)
	} else {
		fb.nameEd.SetText("")
	}
	fb.reloadDir()
	a.modalAnim.Trigger(200 * 1e6)
}

func (fb *fileBrowserState) matchExt(name string) bool {
	if !fb.filterExts || len(fb.exts) == 0 {
		return true
	}
	low := strings.ToLower(name)
	for _, ext := range fb.exts {
		e := strings.ToLower(strings.TrimSpace(ext))
		if e != "" && strings.HasSuffix(low, e) {
			return true
		}
	}
	return false
}

func (fb *fileBrowserState) reloadDir() {
	fb.errMsg = ""
	fb.selectedIdx = -1
	clean := filepath.Clean(fb.dir)
	dirEntries, err := os.ReadDir(clean)
	if err != nil {
		fb.errMsg = err.Error()
		fb.entries = nil
		return
	}
	fb.dir = clean
	fb.dirEd.SetText(clean)

	out := make([]fileBrowserEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if !fb.showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		isDir := de.IsDir()
		var size int64
		if !isDir {
			if !fb.matchExt(name) {
				continue
			}
			if info, err := de.Info(); err == nil {
				size = info.Size()
			}
		}
		out = append(out, fileBrowserEntry{
			name:  name,
			isDir: isDir,
			size:  size,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].isDir != out[j].isDir {
			return out[i].isDir
		}
		return strings.ToLower(out[i].name) < strings.ToLower(out[j].name)
	})
	fb.entries = out
	fb.rowBtns = make([]widget.Clickable, len(out))
}

func (fb *fileBrowserState) confirmSelection() {
	raw := strings.TrimSpace(fb.nameEd.Text())
	if raw == "" {
		if fb.saveMode {
			fb.errMsg = "Please enter a file name"
		} else {
			fb.errMsg = "Please select a file"
		}
		return
	}
	full := raw
	if !filepath.IsAbs(full) {
		full = filepath.Join(fb.dir, raw)
	}
	full = filepath.Clean(full)
	if !fb.saveMode {
		info, err := os.Stat(full)
		if err != nil {
			fb.errMsg = err.Error()
			return
		}
		if info.IsDir() {
			fb.dir = full
			fb.nameEd.SetText("")
			fb.reloadDir()
			return
		}
	}
	fn := fb.onSubmit
	fb.open = false
	if fn != nil {
		fn(full)
	}
}

func formatFileSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func (a *App) layoutFileBrowserModal(gtx layout.Context) layout.Dimensions {
	fb := &a.fileBrowser

	// Process all clicks and submits BEFORE laying out widgets.
	if fb.cancelBtn.Clicked(gtx) {
		fb.open = false
	}
	if fb.confirmBtn.Clicked(gtx) {
		fb.confirmSelection()
	}
	if fb.upBtn.Clicked(gtx) {
		parent := filepath.Dir(fb.dir)
		if parent != fb.dir {
			fb.dir = parent
			fb.reloadDir()
		}
	}
	if fb.homeBtn.Clicked(gtx) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			fb.dir = home
			fb.reloadDir()
		}
	}
	if fb.goBtn.Clicked(gtx) {
		target := strings.TrimSpace(fb.dirEd.Text())
		if target != "" {
			fb.dir = target
			fb.reloadDir()
		}
	}
	if fb.filterBtn.Clicked(gtx) {
		fb.filterExts = !fb.filterExts
		fb.reloadDir()
	}
	if fb.hiddenBtn.Clicked(gtx) {
		fb.showHidden = !fb.showHidden
		fb.reloadDir()
	}
	for {
		ev, ok := fb.dirEd.Update(gtx)
		if !ok {
			break
		}
		if _, isSub := ev.(widget.SubmitEvent); isSub {
			target := strings.TrimSpace(fb.dirEd.Text())
			if target != "" {
				fb.dir = target
				fb.reloadDir()
			}
		}
	}
	for {
		ev, ok := fb.nameEd.Update(gtx)
		if !ok {
			break
		}
		if _, isSub := ev.(widget.SubmitEvent); isSub {
			fb.confirmSelection()
		}
	}
	if len(fb.rowBtns) != len(fb.entries) {
		fb.rowBtns = make([]widget.Clickable, len(fb.entries))
	}
	for i := range fb.rowBtns {
		if fb.rowBtns[i].Clicked(gtx) {
			ent := fb.entries[i]
			if ent.isDir {
				fb.dir = filepath.Join(fb.dir, ent.name)
				fb.reloadDir()
				break
			}
			if fb.selectedIdx == i {
				fb.nameEd.SetText(ent.name)
				fb.confirmSelection()
				break
			}
			fb.selectedIdx = i
			fb.nameEd.SetText(ent.name)
			fb.errMsg = ""
		}
	}

	if !fb.open {
		return layout.Dimensions{}
	}

	size := gtx.Constraints.Max
	p := a.modalAnim.Progress(gtx)
	backdrop := color.NRGBA{
		R: metro.ModalBackdrop.R,
		G: metro.ModalBackdrop.G,
		B: metro.ModalBackdrop.B,
		A: uint8(float32(metro.ModalBackdrop.A) * p),
	}
	paint.FillShape(gtx.Ops, backdrop, clip.Rect{Max: size}.Op())

	primaryText := "Open"
	if fb.saveMode {
		primaryText = "Save"
	}
	filterLabel := "All"
	if fb.filterExts && len(fb.exts) > 0 {
		filterLabel = strings.Join(fb.exts, " ")
	}

	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		maxW := min(size.X-gtx.Dp(32), gtx.Dp(640))
		maxH := min(size.Y-gtx.Dp(40), gtx.Dp(500))
		if maxW < gtx.Dp(320) {
			maxW = max(200, size.X-gtx.Dp(16))
		}
		if maxH < gtx.Dp(260) {
			maxH = max(200, size.Y-gtx.Dp(16))
		}
		gtx.Constraints.Min.X = maxW
		gtx.Constraints.Max.X = maxW
		gtx.Constraints.Min.Y = maxH
		gtx.Constraints.Max.Y = maxH

		r := gtx.Dp(10)
		return layout.Background{}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				sz := gtx.Constraints.Min
				metro.FillRRect(gtx, sz, r, metro.BgCard)
				metro.StrokeRRect(gtx, sz, r, 1, metro.BorderStrong)
				return layout.Dimensions{Size: sz}
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(18), Top: unit.Dp(16), Bottom: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(10)}.Layout(gtx,
						// Title
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Label(a.theme.Mat, unit.Sp(15.5), fb.title)
							lbl.Font = a.theme.Font(font.Bold)
							lbl.Color = metro.FgPrimary
							return lbl.Layout(gtx)
						}),
						// Navigation toolbar
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(6)}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.HeaderIconButton(gtx, a.theme, &fb.upBtn, metro.IconArrowUp, false, false)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.HeaderIconButton(gtx, a.theme, &fb.homeBtn, metro.IconHome, false, false)
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return metro.TextInput(gtx, a.theme, &fb.dirEd, "/path/to/directory", true)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.Button(gtx, a.theme, &fb.goBtn, "Go", metro.BtnNeutral)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if len(fb.exts) == 0 {
										return layout.Dimensions{}
									}
									st := metro.BtnNeutral
									if fb.filterExts {
										st = metro.BtnAccent
									}
									return metro.Button(gtx, a.theme, &fb.filterBtn, filterLabel, st)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									st := metro.BtnNeutral
									if fb.showHidden {
										st = metro.BtnAccent
									}
									return metro.Button(gtx, a.theme, &fb.hiddenBtn, ".*", st)
								}),
							)
						}),
						// Error banner
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return metro.NoticeBanner(gtx, a.theme, fb.errMsg, metro.ErrorColor, metro.ErrorBg)
						}),
						// Scrollable directory listing
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Background{}.Layout(gtx,
								func(gtx layout.Context) layout.Dimensions {
									sz := gtx.Constraints.Max
									metro.FillRRect(gtx, sz, gtx.Dp(6), metro.BgSurface)
									metro.StrokeRRect(gtx, sz, gtx.Dp(6), 1, metro.CardBorder)
									return layout.Dimensions{Size: sz}
								},
								func(gtx layout.Context) layout.Dimensions {
									if len(fb.entries) == 0 {
										return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											lbl := material.Label(a.theme.Mat, unit.Sp(12), "No matching files in this folder")
											lbl.Color = metro.FgMuted
											return lbl.Layout(gtx)
										})
									}
									return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return material.List(a.theme.Mat, &fb.list).Layout(gtx, len(fb.entries), func(gtx layout.Context, i int) layout.Dimensions {
											ent := fb.entries[i]
											btn := &fb.rowBtns[i]
											selected := i == fb.selectedIdx
											return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												if btn.Hovered() {
													pointer.CursorPointer.Add(gtx.Ops)
												}
												bg := color.NRGBA{}
												fg := metro.FgPrimary
												ic := metro.IconFile
												icCol := metro.FgSecondary
												meta := formatFileSize(ent.size)
												if ent.isDir {
													ic = metro.IconFolder
													icCol = metro.Accent
													meta = ""
												}
												if selected {
													bg = metro.Accent
													fg = metro.FgOnTeal
													icCol = metro.FgOnTeal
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
																layout.Rigid(func(gtx layout.Context) layout.Dimensions {
																	return metro.DrawIcon(gtx, ic, gtx.Dp(16), icCol)
																}),
																layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
																	lbl := material.Label(a.theme.Mat, unit.Sp(12.5), ent.name)
																	lbl.Color = fg
																	lbl.MaxLines = 1
																	return lbl.Layout(gtx)
																}),
																layout.Rigid(func(gtx layout.Context) layout.Dimensions {
																	if meta == "" {
																		return layout.Dimensions{}
																	}
																	lbl := material.Label(a.theme.Mat, unit.Sp(11), meta)
																	if selected {
																		lbl.Color = color.NRGBA{R: 0xE8, G: 0xF2, B: 0xFD, A: 0xFF}
																	} else {
																		lbl.Color = metro.FgMuted
																	}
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
								},
							)
						}),
						// Filename input + action buttons
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(8)}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									hint := "Selected file name or full path…"
									if fb.saveMode {
										hint = "File name to save…"
									}
									return metro.TextInput(gtx, a.theme, &fb.nameEd, hint, true)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.Button(gtx, a.theme, &fb.cancelBtn, "Cancel", metro.BtnNeutral)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return metro.Button(gtx, a.theme, &fb.confirmBtn, primaryText, metro.BtnAccent)
								}),
							)
						}),
					)
				})
			},
		)
	})
}
