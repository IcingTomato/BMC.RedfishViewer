package metro

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// StatusSquare draws a sharp/tiny rounded indicator dot.
func StatusSquare(gtx layout.Context, col color.NRGBA, dp int) layout.Dimensions {
	px := gtx.Dp(unit.Dp(dp))
	DrawCircleFill(gtx, px, col)
	return layout.Dimensions{Size: image.Pt(px, px)}
}

// Hairline draws a 1px horizontal divider spanning available width.
func Hairline(gtx layout.Context) layout.Dimensions {
	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Constraints.Min.X
	}
	h := max(1, gtx.Dp(1))
	FillRect(gtx, image.Pt(w, h), Divider)
	return layout.Dimensions{Size: image.Pt(w, h)}
}

// VHairline draws a 1px vertical divider spanning available height.
func VHairline(gtx layout.Context) layout.Dimensions {
	w := max(1, gtx.Dp(1))
	h := gtx.Constraints.Max.Y
	FillRect(gtx, image.Pt(w, h), Divider)
	return layout.Dimensions{Size: image.Pt(w, h)}
}

// HeaderBar renders the signature elementary OS silver HeaderBar (50dp tall)
// with subtle vertical gradient, 1px white top highlight, 1px bottom border,
// and an optional 2dp Blueberry progress bar along the bottom edge.
func HeaderBar(gtx layout.Context, left, right layout.Widget, busy bool) layout.Dimensions {
	barH := gtx.Dp(50)
	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Constraints.Min.X
	}
	size := image.Pt(w, barH)

	// Silver gradient background
	FillVerticalGradientRRect(gtx, size, 0, BgHeaderTop, BgHeaderBot)
	// Crisp 1px top inner highlight
	FillRect(gtx, image.Pt(w, 1), color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xE6})
	// Bottom border
	st := op.Offset(image.Pt(0, barH-1)).Push(gtx.Ops)
	FillRect(gtx, image.Pt(w, 1), BorderHeader)
	st.Pop()

	// Inner row: allow natural child height (Min.Y = 0) and vertically center inside barH.
	cgtx := gtx
	cgtx.Constraints.Min = image.Pt(w, 0)
	cgtx.Constraints.Max = size
	m := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(16), Right: unit.Dp(14)}.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if left == nil {
					return layout.Dimensions{}
				}
				return left(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if right == nil {
					return layout.Dimensions{}
				}
				return right(gtx)
			}),
		)
	})
	call := m.Stop()
	offY := max(0, (barH-dims.Size.Y)/2)
	rowSt := op.Offset(image.Pt(0, offY)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	rowSt.Pop()

	if busy {
		pst := op.Offset(image.Pt(0, barH-max(2, gtx.Dp(2)))).Push(gtx.Ops)
		pgtx := gtx
		pgtx.Constraints.Max.X = w
		HeaderProgressBar(pgtx, true, Accent)
		pst.Pop()
	}
	return layout.Dimensions{Size: size}
}

// HeaderIconButton renders a crisp flat symbolic icon button inside the elementary HeaderBar.
func HeaderIconButton(gtx layout.Context, th *Theme, btn *widget.Clickable, icon IconKind, active, danger bool) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	icCol := FgSecondary
	bg := color.NRGBA{}
	border := color.NRGBA{}
	if danger {
		icCol = ErrorColor
	}
	if active {
		icCol = Accent
		bg = color.NRGBA{R: 0x36, G: 0x89, B: 0xE6, A: 0x20}
		border = color.NRGBA{R: 0x36, G: 0x89, B: 0xE6, A: 0x55}
	}
	if !gtx.Enabled() {
		icCol = color.NRGBA{R: 0x9E, G: 0xA2, B: 0xA8, A: 0xFF}
	} else if btn.Hovered() && !active {
		bg = color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x0D}
		icCol = FgPrimary
		if danger {
			icCol = ErrorColor
			bg = ErrorBg
		}
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if btn.Hovered() && gtx.Enabled() {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		return WithPressScale(gtx, btn.Pressed() && gtx.Enabled(), 0.92, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Dp(32)
			r := gtx.Dp(6)
			if bg.A > 0 {
				FillRRect(gtx, image.Pt(sz, sz), r, bg)
			}
			if border.A > 0 {
				StrokeRRect(gtx, image.Pt(sz, sz), r, 1, border)
			}
			icPx := gtx.Dp(18)
			off := (sz - icPx) / 2
			st := op.Offset(image.Pt(off, off)).Push(gtx.Ops)
			DrawIcon(gtx, icon, icPx, icCol)
			st.Pop()
			return layout.Dimensions{Size: image.Pt(sz, sz)}
		})
	})
}

// HeaderPillButton renders a compact rounded HeaderBar button with symbolic icon + label.
func HeaderPillButton(gtx layout.Context, th *Theme, btn *widget.Clickable, icon IconKind, label string, style ButtonStyle) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	topCol := color.NRGBA{R: 0xFD, G: 0xFD, B: 0xFD, A: 0xFF}
	botCol := color.NRGBA{R: 0xEC, G: 0xED, B: 0xEF, A: 0xFF}
	border := BorderStrong
	fg := FgPrimary
	switch style {
	case BtnAccent:
		topCol = AccentTop
		botCol = Accent
		border = AccentHover
		fg = FgOnTeal
	case BtnDanger:
		topCol = ErrorTop
		botCol = ErrorColor
		border = color.NRGBA{R: 0xA8, G: 0x1D, B: 0x24, A: 0xFF}
		fg = FgOnTeal
	}
	if !gtx.Enabled() {
		topCol = BgSurface
		botCol = BgSurface
		border = Divider
		fg = FgMuted
	} else if btn.Hovered() {
		if style == BtnNeutral {
			topCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
			botCol = color.NRGBA{R: 0xE2, G: 0xE4, B: 0xE7, A: 0xFF}
		} else if style == BtnAccent {
			topCol = Accent
			botCol = AccentHover
		}
	}
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if btn.Hovered() && gtx.Enabled() {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		return WithPressScale(gtx, btn.Pressed() && gtx.Enabled(), 0.96, func(gtx layout.Context) layout.Dimensions {
			r := gtx.Dp(6)
			return layout.Background{}.Layout(gtx,
				func(gtx layout.Context) layout.Dimensions {
					FillVerticalGradientRRect(gtx, gtx.Constraints.Min, r, topCol, botCol)
					StrokeRRect(gtx, gtx.Constraints.Min, r, 1, border)
					return layout.Dimensions{Size: gtx.Constraints.Min}
				},
				func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(11), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(5)}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return DrawIcon(gtx, icon, gtx.Dp(15), fg)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(th.Mat, unit.Sp(12), label)
								lbl.Font = th.Font(font.Medium)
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
}

// Card wraps content in an authentic elementary OS Granite rounded white card with subtle shadow.
func Card(gtx layout.Context, content layout.Widget) layout.Dimensions {
	r := gtx.Dp(8)
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Min
			// Soft 1px drop shadow offset downward
			shSt := op.Offset(image.Pt(0, 1)).Push(gtx.Ops)
			FillRRect(gtx, sz, r, CardShadow)
			shSt.Pop()
			FillRRect(gtx, sz, r, BgCard)
			StrokeRRect(gtx, sz, r, 1, CardBorder)
			return layout.Dimensions{Size: sz}
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(18), Top: unit.Dp(16), Bottom: unit.Dp(16)}.Layout(gtx, content)
		},
	)
}

// AppBarButton kept as an alias redirecting to HeaderPillButton for clean compatibility.
func AppBarButton(gtx layout.Context, th *Theme, btn *widget.Clickable, icon IconKind, label string, active bool) layout.Dimensions {
	st := BtnNeutral
	if active {
		st = BtnAccent
	}
	return HeaderPillButton(gtx, th, btn, icon, label, st)
}

// TopCircleButton renders a clean elementary rounded HeaderIconButton.
func TopCircleButton(gtx layout.Context, th *Theme, btn *widget.Clickable, icon IconKind, danger bool) layout.Dimensions {
	return HeaderIconButton(gtx, th, btn, icon, false, danger)
}

// DetailHeadline renders a crisp elementary OS 22sp SemiBold title.
func DetailHeadline(gtx layout.Context, th *Theme, text string) layout.Dimensions {
	lbl := material.Label(th.Mat, unit.Sp(22), text)
	lbl.Font = th.Font(font.SemiBold)
	lbl.Color = FgPrimary
	return lbl.Layout(gtx)
}

// PageHeader renders a clean elementary OS section header with optional pill badge.
func PageHeader(gtx layout.Context, th *Theme, backBtn *widget.Clickable, title, subtitle, badgeText string, badgeColor color.NRGBA) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if backBtn == nil {
				return layout.Dimensions{}
			}
			return layout.Inset{Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return HeaderIconButton(gtx, th, backBtn, IconBack, false, false)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DetailHeadline(gtx, th, title)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if subtitle == "" {
						return layout.Dimensions{}
					}
					lbl := material.Label(th.Mat, unit.Sp(12), subtitle)
					lbl.Color = FgSecondary
					lbl.MaxLines = 2
					return layout.Inset{Top: unit.Dp(2)}.Layout(gtx, lbl.Layout)
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if badgeText == "" {
				return layout.Dimensions{}
			}
			fg, bg := StatusColors(badgeText)
			if badgeColor.A != 0 {
				fg = badgeColor
				if badgeColor == FgMuted {
					bg = BgSurfaceAlt
				}
			}
			return Badge(gtx, th, badgeText, fg, bg)
		}),
	)
}

// Badge draws a compact elementary OS rounded pill badge.
func Badge(gtx layout.Context, th *Theme, text string, fg, bg color.NRGBA) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	r := gtx.Dp(10)
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			FillRRect(gtx, gtx.Constraints.Min, r, bg)
			StrokeRRect(gtx, gtx.Constraints.Min, r, 1, color.NRGBA{R: fg.R, G: fg.G, B: fg.B, A: 0x55})
			return layout.Dimensions{Size: gtx.Constraints.Min}
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(9), Right: unit.Dp(9), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Label(th.Mat, unit.Sp(11), text)
				lbl.Font = th.Font(font.SemiBold)
				lbl.Color = fg
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			})
		},
	)
}

// ButtonStyle specifies the visual variant of an elementary OS rounded button.
type ButtonStyle int

const (
	BtnNeutral ButtonStyle = iota
	BtnAccent
	BtnDanger
)

// Button renders an authentic 6dp rounded elementary OS button with subtle vertical gradient.
func Button(gtx layout.Context, th *Theme, btn *widget.Clickable, label string, style ButtonStyle) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	topCol := color.NRGBA{R: 0xFC, G: 0xFC, B: 0xFC, A: 0xFF}
	botCol := color.NRGBA{R: 0xED, G: 0xEE, B: 0xF0, A: 0xFF}
	border := BorderStrong
	fg := FgPrimary
	switch style {
	case BtnAccent:
		topCol = AccentTop
		botCol = Accent
		border = AccentHover
		fg = FgOnTeal
	case BtnDanger:
		topCol = ErrorTop
		botCol = ErrorColor
		border = color.NRGBA{R: 0xA8, G: 0x1D, B: 0x24, A: 0xFF}
		fg = FgOnTeal
	}
	if !gtx.Enabled() {
		topCol = BgSurface
		botCol = BgSurface
		border = Divider
		fg = FgMuted
	} else if btn.Hovered() {
		switch style {
		case BtnNeutral:
			topCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
			botCol = color.NRGBA{R: 0xE2, G: 0xE4, B: 0xE7, A: 0xFF}
		case BtnAccent:
			topCol = Accent
			botCol = AccentHover
		case BtnDanger:
			topCol = ErrorColor
			botCol = color.NRGBA{R: 0xA8, G: 0x1D, B: 0x24, A: 0xFF}
		}
	}

	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if btn.Hovered() && gtx.Enabled() {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		return WithPressScale(gtx, btn.Pressed() && gtx.Enabled(), 0.96, func(gtx layout.Context) layout.Dimensions {
			r := gtx.Dp(6)
			return layout.Background{}.Layout(gtx,
				func(gtx layout.Context) layout.Dimensions {
					FillVerticalGradientRRect(gtx, gtx.Constraints.Min, r, topCol, botCol)
					StrokeRRect(gtx, gtx.Constraints.Min, r, 1, border)
					return layout.Dimensions{Size: gtx.Constraints.Min}
				},
				func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(13), Right: unit.Dp(13), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Label(th.Mat, unit.Sp(12.5), label)
						lbl.Font = th.Font(font.Medium)
						lbl.Color = fg
						lbl.MaxLines = 1
						lbl.Alignment = text.Middle
						return lbl.Layout(gtx)
					})
				},
			)
		})
	})
}

// DropdownButton renders an elementary OS 6dp rounded button with a crisp Material IconExpandMore arrow.
func DropdownButton(gtx layout.Context, th *Theme, btn *widget.Clickable, label string, open bool) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	topCol := color.NRGBA{R: 0xFC, G: 0xFC, B: 0xFC, A: 0xFF}
	botCol := color.NRGBA{R: 0xED, G: 0xEE, B: 0xF0, A: 0xFF}
	border := BorderStrong
	fg := FgPrimary
	if open {
		topCol = AccentTop
		botCol = Accent
		border = AccentHover
		fg = FgOnTeal
	}
	if !gtx.Enabled() {
		topCol = BgSurface
		botCol = BgSurface
		border = Divider
		fg = FgMuted
	} else if btn.Hovered() {
		if open {
			topCol = Accent
			botCol = AccentHover
		} else {
			topCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
			botCol = color.NRGBA{R: 0xE2, G: 0xE4, B: 0xE7, A: 0xFF}
		}
	}

	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if btn.Hovered() && gtx.Enabled() {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		return WithPressScale(gtx, btn.Pressed() && gtx.Enabled(), 0.96, func(gtx layout.Context) layout.Dimensions {
			r := gtx.Dp(6)
			return layout.Background{}.Layout(gtx,
				func(gtx layout.Context) layout.Dimensions {
					FillVerticalGradientRRect(gtx, gtx.Constraints.Min, r, topCol, botCol)
					StrokeRRect(gtx, gtx.Constraints.Min, r, 1, border)
					return layout.Dimensions{Size: gtx.Constraints.Min}
				},
				func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(4)}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								lbl := material.Label(th.Mat, unit.Sp(12.5), label)
								lbl.Font = th.Font(font.Medium)
								lbl.Color = fg
								lbl.MaxLines = 1
								return lbl.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return DrawIcon(gtx, IconExpandMore, gtx.Dp(16), fg)
							}),
						)
					})
				},
			)
		})
	})
}

// TextInput renders a crisp 6dp rounded elementary OS input with Blueberry focus ring.
func TextInput(gtx layout.Context, th *Theme, ed *widget.Editor, hint string, _ bool) layout.Dimensions {
	r := gtx.Dp(6)
	border := InputBorder
	borderW := float32(1)
	if gtx.Focused(ed) {
		border = Accent
		borderW = 1.5
	}
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			FillRRect(gtx, gtx.Constraints.Min, r, BgCard)
			StrokeRRect(gtx, gtx.Constraints.Min, r, borderW, border)
			return layout.Dimensions{Size: gtx.Constraints.Min}
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				e := material.Editor(th.Mat, ed, hint)
				e.Color = FgPrimary
				e.HintColor = color.NRGBA{R: 0x8F, G: 0x94, B: 0x9C, A: 0xFF}
				e.TextSize = unit.Sp(12.5)
				e.SelectionColor = AccentLight
				return e.Layout(gtx)
			})
		},
	)
}

// MonoBox renders a 6dp rounded recessed #F7F8FA read-only monospace JSON viewer.
func MonoBox(gtx layout.Context, th *Theme, ed *widget.Editor, hint string) layout.Dimensions {
	r := gtx.Dp(6)
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			FillRRect(gtx, gtx.Constraints.Min, r, BgSurface)
			StrokeRRect(gtx, gtx.Constraints.Min, r, 1, CardBorder)
			return layout.Dimensions{Size: gtx.Constraints.Min}
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(10), Bottom: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				e := material.Editor(th.Mat, ed, hint)
				e.Font = th.MonoFont()
				e.Color = FgPrimary
				e.HintColor = FgMuted
				e.TextSize = unit.Sp(12)
				e.SelectionColor = AccentLight
				return e.Layout(gtx)
			})
		},
	)
}

// Toggle renders an authentic elementary OS pill-shaped Gtk.Switch with circular white thumb.
func Toggle(gtx layout.Context, th *Theme, b *widget.Bool, label string) layout.Dimensions {
	return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if b.Hovered() {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				tw := gtx.Dp(38)
				thPx := gtx.Dp(20)
				r := thPx / 2
				trackCol := color.NRGBA{R: 0xC4, G: 0xC8, B: 0xCE, A: 0xFF}
				if b.Value {
					trackCol = Accent
				}
				FillRRect(gtx, image.Pt(tw, thPx), r, trackCol)
				knobSz := gtx.Dp(16)
				kx := gtx.Dp(2)
				if b.Value {
					kx = tw - knobSz - gtx.Dp(2)
				}
				st := op.Offset(image.Pt(kx, gtx.Dp(2))).Push(gtx.Ops)
				DrawCircleFill(gtx, knobSz, BgCard)
				st.Pop()
				return layout.Dimensions{Size: image.Pt(tw, thPx)}
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(9)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Label(th.Mat, unit.Sp(12.5), label)
				lbl.Color = FgPrimary
				return lbl.Layout(gtx)
			}),
		)
	})
}

// Checkbox renders a crisp 16dp 4dp-rounded elementary OS checkbox with optional label.
func Checkbox(gtx layout.Context, th *Theme, b *widget.Bool, label string) layout.Dimensions {
	gtx.Constraints.Min = image.Point{}
	return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if b.Hovered() {
			pointer.CursorPointer.Add(gtx.Ops)
		}
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				sz := gtx.Dp(16)
				r := gtx.Dp(4)
				if b.Value {
					FillRRect(gtx, image.Pt(sz, sz), r, Accent)
					StrokeRRect(gtx, image.Pt(sz, sz), r, 1, AccentHover)
					icPx := gtx.Dp(12)
					off := (sz - icPx) / 2
					st := op.Offset(image.Pt(off, off)).Push(gtx.Ops)
					DrawIcon(gtx, IconCheckMark, icPx, FgOnTeal)
					st.Pop()
				} else {
					bg := BgCard
					if b.Hovered() {
						bg = BgSurface
					}
					FillRRect(gtx, image.Pt(sz, sz), r, bg)
					StrokeRRect(gtx, image.Pt(sz, sz), r, 1, BorderStrong)
				}
				return layout.Dimensions{Size: image.Pt(sz, sz)}
			}),
		}
		if label != "" {
			children = append(children,
				layout.Rigid(layout.Spacer{Width: unit.Dp(7)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Label(th.Mat, unit.Sp(12), label)
					lbl.Color = FgPrimary
					return lbl.Layout(gtx)
				}),
			)
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
	})
}

// NoticeBanner renders a 6dp rounded tinted Granite inline banner with subtle left accent.
func NoticeBanner(gtx layout.Context, th *Theme, msg string, accentCol, bgCol color.NRGBA) layout.Dimensions {
	if msg == "" {
		return layout.Dimensions{}
	}
	r := gtx.Dp(6)
	return layout.Background{}.Layout(gtx,
		func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Min
			FillRRect(gtx, sz, r, bgCol)
			StrokeRRect(gtx, sz, r, 1, color.NRGBA{R: accentCol.R, G: accentCol.G, B: accentCol.B, A: 0x45})
			return layout.Dimensions{Size: sz}
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Label(th.Mat, unit.Sp(12), msg)
				lbl.Color = FgPrimary
				return lbl.Layout(gtx)
			})
		},
	)
}

// FieldLabel renders a small crisp label above form fields.
func FieldLabel(gtx layout.Context, th *Theme, text string) layout.Dimensions {
	lbl := material.Label(th.Mat, unit.Sp(11.5), text)
	lbl.Font = th.Font(font.Medium)
	lbl.Color = FgSecondary
	return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, lbl.Layout)
}

// ConfirmModal renders a centered 10dp rounded elementary OS Granite dialog card.
func ConfirmModal(gtx layout.Context, th *Theme, anim *Transition, title, message, target, primaryText string, danger bool, cancelBtn, confirmBtn *widget.Clickable) layout.Dimensions {
	size := gtx.Constraints.Max
	p := anim.Progress(gtx)
	backdrop := color.NRGBA{R: ModalBackdrop.R, G: ModalBackdrop.G, B: ModalBackdrop.B, A: uint8(float32(ModalBackdrop.A) * p)}
	paint.FillShape(gtx.Ops, backdrop, clip.Rect{Max: size}.Op())
	ic := IconInfo
	icCol := Accent
	btnStyle := BtnAccent
	if danger {
		ic = IconWarning
		icCol = ErrorColor
		btnStyle = BtnDanger
	}
	dy := int(float32(gtx.Dp(18)) * (1 - p))
	defer op.Offset(image.Pt(0, dy)).Push(gtx.Ops).Pop()
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(size.X-gtx.Dp(40), gtx.Dp(480))
		gtx.Constraints.Min.X = min(gtx.Constraints.Max.X, gtx.Dp(400))
		r := gtx.Dp(10)
		return layout.Background{}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				sz := gtx.Constraints.Min
				sh := op.Offset(image.Pt(0, 6)).Push(gtx.Ops)
				FillRRect(gtx, sz, r, color.NRGBA{R: 0, G: 0, B: 0, A: 0x22})
				sh.Pop()
				FillRRect(gtx, sz, r, BgCard)
				StrokeRRect(gtx, sz, r, 1, BorderStrong)
				return layout.Dimensions{Size: sz}
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(22), Right: unit.Dp(22), Top: unit.Dp(20), Bottom: unit.Dp(18)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start, Gap: gtx.Dp(14)}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return DrawIcon(gtx, ic, gtx.Dp(32), icCol)
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Vertical, Gap: gtx.Dp(6)}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											lbl := material.Label(th.Mat, unit.Sp(15.5), title)
											lbl.Font = th.Font(font.Bold)
											lbl.Color = FgPrimary
											return lbl.Layout(gtx)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											lbl := material.Label(th.Mat, unit.Sp(12.5), message)
											lbl.Color = FgSecondary
											return lbl.Layout(gtx)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											if target == "" {
												return layout.Dimensions{}
											}
											return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return layout.Background{}.Layout(gtx,
													func(gtx layout.Context) layout.Dimensions {
														FillRRect(gtx, gtx.Constraints.Min, gtx.Dp(5), BgSurface)
														StrokeRRect(gtx, gtx.Constraints.Min, gtx.Dp(5), 1, CardBorder)
														return layout.Dimensions{Size: gtx.Constraints.Min}
													},
													func(gtx layout.Context) layout.Dimensions {
														return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
															lbl := material.Label(th.Mat, unit.Sp(11), target)
															lbl.Font = th.MonoFont()
															lbl.Color = icCol
															return lbl.Layout(gtx)
														})
													},
												)
											})
										}),
									)
								}),
							)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(18)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceStart}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return Button(gtx, th, cancelBtn, "Cancel", BtnNeutral)
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return Button(gtx, th, confirmBtn, primaryText, btnStyle)
								}),
							)
						}),
					)
				})
			},
		)
	})
}

// PathModal renders a centered 10dp rounded elementary OS file-path dialog.
func PathModal(gtx layout.Context, th *Theme, anim *Transition, title, hint string, ed *widget.Editor, cancelBtn, okBtn *widget.Clickable) layout.Dimensions {
	size := gtx.Constraints.Max
	p := anim.Progress(gtx)
	backdrop := color.NRGBA{R: ModalBackdrop.R, G: ModalBackdrop.G, B: ModalBackdrop.B, A: uint8(float32(ModalBackdrop.A) * p)}
	paint.FillShape(gtx.Ops, backdrop, clip.Rect{Max: size}.Op())
	dy := int(float32(gtx.Dp(18)) * (1 - p))
	defer op.Offset(image.Pt(0, dy)).Push(gtx.Ops).Pop()
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(size.X-gtx.Dp(40), gtx.Dp(480))
		gtx.Constraints.Min.X = min(gtx.Constraints.Max.X, gtx.Dp(400))
		r := gtx.Dp(10)
		return layout.Background{}.Layout(gtx,
			func(gtx layout.Context) layout.Dimensions {
				sz := gtx.Constraints.Min
				sh := op.Offset(image.Pt(0, 6)).Push(gtx.Ops)
				FillRRect(gtx, sz, r, color.NRGBA{R: 0, G: 0, B: 0, A: 0x22})
				sh.Pop()
				FillRRect(gtx, sz, r, BgCard)
				StrokeRRect(gtx, sz, r, 1, BorderStrong)
				return layout.Dimensions{Size: sz}
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(22), Right: unit.Dp(22), Top: unit.Dp(20), Bottom: unit.Dp(18)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lbl := material.Label(th.Mat, unit.Sp(15.5), title)
							lbl.Font = th.Font(font.Bold)
							lbl.Color = FgPrimary
							return lbl.Layout(gtx)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return TextInput(gtx, th, ed, hint, true)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(16)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceStart}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return Button(gtx, th, cancelBtn, "Cancel", BtnNeutral)
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return Button(gtx, th, okBtn, "Confirm", BtnAccent)
								}),
							)
						}),
					)
				})
			},
		)
	})
}
