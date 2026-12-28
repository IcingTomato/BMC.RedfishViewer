package platform

import (
	"embed"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/font/opentype"
	"gioui.org/text"
)

//go:embed fonts/*.ttf
var embeddedFonts embed.FS

// LoadFonts returns a shaped font collection matching elementary OS 7/8 typography:
//   - Primary Sans ("ElementaryUI"): embedded Inter v4.1 (Regular, Medium, SemiBold, Bold).
//   - Primary Mono ("ElementaryMono"): embedded Adwaita Mono (Iosevka-based monospace).
//   - Fallback: Go's built-in font collection appended LAST for guaranteed glyph coverage.
//
// Regular "ElementaryUI" is registered FIRST so default Gio labels and editors use Inter immediately.
func LoadFonts() (*text.Shaper, bool) {
	var faces []font.FontFace

	appendEmbedded := func(path string, typeface font.Typeface, weight font.Weight) bool {
		raw, err := embeddedFonts.ReadFile(path)
		if err != nil || len(raw) == 0 {
			return false
		}
		parsed, err := opentype.ParseCollection(raw)
		if err != nil {
			return false
		}
		added := false
		for _, pf := range parsed {
			f := pf.Font
			f.Typeface = typeface
			if weight != 0 {
				f.Weight = weight
			}
			faces = append(faces, font.FontFace{Font: f, Face: pf.Face})
			added = true
		}
		return added
	}

	// Register Normal first so default font.Font{} resolves to Inter Regular.
	appendEmbedded("fonts/Inter-Regular.ttf", "ElementaryUI", font.Normal)
	hasLight := appendEmbedded("fonts/Inter-Regular.ttf", "ElementaryUI", font.Light)
	appendEmbedded("fonts/Inter-Medium.ttf", "ElementaryUI", font.Medium)
	appendEmbedded("fonts/Inter-SemiBold.ttf", "ElementaryUI", font.SemiBold)
	appendEmbedded("fonts/Inter-Bold.ttf", "ElementaryUI", font.Bold)

	// Crisp monospace for Raw JSON and Redfish URLs.
	appendEmbedded("fonts/AdwaitaMono-Regular.ttf", "ElementaryMono", font.Normal)

	// Fallback glyph coverage.
	faces = append(faces, gofont.Collection()...)

	return text.NewShaper(text.WithCollection(faces)), hasLight
}
