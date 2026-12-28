package ui

import "github.com/charmbracelet/lipgloss"

// Palette shared by every UI style. Each role is a lipgloss.AdaptiveColor
// (Dark/Light variants selected via lipgloss.HasDarkBackground, lipgloss v1.1.0)
// so colors adapt to the terminal background. Dark values are the original
// fixed hex palette; Light values keep the same semantic roles readable on a
// light background. No WCAG contrast ratios are measured.
//
// NO_COLOR: lipgloss/termenv strips color (and other SGR style) output when the
// color profile is Ascii (e.g. NO_COLOR is set). This package never forces a
// color profile in production, so NO_COLOR is honored as-is; the non-color cues
// (text markers/labels) remain the usable signal.
var (
	paletteInk      = lipgloss.AdaptiveColor{Light: "#F6EFF3", Dark: "#060407"} // text on the active cursor
	paletteRose     = lipgloss.AdaptiveColor{Light: "#C03550", Dark: "#FF718F"} // errors
	paletteSilver   = lipgloss.AdaptiveColor{Light: "#5A5058", Dark: "#D2CBD0"} // success and done rows
	paletteGold     = lipgloss.AdaptiveColor{Light: "#8A6520", Dark: "#E0C27A"} // warnings, cancelled rows, selection mark
	paletteSky      = lipgloss.AdaptiveColor{Light: "#2F5F9E", Dark: "#A9C7EE"} // titles, selection, progress, focus
	paletteMauve    = lipgloss.AdaptiveColor{Light: "#8A4E6A", Dark: "#D7A0B8"} // accents, loaded rows, dialog borders
	palettePaper    = lipgloss.AdaptiveColor{Light: "#F6EFF3", Dark: "#F6EFF3"} // text on dark bars, active tab background
	paletteMuted    = lipgloss.AdaptiveColor{Light: "#6A5A64", Dark: "#A78E9B"} // dim text
	paletteCharcoal = lipgloss.AdaptiveColor{Light: "#3A3438", Dark: "#303030"} // footer and inactive cursor background
	paletteSlate    = lipgloss.AdaptiveColor{Light: "#7A7078", Dark: "#585858"} // idle borders
)
