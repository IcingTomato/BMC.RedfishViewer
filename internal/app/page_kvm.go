package app

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/kvm"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/ui/metro"
)

func (a *App) layoutKvmPage(gtx layout.Context) layout.Dimensions {
	a.mu.Lock()
	client := a.kvmClient
	status := a.kvmStatus
	host := a.kvmHost
	a.mu.Unlock()

	var frame *image.RGBA
	var fw, fh int
	var seq uint64
	if client != nil {
		frame, fw, fh, seq = client.LatestFrame()
	}
	badge := "Disconnected"
	badgeCol := metro.FgMuted
	if host != "" {
		badge = host
		if fw > 0 && fh > 0 {
			badge = fmt.Sprintf("%s · %d×%d", host, fw, fh)
			badgeCol = metro.Success
		} else {
			badgeCol = metro.Warning
		}
	}

	return layout.Inset{Left: unit.Dp(20), Right: unit.Dp(20), Top: unit.Dp(16), Bottom: unit.Dp(16)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return metro.PageHeader(gtx, a.theme, nil, "Native KVM",
					"In-process pure-Go ASPEED IVTP decoder & USB HID control (Linux / Windows / macOS).",
					badge, badgeCol)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Label(a.theme.Mat, unit.Sp(12), status)
				lbl.Color = metro.FgSecondary
				return lbl.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return a.layoutKvmViewport(gtx, client, frame, fw, fh, seq)
			}),
		)
	})
}

func (a *App) layoutKvmViewport(gtx layout.Context, client interface {
	SendKey(kvm.KeyName, bool)
	ReleaseAllKeys()
	SendMouse(byte, uint16, uint16, int8)
}, frame *image.RGBA, fw, fh int, seq uint64) layout.Dimensions {
	area := gtx.Constraints.Max
	if area.X <= 0 || area.Y <= 0 {
		return layout.Dimensions{}
	}

	// Register event tag covering the full KVM viewport.
	defer clip.Rect{Max: area}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &a.kvmFocusTag)

	// Pure black viewport background with hairline Metro frame.
	metro.FillRect(gtx, area, color.NRGBA{R: 0x05, G: 0x05, B: 0x07, A: 0xFF})
	focusBorder := metro.Divider
	if a.kvmFocused {
		focusBorder = metro.Accent
	}

	// Compute uniform aspect-fit destination rectangle.
	var dstX, dstY, dstW, dstH float32
	if frame != nil && fw > 0 && fh > 0 {
		scale := math.Min(float64(area.X)/float64(fw), float64(area.Y)/float64(fh))
		dstW = float32(float64(fw) * scale)
		dstH = float32(float64(fh) * scale)
		dstX = (float32(area.X) - dstW) / 2
		dstY = (float32(area.Y) - dstH) / 2

		if seq != a.kvmImageSeq {
			a.kvmImageOp = paint.NewImageOp(frame)
			a.kvmImageOp.Filter = paint.FilterLinear
			a.kvmImageSeq = seq
		}

		st := op.Offset(image.Pt(int(dstX), int(dstY))).Push(gtx.Ops)
		aff := f32.Affine2D{}.Scale(f32.Pt(0, 0), f32.Pt(dstW/float32(fw), dstH/float32(fh)))
		op.Affine(aff).Add(gtx.Ops)
		a.kvmImageOp.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
	} else {
		layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Label(a.theme.Mat, unit.Sp(14), "Waiting for native video frames…")
			lbl.Color = metro.FgMuted
			return lbl.Layout(gtx)
		})
	}

	metro.StrokeRect(gtx, area, 1.5, focusBorder)

	// Process pointer events (click-to-focus, normalized absolute coords, fractional scroll accumulator).
	sendMouse := func(pos f32.Point, wheel int8, force bool) {
		if client == nil || dstW <= 0 || dstH <= 0 {
			return
		}
		if !force && time.Since(a.kvmLastMouse) < 33*time.Millisecond {
			return
		}
		nx := (pos.X - dstX) / dstW
		ny := (pos.Y - dstY) / dstH
		if nx < 0 {
			nx = 0
		} else if nx > 1 {
			nx = 1
		}
		if ny < 0 {
			ny = 0
		} else if ny > 1 {
			ny = 1
		}
		a.kvmMouseX = uint16(math.Round(float64(nx) * 32767))
		a.kvmMouseY = uint16(math.Round(float64(ny) * 32767))
		a.kvmHasMouse = true
		a.kvmLastMouse = time.Now()
		client.SendMouse(a.kvmMouseButtons, a.kvmMouseX, a.kvmMouseY, wheel)
	}

	for {
		ev, ok := gtx.Event(pointer.Filter{
			Target:  &a.kvmFocusTag,
			Kinds:   pointer.Press | pointer.Release | pointer.Move | pointer.Drag | pointer.Scroll | pointer.Cancel,
			ScrollY: pointer.ScrollRange{Min: -1000, Max: 1000},
		})
		if !ok {
			break
		}
		pev, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pev.Kind {
		case pointer.Press:
			gtx.Execute(key.FocusCmd{Tag: &a.kvmFocusTag})
			a.kvmMouseButtons = mapMouseButtons(pev.Buttons)
			sendMouse(pev.Position, 0, true)
		case pointer.Release:
			a.kvmMouseButtons = mapMouseButtons(pev.Buttons)
			sendMouse(pev.Position, 0, true)
		case pointer.Move, pointer.Drag:
			a.kvmMouseButtons = mapMouseButtons(pev.Buttons)
			sendMouse(pev.Position, 0, false)
		case pointer.Cancel:
			a.kvmMouseButtons = 0
			if a.kvmHasMouse && client != nil {
				client.SendMouse(0, a.kvmMouseX, a.kvmMouseY, 0)
			}
		case pointer.Scroll:
			// Accumulate fractional trackpad deltas so small scrolls still register.
			a.kvmWheelAccum += -pev.Scroll.Y / 24.0
			steps := int(a.kvmWheelAccum)
			if steps != 0 {
				a.kvmWheelAccum -= float32(steps)
				if steps > 127 {
					steps = 127
				} else if steps < -127 {
					steps = -127
				}
				sendMouse(pev.Position, int8(steps), true)
			}
		}
	}

	// Track focus events to release stuck keys when user leaves viewport.
	for {
		ev, ok := gtx.Event(key.FocusFilter{Target: &a.kvmFocusTag})
		if !ok {
			break
		}
		if fev, ok := ev.(key.FocusEvent); ok {
			a.kvmFocused = fev.Focus
			if !fev.Focus && client != nil {
				client.ReleaseAllKeys()
				a.kvmMouseButtons = 0
				if a.kvmHasMouse {
					client.SendMouse(0, a.kvmMouseX, a.kvmMouseY, 0)
				}
			}
		}
	}

	// Forward keyboard events (including Tab and Escape) only while viewport has focus.
	if a.kvmFocused {
		for {
			ev, ok := gtx.Event(
				key.Filter{Focus: &a.kvmFocusTag, Optional: key.ModCtrl | key.ModShift | key.ModAlt | key.ModSuper | key.ModCommand},
				key.Filter{Focus: &a.kvmFocusTag, Name: key.NameTab, Optional: key.ModShift | key.ModAlt | key.ModCtrl},
				key.Filter{Focus: &a.kvmFocusTag, Name: key.NameEscape, Optional: key.ModShift | key.ModAlt | key.ModCtrl},
			)
			if !ok {
				break
			}
			if kev, ok := ev.(key.Event); ok && client != nil {
				client.SendKey(kvm.KeyName(kev.Name), kev.State == key.Press)
			}
		}
	}

	return layout.Dimensions{Size: area}
}

func mapMouseButtons(b pointer.Buttons) byte {
	var out byte
	if b.Contain(pointer.ButtonPrimary) {
		out |= 1
	}
	if b.Contain(pointer.ButtonSecondary) {
		out |= 2
	}
	if b.Contain(pointer.ButtonTertiary) {
		out |= 4
	}
	return out
}

func (a *App) layoutKvmAppBar(gtx layout.Context) layout.Dimensions {
	a.mu.Lock()
	client := a.kvmClient
	a.mu.Unlock()

	if a.kvmReconnectBtn.Clicked(gtx) {
		a.stopKvm()
		a.startKvmIfNeeded()
	}
	if a.kvmCADBtn.Clicked(gtx) && client != nil {
		client.SendCtrlAltDel()
	}
	if a.kvmDisconnBtn.Clicked(gtx) {
		a.stopKvm()
		a.mu.Lock()
		a.kvmStatus = "Native KVM disconnected"
		a.mu.Unlock()
	}

	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Gap: gtx.Dp(6)}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if client == nil {
				gtx = gtx.Disabled()
			}
			return metro.HeaderPillButton(gtx, a.theme, &a.kvmCADBtn, metro.IconKeyboard, "Ctrl+Alt+Del", metro.BtnNeutral)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if client == nil {
				gtx = gtx.Disabled()
			}
			return metro.HeaderPillButton(gtx, a.theme, &a.kvmDisconnBtn, metro.IconDisconnect, "Disconnect", metro.BtnNeutral)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return metro.HeaderPillButton(gtx, a.theme, &a.kvmReconnectBtn, metro.IconSync, "Reconnect", metro.BtnAccent)
		}),
	)
}
