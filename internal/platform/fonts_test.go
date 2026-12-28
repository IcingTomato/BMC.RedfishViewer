package platform

import (
	"testing"

	"gioui.org/font/opentype"
)

func TestEmbeddedFontsParseCleanly(t *testing.T) {
	files := []string{
		"fonts/Inter-Regular.ttf",
		"fonts/Inter-Medium.ttf",
		"fonts/Inter-SemiBold.ttf",
		"fonts/Inter-Bold.ttf",
		"fonts/AdwaitaMono-Regular.ttf",
	}
	for _, f := range files {
		raw, err := embeddedFonts.ReadFile(f)
		if err != nil {
			t.Fatalf("read embedded font %s: %v", f, err)
		}
		parsed, err := opentype.ParseCollection(raw)
		if err != nil || len(parsed) == 0 {
			t.Fatalf("parse embedded font %s: err=%v faces=%d", f, err, len(parsed))
		}
	}
	shaper, ok := LoadFonts()
	if shaper == nil || !ok {
		t.Fatalf("LoadFonts failed: shaper=%v ok=%v", shaper, ok)
	}
}
