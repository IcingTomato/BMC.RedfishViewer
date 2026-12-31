package tui

import (
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/kvm"
)

type kvmState struct {
	mu      sync.Mutex
	client  *kvm.Client
	host    string
	status  string
	lastSeq uint64
	cached  string
	lastW   int
	lastH   int
	grabbed bool
	fw      int
	fh      int
}

func (m *Model) initKVM() {
	m.kvm.status = "Connect to a BMC first to open Native KVM."
}

func (m *Model) startKVMIfNeeded() tea.Cmd {
	h := m.session.SelectedHost()
	if h == nil || !h.IsOnline || h.Client == nil {
		m.kvm.mu.Lock()
		m.kvm.status = "Connect to a BMC on 1:Connect first."
		m.kvm.mu.Unlock()
		return nil
	}
	m.kvm.mu.Lock()
	if m.kvm.client != nil && m.kvm.host == h.Host {
		m.kvm.mu.Unlock()
		return kvmTickCmd()
	}
	m.kvm.mu.Unlock()
	m.stopKVM()

	m.kvm.mu.Lock()
	m.kvm.host = h.Host
	m.kvm.status = "Initializing native ASPEED IVTP KVM…"
	m.kvm.lastSeq = 0
	m.kvm.cached = ""
	client := kvm.NewClient(h.Client, func() {}, func(msg string) {
		m.kvm.mu.Lock()
		m.kvm.status = msg
		m.kvm.mu.Unlock()
	})
	m.kvm.client = client
	m.kvm.mu.Unlock()
	client.Start()
	return kvmTickCmd()
}

func (m *Model) stopKVM() {
	m.kvm.mu.Lock()
	client := m.kvm.client
	m.kvm.client = nil
	m.kvm.host = ""
	m.kvm.lastSeq = 0
	m.kvm.cached = ""
	m.kvm.fw = 0
	m.kvm.fh = 0
	m.kvm.grabbed = false
	m.kvm.mu.Unlock()
	if client != nil {
		client.ReleaseAllKeys()
		go client.Close()
	}
}

func kvmTickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg {
		return kvmTickMsg{}
	})
}

func (m *Model) handleKVMTick() tea.Cmd {
	if m.activePage != PageKvm {
		return nil
	}
	m.kvm.mu.Lock()
	client := m.kvm.client
	m.kvm.mu.Unlock()
	if client == nil {
		return nil
	}
	return kvmTickCmd()
}

func (m *Model) handleKVMGrabKey(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+g" {
		m.kvm.grabbed = false
		m.kvm.mu.Lock()
		c := m.kvm.client
		m.kvm.mu.Unlock()
		if c != nil {
			c.ReleaseAllKeys()
		}
		return m.setToast("Released KVM keyboard capture", false)
	}
	m.kvm.mu.Lock()
	c := m.kvm.client
	m.kvm.mu.Unlock()
	if c == nil {
		return nil
	}
	name := teaKeyToKVM(msg)
	if name == "" {
		return nil
	}
	// Tap (press + release) for terminal key events since terminals do not emit key-up events.
	c.SendKey(name, true)
	c.SendKey(name, false)
	return nil
}

func teaKeyToKVM(msg tea.KeyMsg) kvm.KeyName {
	switch msg.Type {
	case tea.KeyEnter:
		return kvm.KeyEnter
	case tea.KeyEsc:
		return kvm.KeyEscape
	case tea.KeyBackspace:
		return kvm.KeyDeleteBackward
	case tea.KeyDelete:
		return kvm.KeyDeleteForward
	case tea.KeyTab:
		return kvm.KeyTab
	case tea.KeySpace:
		return kvm.KeySpace
	case tea.KeyUp:
		return kvm.KeyUpArrow
	case tea.KeyDown:
		return kvm.KeyDownArrow
	case tea.KeyLeft:
		return kvm.KeyLeftArrow
	case tea.KeyRight:
		return kvm.KeyRightArrow
	case tea.KeyHome:
		return kvm.KeyHome
	case tea.KeyEnd:
		return kvm.KeyEnd
	case tea.KeyPgUp:
		return kvm.KeyPageUp
	case tea.KeyPgDown:
		return kvm.KeyPageDown
	case tea.KeyF1:
		return kvm.KeyF1
	case tea.KeyF2:
		return kvm.KeyF2
	case tea.KeyF3:
		return kvm.KeyF3
	case tea.KeyF4:
		return kvm.KeyF4
	case tea.KeyF5:
		return kvm.KeyF5
	case tea.KeyF6:
		return kvm.KeyF6
	case tea.KeyF7:
		return kvm.KeyF7
	case tea.KeyF8:
		return kvm.KeyF8
	case tea.KeyF9:
		return kvm.KeyF9
	case tea.KeyF10:
		return kvm.KeyF10
	case tea.KeyF11:
		return kvm.KeyF11
	case tea.KeyF12:
		return kvm.KeyF12
	case tea.KeyRunes:
		if len(msg.Runes) == 1 {
			r := msg.Runes[0]
			if r >= 0x20 && r <= 0x7E {
				return kvm.KeyName(string(r))
			}
		}
	}
	return ""
}

func (m *Model) updateKVM(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "r":
		m.stopKVM()
		return m.startKVMIfNeeded()
	case "d":
		m.stopKVM()
		m.kvm.mu.Lock()
		m.kvm.status = "KVM disconnected."
		m.kvm.mu.Unlock()
		return m.setToast("KVM disconnected", false)
	case "i", "enter":
		m.kvm.mu.Lock()
		hasClient := m.kvm.client != nil
		m.kvm.mu.Unlock()
		if !hasClient {
			return m.startKVMIfNeeded()
		}
		m.kvm.grabbed = true
		return m.setToast("KVM keyboard grabbed — press Ctrl+G to release", false)
	case "C":
		m.kvm.mu.Lock()
		c := m.kvm.client
		m.kvm.mu.Unlock()
		if c == nil {
			return m.setToast("KVM not connected", true)
		}
		m.openConfirm("Confirm Ctrl+Alt+Del", "Send Ctrl+Alt+Delete key sequence to the remote host?", m.kvm.host, "Send CAD", true, func() tea.Cmd {
			c.SendCtrlAltDel()
			return m.setToast("Sent Ctrl+Alt+Del", false)
		})
	}
	return nil
}

func (m *Model) kvmHints() string {
	if m.kvm.grabbed {
		return joinHints(m.styles.BadgeWarn.Render("[KEYBOARD GRABBED]"), m.styles.hint("Ctrl+G", "release back to TUI"))
	}
	return joinHints(
		m.styles.hint("i/Enter", "grab keyboard"),
		m.styles.hint("r", "reconnect"),
		m.styles.hint("C", "Ctrl+Alt+Del"),
		m.styles.hint("d", "disconnect"),
	)
}

func (m *Model) viewKVM(w, h int) string {
	m.kvm.mu.Lock()
	client := m.kvm.client
	status := m.kvm.status
	host := m.kvm.host
	m.kvm.mu.Unlock()

	var frame *image.RGBA
	var fw, fh int
	var seq uint64
	if client != nil {
		frame, fw, fh, seq = client.LatestFrame()
	}

	viewW := max(16, w-4)
	viewH := max(6, h-5)

	title := "Native KVM (ASPEED IVTP · Truecolor Half-Block)"
	if host != "" && fw > 0 && fh > 0 {
		title = fmt.Sprintf("Native KVM · %s · %d×%d", host, fw, fh)
	}
	if m.kvm.grabbed {
		title += " [GRABBED - Ctrl+G release]"
	}

	var body string
	if frame != nil && fw > 0 && fh > 0 {
		m.kvm.mu.Lock()
		if seq != m.kvm.lastSeq || viewW != m.kvm.lastW || viewH != m.kvm.lastH {
			m.kvm.cached = renderRGBAHalfBlocks(frame, fw, fh, viewW, viewH)
			m.kvm.lastSeq = seq
			m.kvm.lastW = viewW
			m.kvm.lastH = viewH
			m.kvm.fw = fw
			m.kvm.fh = fh
		}
		body = m.kvm.cached
		m.kvm.mu.Unlock()
	} else {
		msg := status
		if host != "" {
			msg = m.spinner.View() + " " + status
		}
		body = lipgloss.Place(viewW, viewH, lipgloss.Center, lipgloss.Center,
			m.styles.Muted.Render(msg+"\n\nNote: Terminal KVM renders 24-bit half-blocks (best in Kitty/Ghostty/WezTerm/Alacritty/Windows Terminal).\nUse GUI `bmc-redfish-viewer` for full mouse & 60fps desktop KVM."))
	}

	statusLine := m.styles.Muted.Render(trunc(status, viewW))
	return m.styles.renderPane(title, body+"\n"+statusLine, w, h, m.kvm.grabbed || m.focusPane == FocusMain)
}

// renderRGBAHalfBlocks scales an RGBA frame to fit within (maxCols x maxRows) terminal cells
// using Unicode upper half-block '▀' with 24-bit ANSI foreground (top pixel) and background (bottom pixel).
func renderRGBAHalfBlocks(img *image.RGBA, srcW, srcH, maxCols, maxRows int) string {
	if img == nil || srcW <= 0 || srcH <= 0 || maxCols <= 0 || maxRows <= 0 {
		return ""
	}
	pixH := maxRows * 2
	scale := math.Min(float64(maxCols)/float64(srcW), float64(pixH)/float64(srcH))
	dstW := max(1, int(math.Round(float64(srcW)*scale)))
	dstH := max(2, int(math.Round(float64(srcH)*scale)))
	if dstH%2 != 0 {
		dstH++
	}
	if dstW > maxCols {
		dstW = maxCols
	}
	if dstH > pixH {
		dstH = pixH
	}
	padLeft := (maxCols - dstW) / 2
	padTopRows := (maxRows - dstH/2) / 2

	var b strings.Builder
	for i := 0; i < padTopRows; i++ {
		b.WriteByte('\n')
	}
	bnds := img.Bounds()
	stride := img.Stride
	pix := img.Pix
	for row := 0; row < dstH; row += 2 {
		if padLeft > 0 {
			b.WriteString(strings.Repeat(" ", padLeft))
		}
		sy0 := row * srcH / dstH
		sy1 := (row + 1) * srcH / dstH
		if sy0 >= bnds.Dy() {
			sy0 = bnds.Dy() - 1
		}
		if sy1 >= bnds.Dy() {
			sy1 = bnds.Dy() - 1
		}
		for col := 0; col < dstW; col++ {
			sx := col * srcW / dstW
			if sx >= bnds.Dx() {
				sx = bnds.Dx() - 1
			}
			off0 := sy0*stride + sx*4
			off1 := sy1*stride + sx*4
			r0, g0, b0 := pix[off0], pix[off0+1], pix[off0+2]
			r1, g1, b1 := pix[off1], pix[off1+1], pix[off1+2]
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀", r0, g0, b0, r1, g1, b1)
		}
		b.WriteString("\x1b[0m\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}
