package ui

import (
	"github.com/charmbracelet/lipgloss"

	"ytd/internal/format"
)

const DefaultThemeName = "default"

type themePreset struct {
	name     string
	ink      lipgloss.AdaptiveColor
	rose     lipgloss.AdaptiveColor
	silver   lipgloss.AdaptiveColor
	gold     lipgloss.AdaptiveColor
	sky      lipgloss.AdaptiveColor
	mauve    lipgloss.AdaptiveColor
	paper    lipgloss.AdaptiveColor
	muted    lipgloss.AdaptiveColor
	charcoal lipgloss.AdaptiveColor
	slate    lipgloss.AdaptiveColor
}

var themeOrder = []string{
	DefaultThemeName,
	"gentleman",
	"gentleman-cute",
	"monokai",
	"catppuccin",
	"kanagawa",
}

var themePresets = map[string]themePreset{
	DefaultThemeName: {
		name:     DefaultThemeName,
		ink:      lipgloss.AdaptiveColor{Light: "#F6EFF3", Dark: "#060407"},
		rose:     lipgloss.AdaptiveColor{Light: "#C03550", Dark: "#FF718F"},
		silver:   lipgloss.AdaptiveColor{Light: "#5A5058", Dark: "#D2CBD0"},
		gold:     lipgloss.AdaptiveColor{Light: "#8A6520", Dark: "#E0C27A"},
		sky:      lipgloss.AdaptiveColor{Light: "#2F5F9E", Dark: "#A9C7EE"},
		mauve:    lipgloss.AdaptiveColor{Light: "#8A4E6A", Dark: "#D7A0B8"},
		paper:    lipgloss.AdaptiveColor{Light: "#F6EFF3", Dark: "#F6EFF3"},
		muted:    lipgloss.AdaptiveColor{Light: "#6A5A64", Dark: "#A78E9B"},
		charcoal: lipgloss.AdaptiveColor{Light: "#3A3438", Dark: "#303030"},
		slate:    lipgloss.AdaptiveColor{Light: "#7A7078", Dark: "#585858"},
	},
	"gentleman": {
		name:     "gentleman",
		ink:      lipgloss.AdaptiveColor{Light: "#F3F6F9", Dark: "#06080F"},
		rose:     lipgloss.AdaptiveColor{Light: "#A44A64", Dark: "#CB7C94"},
		silver:   lipgloss.AdaptiveColor{Light: "#5F7A2F", Dark: "#B7CC85"},
		gold:     lipgloss.AdaptiveColor{Light: "#8A6520", Dark: "#DEBA87"},
		sky:      lipgloss.AdaptiveColor{Light: "#2F6F8A", Dark: "#7FB4CA"},
		mauve:    lipgloss.AdaptiveColor{Light: "#5A6E96", Dark: "#A3B5D6"},
		paper:    lipgloss.AdaptiveColor{Light: "#F3F6F9", Dark: "#F3F6F9"},
		muted:    lipgloss.AdaptiveColor{Light: "#6A6F7A", Dark: "#5C6170"},
		charcoal: lipgloss.AdaptiveColor{Light: "#3A3F4E", Dark: "#313342"},
		slate:    lipgloss.AdaptiveColor{Light: "#7A808C", Dark: "#4A5060"},
	},
	"gentleman-cute": {
		name:     "gentleman-cute",
		ink:      lipgloss.AdaptiveColor{Light: "#F6EFF3", Dark: "#060407"},
		rose:     lipgloss.AdaptiveColor{Light: "#C03550", Dark: "#FF718F"},
		silver:   lipgloss.AdaptiveColor{Light: "#4E8A62", Dark: "#B4E7C7"},
		gold:     lipgloss.AdaptiveColor{Light: "#A06020", Dark: "#F2B86D"},
		sky:      lipgloss.AdaptiveColor{Light: "#B04078", Dark: "#F095C8"},
		mauve:    lipgloss.AdaptiveColor{Light: "#8A4E6A", Dark: "#D7A0B8"},
		paper:    lipgloss.AdaptiveColor{Light: "#F6EFF3", Dark: "#F6EFF3"},
		muted:    lipgloss.AdaptiveColor{Light: "#6A5A64", Dark: "#A78E9B"},
		charcoal: lipgloss.AdaptiveColor{Light: "#3A2434", Dark: "#342230"},
		slate:    lipgloss.AdaptiveColor{Light: "#7A6572", Dark: "#76616B"},
	},
	"monokai": {
		name:     "monokai",
		ink:      lipgloss.AdaptiveColor{Light: "#F8F8F2", Dark: "#272822"},
		rose:     lipgloss.AdaptiveColor{Light: "#C4004E", Dark: "#F92672"},
		silver:   lipgloss.AdaptiveColor{Light: "#5A7A10", Dark: "#A6E22E"},
		gold:     lipgloss.AdaptiveColor{Light: "#8A7A10", Dark: "#E6DB74"},
		sky:      lipgloss.AdaptiveColor{Light: "#1A7A96", Dark: "#66D9EF"},
		mauve:    lipgloss.AdaptiveColor{Light: "#6A4AB0", Dark: "#AE81FF"},
		paper:    lipgloss.AdaptiveColor{Light: "#F8F8F2", Dark: "#F8F8F2"},
		muted:    lipgloss.AdaptiveColor{Light: "#6A6658", Dark: "#88846F"},
		charcoal: lipgloss.AdaptiveColor{Light: "#4A4940", Dark: "#3E3D32"},
		slate:    lipgloss.AdaptiveColor{Light: "#7A7668", Dark: "#75715E"},
	},
	"catppuccin": {
		name:     "catppuccin",
		ink:      lipgloss.AdaptiveColor{Light: "#EFF1F5", Dark: "#1E1E2E"},
		rose:     lipgloss.AdaptiveColor{Light: "#D20F39", Dark: "#F38BA8"},
		silver:   lipgloss.AdaptiveColor{Light: "#40A02B", Dark: "#A6E3A1"},
		gold:     lipgloss.AdaptiveColor{Light: "#DF8E1D", Dark: "#F9E2AF"},
		sky:      lipgloss.AdaptiveColor{Light: "#1E66F5", Dark: "#89B4FA"},
		mauve:    lipgloss.AdaptiveColor{Light: "#8839EF", Dark: "#CBA6F7"},
		paper:    lipgloss.AdaptiveColor{Light: "#EFF1F5", Dark: "#CDD6F4"},
		muted:    lipgloss.AdaptiveColor{Light: "#6C6F85", Dark: "#A6ADC8"},
		charcoal: lipgloss.AdaptiveColor{Light: "#4C4F69", Dark: "#45475A"},
		slate:    lipgloss.AdaptiveColor{Light: "#8C8FA1", Dark: "#6C7086"},
	},
	"kanagawa": {
		name:     "kanagawa",
		ink:      lipgloss.AdaptiveColor{Light: "#F2ECBC", Dark: "#1F1F28"},
		rose:     lipgloss.AdaptiveColor{Light: "#B35B79", Dark: "#D27E99"},
		silver:   lipgloss.AdaptiveColor{Light: "#6F894E", Dark: "#98BB6C"},
		gold:     lipgloss.AdaptiveColor{Light: "#996F00", Dark: "#E6C384"},
		sky:      lipgloss.AdaptiveColor{Light: "#4D699B", Dark: "#7E9CD8"},
		mauve:    lipgloss.AdaptiveColor{Light: "#624C83", Dark: "#957FB8"},
		paper:    lipgloss.AdaptiveColor{Light: "#F2ECBC", Dark: "#DCD7BA"},
		muted:    lipgloss.AdaptiveColor{Light: "#6A6860", Dark: "#727169"},
		charcoal: lipgloss.AdaptiveColor{Light: "#545464", Dark: "#363646"},
		slate:    lipgloss.AdaptiveColor{Light: "#7A7A8A", Dark: "#54546D"},
	},
}

var currentThemeName = DefaultThemeName

// ApplyTheme reassigns the UI palette and rebuilds all derived styles so the
// change renders immediately. Unknown names fall back to the default theme.
func ApplyTheme(name string) {
	preset, ok := themePresets[name]
	if !ok {
		preset = themePresets[DefaultThemeName]
		name = DefaultThemeName
	}
	currentThemeName = name

	paletteInk = preset.ink
	paletteRose = preset.rose
	paletteSilver = preset.silver
	paletteGold = preset.gold
	paletteSky = preset.sky
	paletteMauve = preset.mauve
	palettePaper = preset.paper
	paletteMuted = preset.muted
	paletteCharcoal = preset.charcoal
	paletteSlate = preset.slate

	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(paletteSky)
	dimStyle = lipgloss.NewStyle().Faint(true).Foreground(paletteMuted)
	errorStyle = lipgloss.NewStyle().Foreground(paletteRose)
	warnStyle = lipgloss.NewStyle().Foreground(paletteGold)
	okStyle = lipgloss.NewStyle().Foreground(paletteSilver)
	accentStyle = lipgloss.NewStyle().Foreground(paletteMauve)
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(paletteSky)
	progressStyle = lipgloss.NewStyle().Foreground(paletteSky)

	statusStyles = map[format.Status]lipgloss.Style{
		format.Loaded:      lipgloss.NewStyle().Foreground(paletteMauve),
		format.Downloading: lipgloss.NewStyle().Foreground(paletteSky),
		format.Paused:      lipgloss.NewStyle().Foreground(paletteGold),
		format.Done:        lipgloss.NewStyle().Foreground(paletteSilver),
		format.Error:       lipgloss.NewStyle().Foreground(paletteRose),
		format.Cancelled:   lipgloss.NewStyle().Foreground(paletteMuted),
	}

	headerStyle = lipgloss.NewStyle().Background(paletteSky).Foreground(palettePaper).Bold(true)
	footerStyle = lipgloss.NewStyle().Background(paletteCharcoal).Foreground(palettePaper)
	cursorOnStyle = lipgloss.NewStyle().Background(paletteSky).Foreground(paletteInk).Bold(true)
	cursorOffStyle = lipgloss.NewStyle().Background(paletteCharcoal).Foreground(palettePaper).Bold(true)
	selectionMark = lipgloss.NewStyle().Foreground(paletteGold).Bold(true)
	borderIdle = lipgloss.NewStyle().Foreground(paletteSlate)
	borderFocus = lipgloss.NewStyle().Foreground(paletteSky).Bold(true)
	activeTabStyle = lipgloss.NewStyle().Background(palettePaper).Foreground(paletteSky).Bold(true)
}

// CurrentTheme reports the active theme name.
func CurrentTheme() string {
	return currentThemeName
}

// ThemeNames returns the supported theme names in stable order.
func ThemeNames() []string {
	names := make([]string, len(themeOrder))
	copy(names, themeOrder)
	return names
}
