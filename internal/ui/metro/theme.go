package metro

import (
	"image"
	"image/color"
	"math"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget/material"
)

// Official elementary OS (Pantheon / Granite) light palette.
var (
	BgHeaderTop  = color.NRGBA{R: 0xF8, G: 0xF8, B: 0xF8, A: 0xFF} // Silver HeaderBar top
	BgHeaderBot  = color.NRGBA{R: 0xE7, G: 0xE7, B: 0xE7, A: 0xFF} // Silver HeaderBar bottom
	BorderHeader = color.NRGBA{R: 0xBD, G: 0xBD, B: 0xBD, A: 0xFF}

	BgSidebar       = color.NRGBA{R: 0xEF, G: 0xEF, B: 0xEF, A: 0xFF} // Granite SourceList
	BgSidebarHover  = color.NRGBA{R: 0xE4, G: 0xE6, B: 0xE8, A: 0xFF}
	BgSidebarActive = color.NRGBA{R: 0xDC, G: 0xE7, B: 0xF5, A: 0xFF}
	FgSidebarActive = color.NRGBA{R: 0x16, G: 0x59, B: 0xB3, A: 0xFF}

	BgList      = color.NRGBA{R: 0xFA, G: 0xFA, B: 0xFA, A: 0xFF} // Master list
	BgListHover = color.NRGBA{R: 0xEF, G: 0xF1, B: 0xF3, A: 0xFF}

	BgCanvas     = color.NRGBA{R: 0xF4, G: 0xF5, B: 0xF7, A: 0xFF} // Airy Granite workspace
	BgCard       = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF} // Elevated white card
	BgSurface    = color.NRGBA{R: 0xF7, G: 0xF8, B: 0xFA, A: 0xFF} // Code / recessed panel
	BgSurfaceAlt = color.NRGBA{R: 0xEC, G: 0xEE, B: 0xF1, A: 0xFF}
	BgHover      = color.NRGBA{R: 0xEB, G: 0xED, B: 0xF0, A: 0xFF}

	// Official elementary OS Blueberry accent
	Accent      = color.NRGBA{R: 0x36, G: 0x89, B: 0xE6, A: 0xFF} // Blueberry
	AccentTop   = color.NRGBA{R: 0x4A, G: 0x98, B: 0xEE, A: 0xFF}
	AccentHover = color.NRGBA{R: 0x27, G: 0x76, B: 0xD4, A: 0xFF}
	AccentLight = color.NRGBA{R: 0xE6, G: 0xF1, B: 0xFC, A: 0xFF}
	Teal        = Accent // compatibility alias
	TealHover   = AccentHover
	TealLight   = AccentLight

	BgAppBar     = BgHeaderBot
	Divider      = color.NRGBA{R: 0xDF, G: 0xDF, B: 0xE2, A: 0xFF}
	CardBorder   = color.NRGBA{R: 0xDC, G: 0xDF, B: 0xE4, A: 0xFF}
	CardShadow   = color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x0C}
	BorderStrong = color.NRGBA{R: 0xC5, G: 0xC7, B: 0xCC, A: 0xFF}
	InputBorder  = color.NRGBA{R: 0xC6, G: 0xC9, B: 0xCF, A: 0xFF}

	FgPrimary   = color.NRGBA{R: 0x24, G: 0x26, B: 0x29, A: 0xFF}
	FgSecondary = color.NRGBA{R: 0x5E, G: 0x62, B: 0x69, A: 0xFF}
	FgMuted     = color.NRGBA{R: 0x87, G: 0x8C, B: 0x94, A: 0xFF}
	FgOnTeal    = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}

	// Official elementary OS semantic colors: Lime, Banana, Strawberry, Blueberry
	Success       = color.NRGBA{R: 0x2E, G: 0x8B, B: 0x22, A: 0xFF}
	SuccessBg     = color.NRGBA{R: 0xE9, G: 0xF6, B: 0xE5, A: 0xFF}
	Warning       = color.NRGBA{R: 0xC9, G: 0x7A, B: 0x0C, A: 0xFF}
	WarningBg     = color.NRGBA{R: 0xFD, G: 0xF3, B: 0xDD, A: 0xFF}
	ErrorColor    = color.NRGBA{R: 0xC6, G: 0x26, B: 0x2E, A: 0xFF}
	ErrorTop      = color.NRGBA{R: 0xD9, G: 0x3B, B: 0x43, A: 0xFF}
	ErrorBg       = color.NRGBA{R: 0xFC, G: 0xE8, B: 0xE9, A: 0xFF}
	InfoColor     = Accent
	InfoBg        = AccentLight
	ModalBackdrop = color.NRGBA{R: 0x10, G: 0x14, B: 0x1A, A: 0x55}
)

// Theme wraps Gio's material.Theme with elementary OS defaults and Inter typography.
type Theme struct {
	Mat           *material.Theme
	Sans          font.Typeface
	Mono          font.Typeface
	hasMetroLight bool
}

// NewTheme constructs an elementary OS light theme backed by the given font shaper.
func NewTheme(shaper *text.Shaper, hasLight bool) *Theme {
	mat := material.NewTheme()
	mat.Shaper = shaper
	mat.Face = "ElementaryUI"
	mat.Palette = material.Palette{
		Bg:         BgCanvas,
		Fg:         FgPrimary,
		ContrastBg: Accent,
		ContrastFg: FgOnTeal,
	}
	return &Theme{
		Mat:           mat,
		Sans:          "ElementaryUI",
		Mono:          "ElementaryMono",
		hasMetroLight: hasLight,
	}
}

// Font returns the primary Inter UI font with the specified weight.
func (t *Theme) Font(weight font.Weight) font.Font {
	return font.Font{Typeface: t.Sans, Weight: weight}
}

// MonoFont returns the Adwaita Mono monospace font for JSON and URLs.
func (t *Theme) MonoFont() font.Font {
	return font.Font{Typeface: t.Mono, Weight: font.Normal}
}

// StatusColors returns high-contrast elementary OS foreground & background colors for health/severity.
func StatusColors(text string) (fg, bg color.NRGBA) {
	low := strings.ToLower(strings.TrimSpace(text))
	switch {
	case strings.Contains(low, "critical"), strings.Contains(low, "fatal"), strings.Contains(low, "error"), strings.Contains(low, "fail"), strings.Contains(low, "offline"):
		return ErrorColor, ErrorBg
	case strings.Contains(low, "warning"), strings.Contains(low, "warn"), strings.Contains(low, "degrad"):
		return Warning, WarningBg
	case low == "ok" || low == "good" || low == "on" || low == "enabled" || low == "connected" || strings.Contains(low, "ok"):
		return Success, SuccessBg
	default:
		return InfoColor, InfoBg
	}
}

// FillRect fills a crisp rectangle with a solid color.
func FillRect(gtx layout.Context, size image.Point, col color.NRGBA) {
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	paint.FillShape(gtx.Ops, col, clip.Rect{Max: size}.Op())
}

// StrokeRect draws a crisp rectangular border.
func StrokeRect(gtx layout.Context, size image.Point, width float32, col color.NRGBA) {
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	paint.FillShape(gtx.Ops, col, clip.Stroke{
		Path:  clip.Rect{Max: size}.Path(),
		Width: width,
	}.Op())
}

// FillRRect fills a rounded rectangle with radiusPx corner radius.
func FillRRect(gtx layout.Context, size image.Point, radiusPx int, col color.NRGBA) {
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	paint.FillShape(gtx.Ops, col, clip.UniformRRect(image.Rectangle{Max: size}, radiusPx).Op(gtx.Ops))
}

// StrokeRRect strokes a rounded rectangle border.
func StrokeRRect(gtx layout.Context, size image.Point, radiusPx int, width float32, col color.NRGBA) {
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	paint.FillShape(gtx.Ops, col, clip.Stroke{
		Path:  clip.UniformRRect(image.Rectangle{Max: size}, radiusPx).Path(gtx.Ops),
		Width: width,
	}.Op())
}

// FillVerticalGradientRRect fills a rounded rectangle with a subtle elementary OS top-to-bottom gradient.
func FillVerticalGradientRRect(gtx layout.Context, size image.Point, radiusPx int, topCol, botCol color.NRGBA) {
	if size.X <= 0 || size.Y <= 0 {
		return
	}
	defer clip.UniformRRect(image.Rectangle{Max: size}, radiusPx).Push(gtx.Ops).Pop()
	paint.LinearGradientOp{
		Stop1:  f32.Pt(0, 0),
		Color1: topCol,
		Stop2:  f32.Pt(0, float32(size.Y)),
		Color2: botCol,
	}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
}

// DrawCircleStroke draws a clean anti-aliased circle outline centered inside size.
func DrawCircleStroke(gtx layout.Context, size int, strokeWidth float32, col color.NRGBA) {
	r := float32(size)/2 - strokeWidth
	if r <= 0 {
		return
	}
	cx := float32(size) / 2
	cy := float32(size) / 2
	var p clip.Path
	p.Begin(gtx.Ops)
	const segs = 40
	for i := 0; i <= segs; i++ {
		ang := float64(i) * 2 * math.Pi / segs
		pt := f32.Pt(cx+r*float32(math.Cos(ang)), cy+r*float32(math.Sin(ang)))
		if i == 0 {
			p.MoveTo(pt)
		} else {
			p.LineTo(pt)
		}
	}
	p.Close()
	paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: strokeWidth}.Op())
}

// DrawCircleFill draws a solid circle centered inside size.
func DrawCircleFill(gtx layout.Context, size int, col color.NRGBA) {
	paint.FillShape(gtx.Ops, col, clip.Ellipse{Max: image.Pt(size, size)}.Op(gtx.Ops))
}
