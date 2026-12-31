package tui

import (
	"github.com/charmbracelet/lipgloss"
)

// Styles defines the adaptive color palette and shared Lip Gloss styles for the TUI.
type Styles struct {
	Accent   lipgloss.AdaptiveColor
	Fg       lipgloss.AdaptiveColor
	FgMuted  lipgloss.AdaptiveColor
	Border   lipgloss.AdaptiveColor
	BgSubtle lipgloss.AdaptiveColor
	Success  lipgloss.AdaptiveColor
	Warning  lipgloss.AdaptiveColor
	Danger   lipgloss.AdaptiveColor
	Info     lipgloss.AdaptiveColor

	Header       lipgloss.Style
	TabActive    lipgloss.Style
	TabInactive  lipgloss.Style
	Sidebar      lipgloss.Style
	SidebarTitle lipgloss.Style
	Pane         lipgloss.Style
	PaneFocused  lipgloss.Style
	SectionTitle lipgloss.Style
	ItemSelected lipgloss.Style
	ItemNormal   lipgloss.Style
	Label        lipgloss.Style
	Muted        lipgloss.Style
	KeyHint      lipgloss.Style
	KeyDesc      lipgloss.Style
	StatusBar    lipgloss.Style
	BadgeOK      lipgloss.Style
	BadgeWarn    lipgloss.Style
	BadgeErr     lipgloss.Style
	BadgeInfo    lipgloss.Style
	BadgeMuted   lipgloss.Style
	Modal        lipgloss.Style
	ModalDanger  lipgloss.Style
	Button       lipgloss.Style
	ButtonActive lipgloss.Style
	ButtonDanger lipgloss.Style
	ErrText      lipgloss.Style
}

// NewStyles initializes the adaptive terminal theme inspired by elementary/Pantheon Slate & Blueberry.
func NewStyles() Styles {
	accent := lipgloss.AdaptiveColor{Light: "#2563EB", Dark: "#60A5FA"}
	fg := lipgloss.AdaptiveColor{Light: "#1F2937", Dark: "#E5E7EB"}
	fgMuted := lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#9CA3AF"}
	border := lipgloss.AdaptiveColor{Light: "#CBD5E1", Dark: "#374151"}
	bgSubtle := lipgloss.AdaptiveColor{Light: "#EFF6FF", Dark: "#1E293B"}
	success := lipgloss.AdaptiveColor{Light: "#059669", Dark: "#34D399"}
	warning := lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FBBF24"}
	danger := lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F87171"}
	info := lipgloss.AdaptiveColor{Light: "#0284C7", Dark: "#38BDF8"}

	return Styles{
		Accent:   accent,
		Fg:       fg,
		FgMuted:  fgMuted,
		Border:   border,
		BgSubtle: bgSubtle,
		Success:  success,
		Warning:  warning,
		Danger:   danger,
		Info:     info,

		Header: lipgloss.NewStyle().
			Bold(true).
			Foreground(accent).
			Padding(0, 1),
		TabActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(accent).
			Padding(0, 1),
		TabInactive: lipgloss.NewStyle().
			Foreground(fgMuted).
			Padding(0, 1),
		Sidebar: lipgloss.NewStyle().
			Border(lipgloss.NormalBorder(), false, true, false, false).
			BorderForeground(border).
			Padding(0, 1),
		SidebarTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(fgMuted),
		Pane: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(border).
			Padding(0, 1),
		PaneFocused: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(accent).
			Padding(0, 1),
		SectionTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(accent),
		ItemSelected: lipgloss.NewStyle().
			Bold(true).
			Foreground(fg).
			Background(bgSubtle),
		ItemNormal: lipgloss.NewStyle().
			Foreground(fg),
		Label: lipgloss.NewStyle().
			Bold(true).
			Foreground(fgMuted),
		Muted: lipgloss.NewStyle().
			Foreground(fgMuted),
		KeyHint: lipgloss.NewStyle().
			Bold(true).
			Foreground(accent),
		KeyDesc: lipgloss.NewStyle().
			Foreground(fgMuted),
		StatusBar: lipgloss.NewStyle().
			Foreground(fg).
			Background(bgSubtle).
			Padding(0, 1),
		BadgeOK: lipgloss.NewStyle().
			Bold(true).
			Foreground(success),
		BadgeWarn: lipgloss.NewStyle().
			Bold(true).
			Foreground(warning),
		BadgeErr: lipgloss.NewStyle().
			Bold(true).
			Foreground(danger),
		BadgeInfo: lipgloss.NewStyle().
			Bold(true).
			Foreground(info),
		BadgeMuted: lipgloss.NewStyle().
			Foreground(fgMuted),
		Modal: lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(accent).
			Padding(1, 2),
		ModalDanger: lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(danger).
			Padding(1, 2),
		Button: lipgloss.NewStyle().
			Foreground(fg).
			Background(bgSubtle).
			Padding(0, 1),
		ButtonActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(accent).
			Padding(0, 1),
		ButtonDanger: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(danger).
			Padding(0, 1),
		ErrText: lipgloss.NewStyle().
			Foreground(danger),
	}
}
