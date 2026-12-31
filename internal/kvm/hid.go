package kvm

import (
	"encoding/binary"
	"sync"
)

// KeyName represents a platform-independent key identifier compatible with Gio key.Name strings.
type KeyName string

const (
	KeyLeftArrow      KeyName = "←"
	KeyRightArrow     KeyName = "→"
	KeyUpArrow        KeyName = "↑"
	KeyDownArrow      KeyName = "↓"
	KeyReturn         KeyName = "⏎"
	KeyEnter          KeyName = "⌤"
	KeyEscape         KeyName = "⎋"
	KeyHome           KeyName = "⇱"
	KeyEnd            KeyName = "⇲"
	KeyDeleteBackward KeyName = "⌫"
	KeyDeleteForward  KeyName = "⌦"
	KeyPageUp         KeyName = "⇞"
	KeyPageDown       KeyName = "⇟"
	KeyTab            KeyName = "Tab"
	KeySpace          KeyName = "Space"
	KeyCtrl           KeyName = "Ctrl"
	KeyShift          KeyName = "Shift"
	KeyAlt            KeyName = "Alt"
	KeySuper          KeyName = "Super"
	KeyCommand        KeyName = "⌘"
	KeyF1             KeyName = "F1"
	KeyF2             KeyName = "F2"
	KeyF3             KeyName = "F3"
	KeyF4             KeyName = "F4"
	KeyF5             KeyName = "F5"
	KeyF6             KeyName = "F6"
	KeyF7             KeyName = "F7"
	KeyF8             KeyName = "F8"
	KeyF9             KeyName = "F9"
	KeyF10            KeyName = "F10"
	KeyF11            KeyName = "F11"
	KeyF12            KeyName = "F12"
)

// InputState tracks pressed USB HID keys/modifiers and builds MegaRAC IUSB packets safely.
type InputState struct {
	mu        sync.Mutex
	pressed   map[byte]struct{}
	modifiers byte
	sequence  uint32
}

// NewInputState creates a fresh HID input tracker.
func NewInputState() *InputState {
	return &InputState{pressed: make(map[byte]struct{})}
}

// Reset clears all pressed keys and modifier bits.
func (s *InputState) Reset() {
	s.mu.Lock()
	clear(s.pressed)
	s.modifiers = 0
	s.mu.Unlock()
}

// SetKey updates modifier/key state for a key name and returns the encoded IUSB packet.
// Returns nil if the key does not map to a HID modifier or usage code.
func (s *InputState) SetKey(name KeyName, down bool) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()

	mod := modifierFor(name)
	usage := usageFor(name)
	if mod == 0 && usage == 0 {
		return nil
	}
	if mod != 0 {
		if down {
			s.modifiers |= mod
		} else {
			s.modifiers &^= mod
		}
	} else {
		if down {
			s.pressed[usage] = struct{}{}
		} else {
			delete(s.pressed, usage)
		}
	}
	report := make([]byte, 8)
	report[0] = s.modifiers
	idx := 2
	for u := range s.pressed {
		if idx >= 8 {
			break
		}
		report[idx] = u
		idx++
	}
	seq := s.sequence
	s.sequence++
	return BuildKeyboardReport(report, seq)
}

// ReleaseAllPackets returns IUSB release packets clearing every currently held key/modifier.
func (s *InputState) ReleaseAllPackets() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.modifiers == 0 && len(s.pressed) == 0 {
		return nil
	}
	s.modifiers = 0
	clear(s.pressed)
	seq := s.sequence
	s.sequence++
	return [][]byte{BuildKeyboardReport(make([]byte, 8), seq)}
}

// BuildCtrlAltDel returns press and release packets for Ctrl+Alt+Delete.
func (s *InputState) BuildCtrlAltDel() (down, up []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	repDown := make([]byte, 8)
	repDown[0] = 0x01 | 0x04 // LeftCtrl | LeftAlt
	repDown[2] = 0x4C        // Delete
	seqDown := s.sequence
	s.sequence++
	seqUp := s.sequence
	s.sequence++
	return BuildKeyboardReport(repDown, seqDown), BuildKeyboardReport(make([]byte, 8), seqUp)
}

// MousePacket builds an absolute-coordinate MegaRAC IUSB mouse packet.
func (s *InputState) MousePacket(buttons byte, x, y uint16, wheel int8) []byte {
	s.mu.Lock()
	seq := s.sequence
	s.sequence++
	s.mu.Unlock()
	return BuildMouseReport(buttons, x, y, wheel, seq)
}

// BuildKeyboardReport wraps an 8-byte USB boot keyboard report in an IUSB packet.
func BuildKeyboardReport(usb []byte, sequence uint32) []byte {
	return buildIUSB(9, 48, 16, 0, usb, sequence)
}

// BuildMouseReport wraps an absolute USB mouse report in an IUSB packet.
func BuildMouseReport(buttons byte, x, y uint16, wheel int8, sequence uint32) []byte {
	if x > 0x7FFF {
		x = 0x7FFF
	}
	if y > 0x7FFF {
		y = 0x7FFF
	}
	usb := make([]byte, 6)
	usb[0] = buttons
	binary.LittleEndian.PutUint16(usb[1:3], x)
	binary.LittleEndian.PutUint16(usb[3:5], y)
	usb[5] = byte(wheel)
	return buildIUSB(7, 49, 32, 1, usb, sequence)
}

func buildIUSB(reportField uint32, device, protocol, iface byte, usb []byte, sequence uint32) []byte {
	packet := make([]byte, 41+len(usb))
	binary.LittleEndian.PutUint16(packet[0:2], 1)
	binary.LittleEndian.PutUint32(packet[2:6], uint32(len(packet)-8))
	binary.LittleEndian.PutUint16(packet[6:8], 0)
	copy(packet[8:16], "IUSB    ")
	packet[16] = 1
	packet[17] = 0
	packet[18] = 32
	binary.LittleEndian.PutUint32(packet[20:24], reportField)
	packet[24] = 0
	packet[25] = device
	packet[26] = protocol
	packet[27] = 0x80
	packet[28] = 2
	packet[29] = iface
	binary.LittleEndian.PutUint32(packet[32:36], sequence)
	packet[40] = byte(len(usb))
	copy(packet[41:], usb)
	var sum int
	for i := 8; i < 40; i++ {
		sum = (sum + int(packet[i])) & 0xFF
	}
	packet[19] = byte(-sum)
	return packet
}

func modifierFor(name KeyName) byte {
	switch name {
	case KeyCtrl:
		return 0x01
	case KeyShift:
		return 0x02
	case KeyAlt:
		return 0x04
	case KeySuper, KeyCommand:
		return 0x08
	default:
		return 0
	}
}

func usageFor(name KeyName) byte {
	if len(name) == 1 {
		ch := name[0]
		switch {
		case ch >= 'A' && ch <= 'Z':
			return 0x04 + (ch - 'A')
		case ch >= 'a' && ch <= 'z':
			return 0x04 + (ch - 'a')
		case ch >= '1' && ch <= '9':
			return 0x1E + (ch - '1')
		case ch == '0':
			return 0x27
		case ch == '-':
			return 0x2D
		case ch == '=':
			return 0x2E
		case ch == '[':
			return 0x2F
		case ch == ']':
			return 0x30
		case ch == '\\':
			return 0x31
		case ch == ';':
			return 0x33
		case ch == '\'':
			return 0x34
		case ch == '`':
			return 0x35
		case ch == ',':
			return 0x36
		case ch == '.':
			return 0x37
		case ch == '/':
			return 0x38
		case ch == ' ':
			return 0x2C
		}
	}
	switch name {
	case KeyEnter, KeyReturn:
		return 0x28
	case KeyEscape:
		return 0x29
	case KeyDeleteBackward:
		return 0x2A
	case KeyTab:
		return 0x2B
	case KeySpace:
		return 0x2C
	case KeyDeleteForward:
		return 0x4C
	case KeyHome:
		return 0x4A
	case KeyPageUp:
		return 0x4B
	case KeyEnd:
		return 0x4D
	case KeyPageDown:
		return 0x4E
	case KeyRightArrow:
		return 0x4F
	case KeyLeftArrow:
		return 0x50
	case KeyDownArrow:
		return 0x51
	case KeyUpArrow:
		return 0x52
	case KeyF1:
		return 0x3A
	case KeyF2:
		return 0x3B
	case KeyF3:
		return 0x3C
	case KeyF4:
		return 0x3D
	case KeyF5:
		return 0x3E
	case KeyF6:
		return 0x3F
	case KeyF7:
		return 0x40
	case KeyF8:
		return 0x41
	case KeyF9:
		return 0x42
	case KeyF10:
		return 0x43
	case KeyF11:
		return 0x44
	case KeyF12:
		return 0x45
	default:
		return 0
	}
}
