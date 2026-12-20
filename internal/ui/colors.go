package ui

import "github.com/charmbracelet/lipgloss"

// Fixed palette shared by every UI style. Indexed ANSI colors follow each
// terminal's theme, so the interface pins every role to these hex values to
// render identically everywhere.
const (
	paletteInk      = lipgloss.Color("#060407") // ANSI 0: text on the active cursor
	paletteRose     = lipgloss.Color("#FF718F") // ANSI 1: errors
	paletteSilver   = lipgloss.Color("#D2CBD0") // ANSI 2: success and done rows
	paletteGold     = lipgloss.Color("#E0C27A") // ANSI 3: warnings, cancelled rows, selection mark
	paletteSky      = lipgloss.Color("#A9C7EE") // ANSI 4: titles, selection, progress, focus
	paletteMauve    = lipgloss.Color("#D7A0B8") // ANSI 6: accents, loaded rows, dialog borders
	palettePaper    = lipgloss.Color("#F6EFF3") // ANSI 7/15: text on dark bars, active tab background
	paletteMuted    = lipgloss.Color("#A78E9B") // ANSI 8: dim text
	paletteCharcoal = lipgloss.Color("#303030") // ANSI 236: footer and inactive cursor background
	paletteSlate    = lipgloss.Color("#585858") // ANSI 240: idle borders
)
