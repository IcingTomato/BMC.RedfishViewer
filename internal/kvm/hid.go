package kvm

import (
	"encoding/binary"
	"sync"

	"gioui.org/io/key"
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

// SetKey updates modifier/key state for a Gio key name and returns the encoded IUSB packet.
// Returns nil if the key does not map to a HID modifier or usage code.
func (s *InputState) SetKey(name key.Name, down bool) []byte {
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

func modifierFor(name key.Name) byte {
	switch name {
	case key.NameCtrl:
		return 0x01
	case key.NameShift:
		return 0x02
	case key.NameAlt:
		return 0x04
	case key.NameSuper, key.NameCommand:
		return 0x08
	default:
		return 0
	}
}

func usageFor(name key.Name) byte {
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
	case key.NameEnter, key.NameReturn:
		return 0x28
	case key.NameEscape:
		return 0x29
	case key.NameDeleteBackward:
		return 0x2A
	case key.NameTab:
		return 0x2B
	case key.NameSpace:
		return 0x2C
	case key.NameDeleteForward:
		return 0x4C
	case key.NameHome:
		return 0x4A
	case key.NamePageUp:
		return 0x4B
	case key.NameEnd:
		return 0x4D
	case key.NamePageDown:
		return 0x4E
	case key.NameRightArrow:
		return 0x4F
	case key.NameLeftArrow:
		return 0x50
	case key.NameDownArrow:
		return 0x51
	case key.NameUpArrow:
		return 0x52
	case key.NameF1:
		return 0x3A
	case key.NameF2:
		return 0x3B
	case key.NameF3:
		return 0x3C
	case key.NameF4:
		return 0x3D
	case key.NameF5:
		return 0x3E
	case key.NameF6:
		return 0x3F
	case key.NameF7:
		return 0x40
	case key.NameF8:
		return 0x41
	case key.NameF9:
		return 0x42
	case key.NameF10:
		return 0x43
	case key.NameF11:
		return 0x44
	case key.NameF12:
		return 0x45
	default:
		return 0
	}
}
