package main

import (
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	gioapp "gioui.org/app"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/app"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/platform"
	"github.com/IcingTomato/BMC.RedfishViewer/internal/ui/metro"
)

func main() {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "BMC Redfish Viewer fatal error: %v\n%s\n", r, debug.Stack())
			os.Exit(1)
		}
	}()

	go func() {
		w := new(gioapp.Window)
		w.Option(
			gioapp.Title("BMC Redfish Viewer"),
			gioapp.Size(unit.Dp(1360), unit.Dp(860)),
			gioapp.MinSize(unit.Dp(980), unit.Dp(640)),
		)

		shaper, hasMetroLight := platform.LoadFonts()
		theme := metro.NewTheme(shaper, hasMetroLight)
		application := app.NewApp(theme, w.Invalidate)

		// Gracefully close KVM & Redfish sessions on OS interrupt.
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		go func() {
			<-sigCh
			application.Shutdown()
			os.Exit(0)
		}()

		err := runEventLoop(w, application)
		application.Shutdown()
		if err != nil {
			fmt.Fprintf(os.Stderr, "window error: %v\n", err)
			os.Exit(1)
		}
		os.Exit(0)
	}()

	gioapp.Main()
}

func runEventLoop(w *gioapp.Window, application *app.App) error {
	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case gioapp.DestroyEvent:
			return e.Err
		case gioapp.FrameEvent:
			gtx := gioapp.NewContext(&ops, e)
			application.Layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}
