package metro

import (
	"image"
	"image/color"
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// EaseOutQuart implements the signature Windows 8 fast-start, silky deceleration curve.
func EaseOutQuart(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	inv := 1 - t
	return 1 - inv*inv*inv*inv
}

// EaseOutCubic implements a slightly softer deceleration curve.
func EaseOutCubic(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	inv := 1 - t
	return 1 - inv*inv*inv
}

// Transition drives a one-shot time-based Windows 8 entrance animation.
// It schedules frame invalidations ONLY while actively running (0% idle CPU).
type Transition struct {
	pending bool
	running bool
	start   time.Time
	dur     time.Duration
}

// Trigger starts or restarts the transition with the specified duration.
// The start timestamp is captured on the next Progress(gtx) call so Trigger
// can be invoked cleanly from anywhere without passing gtx.Now.
func (tr *Transition) Trigger(dur time.Duration) {
	if dur <= 0 {
		dur = 220 * time.Millisecond
	}
	tr.pending = true
	tr.running = false
	tr.dur = dur
}

// ProgressAt evaluates the eased progress [0, 1] at timestamp now.
func (tr *Transition) ProgressAt(now time.Time) (progress float32, active bool) {
	if tr.pending {
		tr.pending = false
		tr.running = true
		tr.start = now
		return 0, true
	}
	if !tr.running {
		return 1, false
	}
	elapsed := now.Sub(tr.start)
	if elapsed <= 0 {
		return 0, true
	}
	if elapsed >= tr.dur {
		tr.running = false
		return 1, false
	}
	raw := float32(elapsed) / float32(tr.dur)
	return EaseOutQuart(raw), true
}

// Progress returns the eased progress [0, 1] and requests another frame while active.
func (tr *Transition) Progress(gtx layout.Context) float32 {
	if tr == nil {
		return 1
	}
	p, active := tr.ProgressAt(gtx.Now)
	if active {
		gtx.Execute(op.InvalidateCmd{})
	}
	return p
}

// SlideX renders w sliding horizontally into place (EntranceThemeTransition).
func (tr *Transition) SlideX(gtx layout.Context, distDp unit.Dp, w layout.Widget) layout.Dimensions {
	p := tr.Progress(gtx)
	if p >= 1 {
		return w(gtx)
	}
	dx := int(math.Round(float64(1-p) * float64(gtx.Dp(distDp))))
	clipBox := gtx.Constraints.Max
	if clipBox.X > 0 && clipBox.Y > 0 {
		defer clip.Rect{Max: clipBox}.Push(gtx.Ops).Pop()
	}
	defer op.Offset(image.Pt(dx, 0)).Push(gtx.Ops).Pop()
	return w(gtx)
}

// SlideY renders w sliding vertically into place (App Bar / collapsible panel reveal).
func (tr *Transition) SlideY(gtx layout.Context, distDp unit.Dp, w layout.Widget) layout.Dimensions {
	p := tr.Progress(gtx)
	if p >= 1 {
		return w(gtx)
	}
	dy := int(math.Round(float64(1-p) * float64(gtx.Dp(distDp))))
	clipBox := gtx.Constraints.Max
	if clipBox.X > 0 && clipBox.Y > 0 {
		defer clip.Rect{Max: clipBox}.Push(gtx.Ops).Pop()
	}
	defer op.Offset(image.Pt(0, dy)).Push(gtx.Ops).Pop()
	return w(gtx)
}

// win8DotCurve maps normalized phase u in [0, 1] to horizontal position [0, 1]
// matching the classic Windows 8 indeterminate progress dots:
// fast ease-out in, slow linear cruise across the middle, fast ease-in exit.
func win8DotCurve(u float32) float32 {
	switch {
	case u < 0.35:
		t := u / 0.35
		return 0.35 * EaseOutCubic(t)
	case u < 0.65:
		t := (u - 0.35) / 0.30
		return 0.35 + 0.30*t
	default:
		t := (u - 0.65) / 0.35
		return 0.65 + 0.35*t*t*t
	}
}

// ProgressDots draws the iconic Windows 8 / Metro 5-dot gliding indeterminate progress bar.
// Reserves a 4dp strip even when inactive so surrounding layout never jumps.
func ProgressDots(gtx layout.Context, active bool, col color.NRGBA) layout.Dimensions {
	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Constraints.Min.X
	}
	dotSz := max(3, gtx.Dp(4))
	dims := layout.Dimensions{Size: image.Pt(w, dotSz)}
	if !active || w <= 0 {
		return dims
	}

	const (
		dotCount = 5
		cycle    = 2600 * time.Millisecond
		stagger  = 130 * time.Millisecond
		activeW  = 1900 * time.Millisecond
	)

	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	nowNs := gtx.Now.UnixNano()
	cycleNs := cycle.Nanoseconds()

	for i := 0; i < dotCount; i++ {
		offsetNs := int64(i) * stagger.Nanoseconds()
		tNs := (nowNs - offsetNs) % cycleNs
		if tNs < 0 {
			tNs += cycleNs
		}
		if tNs > activeW.Nanoseconds() {
			continue
		}
		u := float32(tNs) / float32(activeW.Nanoseconds())
		x := int(math.Round(float64(win8DotCurve(u)*float32(w+dotSz) - float32(dotSz))))
		st := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
		paint.FillShape(gtx.Ops, col, clip.Rect{Max: image.Pt(dotSz, dotSz)}.Op())
		st.Pop()
	}
	gtx.Execute(op.InvalidateCmd{})
	return dims
}

// WithPressScale implements crisp centered tactile press-down feedback.
func WithPressScale(gtx layout.Context, pressed bool, scale float32, w layout.Widget) layout.Dimensions {
	if !pressed {
		return w(gtx)
	}
	mac := op.Record(gtx.Ops)
	dims := w(gtx)
	call := mac.Stop()
	center := f32.Pt(float32(dims.Size.X)/2, float32(dims.Size.Y)/2)
	defer op.Affine(f32.Affine2D{}.Scale(center, f32.Pt(scale, scale))).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
	return dims
}

// HeaderProgressBar renders a sleek 2dp elementary OS Blueberry indeterminate progress bar
// along the bottom edge of the HeaderBar when active (0% idle CPU).
func HeaderProgressBar(gtx layout.Context, active bool, col color.NRGBA) layout.Dimensions {
	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Constraints.Min.X
	}
	h := max(2, gtx.Dp(2))
	dims := layout.Dimensions{Size: image.Pt(w, h)}
	if !active || w <= 0 {
		return dims
	}
	const cycle = 1400 * time.Millisecond
	phase := float32(gtx.Now.UnixNano()%cycle.Nanoseconds()) / float32(cycle.Nanoseconds())
	if phase < 0 {
		phase += 1
	}
	segW := max(gtx.Dp(90), w/4)
	x := int(math.Round(float64(phase*float32(w+segW) - float32(segW))))
	defer clip.Rect{Max: dims.Size}.Push(gtx.Ops).Pop()
	st := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
	paint.FillShape(gtx.Ops, col, clip.Rect{Max: image.Pt(segW, h)}.Op())
	st.Pop()
	gtx.Execute(op.InvalidateCmd{})
	return dims
}
