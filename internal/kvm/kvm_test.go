package kvm

import (
	"testing"

	"gioui.org/io/key"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/kvm/codec"
)

func TestIUSBChecksumAndEncoding(t *testing.T) {
	in := NewInputState()
	pkt := in.SetKey("A", true)
	if len(pkt) != 49 {
		t.Fatalf("expected 49-byte keyboard IUSB packet, got %d", len(pkt))
	}
	if string(pkt[8:16]) != "IUSB    " {
		t.Fatalf("missing IUSB signature")
	}
	// Verify header checksum bytes 8..39 sum to 0 mod 256.
	sum := 0
	for i := 8; i < 40; i++ {
		sum = (sum + int(pkt[i])) & 0xFF
	}
	if sum != 0 {
		t.Fatalf("IUSB header checksum failed: sum=%d", sum)
	}
	if pkt[43] != 0x04 {
		t.Fatalf("expected HID usage 0x04 for 'A', got 0x%02X", pkt[43])
	}
	// Release all should emit a zeroed report.
	rel := in.ReleaseAllPackets()
	if len(rel) != 1 || rel[0][43] != 0 {
		t.Fatalf("expected single release packet clearing key 'A'")
	}

	// Verify mouse packet clamps coords to 0x7FFF.
	mp := in.MousePacket(1, 50000, 50000, -1)
	if len(mp) != 47 {
		t.Fatalf("expected 47-byte mouse packet, got %d", len(mp))
	}
	if mp[42] != 0xFF || mp[43] != 0x7F {
		t.Fatalf("expected clamped X=0x7FFF, got 0x%02X%02X", mp[43], mp[42])
	}

	// Verify Ctrl+Alt+Del packet.
	down, up := in.BuildCtrlAltDel()
	if down[41] != 0x05 || down[43] != 0x4C || up[41] != 0 || up[43] != 0 {
		t.Fatalf("unexpected Ctrl+Alt+Del encoding")
	}
	// Ensure Tab/Escape map properly.
	if usageFor(key.NameTab) != 0x2B || usageFor(key.NameEscape) != 0x29 {
		t.Fatalf("Tab/Escape usage mismatch")
	}
}

func TestPacketReaderFraming(t *testing.T) {
	p1 := EncodePacket(23, []byte{1, 2, 3}, 7)
	p2 := EncodePacket(57, nil, 0)
	combined := append(append([]byte(nil), p1...), p2...)

	r := &PacketReader{}
	// Feed in tiny fragments to test partial packet handling.
	r.Append(combined[:5])
	if _, ok, err := r.Next(); err != nil || ok {
		t.Fatalf("expected incomplete packet, got ok=%v err=%v", ok, err)
	}
	r.Append(combined[5:])
	got1, ok, err := r.Next()
	if err != nil || !ok || got1.Type != 23 || got1.Status != 7 || len(got1.Payload) != 3 {
		t.Fatalf("unexpected packet 1: %+v ok=%v err=%v", got1, ok, err)
	}
	got2, ok, err := r.Next()
	if err != nil || !ok || got2.Type != 57 || len(got2.Payload) != 0 {
		t.Fatalf("unexpected packet 2: %+v ok=%v err=%v", got2, ok, err)
	}
}

func TestCodecDecodeIntoRGBARecoversFromMalformedFrames(t *testing.T) {
	dec := codec.New()
	if _, err := dec.DecodeIntoRGBA([]byte{1, 2, 3}, nil); err == nil {
		t.Fatal("expected error for truncated frame")
	}
	bad := make([]byte, 120)
	// Set bogus 16x16 resolution with zeroed payload.
	bad[13] = 16
	bad[15] = 16
	// Must never panic regardless of malformed input.
	_, _ = dec.DecodeIntoRGBA(bad, nil)
}
