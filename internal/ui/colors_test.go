package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"ytd/internal/format"
)

// trueColorProfile forces lipgloss to emit 24-bit escapes for the test and
// restores the previous profile afterwards, so assertions never depend on the
// host terminal or NO_COLOR.
func trueColorProfile(t *testing.T) {
	t.Helper()
	previous := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(previous) })
}

type sgrColors struct {
	fg      []string
	bg      []string
	indexed bool
}

var sgrPattern = regexp.MustCompile("\x1b\\[([0-9;]*)m")

// parseSGR collects the foreground and background colors in rendered text and
// flags any terminal-indexed escape (30-37/40-47, 90-97/100-107, 38;5/48;5).
func parseSGR(text string) sgrColors {
	var out sgrColors
	for _, match := range sgrPattern.FindAllStringSubmatch(text, -1) {
		params := strings.Split(match[1], ";")
		for i := 0; i < len(params); i++ {
			code, _ := strconv.Atoi(params[i])
			switch {
			case code == 38 || code == 48:
				if i+1 >= len(params) {
					continue
				}
				mode, _ := strconv.Atoi(params[i+1])
				switch mode {
				case 5:
					if i+2 >= len(params) {
						continue
					}
					out.indexed = true
					name := "indexed:" + params[i+2]
					if code == 38 {
						out.fg = append(out.fg, name)
					} else {
						out.bg = append(out.bg, name)
					}
					i += 2
				case 2:
					if i+4 >= len(params) {
						continue
					}
					name := fmt.Sprintf("rgb:%s,%s,%s", params[i+2], params[i+3], params[i+4])
					if code == 38 {
						out.fg = append(out.fg, name)
					} else {
						out.bg = append(out.bg, name)
					}
					i += 4
				}
			case code >= 30 && code <= 37:
				out.fg = append(out.fg, fmt.Sprintf("indexed:%d", code-30))
				out.indexed = true
			case code >= 90 && code <= 97:
				out.fg = append(out.fg, fmt.Sprintf("indexed:%d", code-90+8))
				out.indexed = true
			case code >= 40 && code <= 47:
				out.bg = append(out.bg, fmt.Sprintf("indexed:%d", code-40))
				out.indexed = true
			case code >= 100 && code <= 107:
				out.bg = append(out.bg, fmt.Sprintf("indexed:%d", code-100+8))
				out.indexed = true
			}
		}
	}
	return out
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

// rgbName returns the truecolor parameters termenv emits for a hex value.
// termenv truncates its float components (for example #E0C27A renders blue as
// 121), so deriving the expectation from termenv keeps the literal palette hex
// in the test table while matching the actual rendered escape.
func rgbName(t *testing.T, hex string) string {
	t.Helper()
	sequence := termenv.RGBColor(hex).Sequence(false)
	if !strings.HasPrefix(sequence, "38;2;") {
		t.Fatalf("unexpected RGB sequence %q for %q", sequence, hex)
	}
	return "rgb:" + strings.ReplaceAll(strings.TrimPrefix(sequence, "38;2;"), ";", ",")
}

func TestUIStylesUseFixedHexPalette(t *testing.T) {
	type palette struct {
		ink, rose, silver, gold, sky, mauve, paper, muted, charcoal, slate string
	}
	variants := []struct {
		name string
		dark bool
		p    palette
	}{
		{
			name: "dark",
			dark: true,
			p: palette{
				ink:      "#060407",
				rose:     "#FF718F",
				silver:   "#D2CBD0",
				gold:     "#E0C27A",
				sky:      "#A9C7EE",
				mauve:    "#D7A0B8",
				paper:    "#F6EFF3",
				muted:    "#A78E9B",
				charcoal: "#303030",
				slate:    "#585858",
			},
		},
		{
			name: "light",
			dark: false,
			p: palette{
				ink:      "#F6EFF3",
				rose:     "#C03550",
				silver:   "#5A5058",
				gold:     "#8A6520",
				sky:      "#2F5F9E",
				mauve:    "#8A4E6A",
				paper:    "#F6EFF3",
				muted:    "#6A5A64",
				charcoal: "#3A3438",
				slate:    "#7A7078",
			},
		},
	}

	for _, v := range variants {
		t.Run(v.name, func(t *testing.T) {
			previousDark := lipgloss.HasDarkBackground()
			lipgloss.SetHasDarkBackground(v.dark)
			t.Cleanup(func() { lipgloss.SetHasDarkBackground(previousDark) })
			trueColorProfile(t)

			cases := []struct {
				name   string
				render func() string
				fg, bg string
			}{
				{"titleStyle", func() string { return titleStyle.Render("x") }, v.p.sky, ""},
				{"dimStyle", func() string { return dimStyle.Render("x") }, v.p.muted, ""},
				{"errorStyle", func() string { return errorStyle.Render("x") }, v.p.rose, ""},
				{"warnStyle", func() string { return warnStyle.Render("x") }, v.p.gold, ""},
				{"okStyle", func() string { return okStyle.Render("x") }, v.p.silver, ""},
				{"accentStyle", func() string { return accentStyle.Render("x") }, v.p.mauve, ""},
				{"selectedStyle", func() string { return selectedStyle.Render("x") }, v.p.sky, ""},
				{"progressStyle", func() string { return progressStyle.Render("x") }, v.p.sky, ""},
				{"statusLoaded", func() string { return statusStyles[format.Loaded].Render("x") }, v.p.mauve, ""},
				{"statusDownloading", func() string { return statusStyles[format.Downloading].Render("x") }, v.p.sky, ""},
				{"statusPaused", func() string { return statusStyles[format.Paused].Render("x") }, v.p.gold, ""},
				{"statusDone", func() string { return statusStyles[format.Done].Render("x") }, v.p.silver, ""},
				{"statusError", func() string { return statusStyles[format.Error].Render("x") }, v.p.rose, ""},
				{"statusCancelled", func() string { return statusStyles[format.Cancelled].Render("x") }, v.p.muted, ""},
				{"headerStyle", func() string { return headerStyle.Render("x") }, v.p.paper, v.p.sky},
				{"footerStyle", func() string { return footerStyle.Render("x") }, v.p.paper, v.p.charcoal},
				{"cursorOnStyle", func() string { return cursorOnStyle.Render("x") }, v.p.ink, v.p.sky},
				{"cursorOffStyle", func() string { return cursorOffStyle.Render("x") }, v.p.paper, v.p.charcoal},
				{"selectionMark", func() string { return selectionMark.Render("x") }, v.p.gold, ""},
				{"borderIdle", func() string { return borderIdle.Render("x") }, v.p.slate, ""},
				{"borderFocus", func() string { return borderFocus.Render("x") }, v.p.sky, ""},
				{"activeTabStyle", func() string { return activeTabStyle.Render("x") }, v.p.sky, v.p.paper},
				{"lipglossBox", func() string { return lipglossBox("x", 10) }, v.p.mauve, ""},
			}

			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					colors := parseSGR(tc.render())
					if colors.indexed {
						t.Errorf("style %s emitted a terminal-indexed color escape", tc.name)
					}
					var wantFg, wantBg []string
					if tc.fg != "" {
						wantFg = []string{rgbName(t, tc.fg)}
					}
					if tc.bg != "" {
						wantBg = []string{rgbName(t, tc.bg)}
					}
					if got := uniqueStrings(colors.fg); !slices.Equal(got, wantFg) {
						t.Errorf("style %s foreground = %v, want %v", tc.name, got, wantFg)
					}
					if got := uniqueStrings(colors.bg); !slices.Equal(got, wantBg) {
						t.Errorf("style %s background = %v, want %v", tc.name, got, wantBg)
					}
				})
			}
		})
	}
}

var colorLiteralPattern = regexp.MustCompile(`lipgloss\.Color\(\s*"([^"]*)"\s*\)`)
var adaptiveFieldPattern = regexp.MustCompile(`(?:Light|Dark):\s*"([^"]*)"`)

// TestUISourceUsesHexColorLiteralsOnly guards new non-test code under
// internal/ui from reintroducing terminal-indexed colors. The rendered test
// above pins every existing style; this scan catches a new style added later.
func TestUISourceUsesHexColorLiteralsOnly(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	dir := filepath.Dir(file)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	ansiColorPattern := regexp.MustCompile(`lipgloss\.ANSIColor\(`)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		source := string(data)
		for _, match := range colorLiteralPattern.FindAllStringSubmatch(source, -1) {
			if !strings.HasPrefix(match[1], "#") {
				t.Errorf("%s: lipgloss.Color(%q) is not a fixed hex color", name, match[1])
			}
		}
		for _, match := range adaptiveFieldPattern.FindAllStringSubmatch(source, -1) {
			if !strings.HasPrefix(match[1], "#") {
				t.Errorf("%s: adaptive color value %q is not a fixed hex color", name, match[1])
			}
		}
		if ansiColorPattern.MatchString(source) {
			t.Errorf("%s: uses lipgloss.ANSIColor, which is terminal-indexed", name)
		}
	}
}

func TestApplyThemeSwitchesRepresentativeStyles(t *testing.T) {
	t.Cleanup(func() { ApplyTheme(DefaultThemeName) })

	previousDark := lipgloss.HasDarkBackground()
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() { lipgloss.SetHasDarkBackground(previousDark) })
	trueColorProfile(t)

	ApplyTheme("gentleman")

	titleColors := parseSGR(titleStyle.Render("x"))
	if got := uniqueStrings(titleColors.fg); !slices.Equal(got, []string{rgbName(t, "#7FB4CA")}) {
		t.Errorf("gentleman titleStyle foreground = %v, want [%s]", got, rgbName(t, "#7FB4CA"))
	}

	statusColors := parseSGR(statusStyles[format.Error].Render("x"))
	if got := uniqueStrings(statusColors.fg); !slices.Equal(got, []string{rgbName(t, "#CB7C94")}) {
		t.Errorf("gentleman status error foreground = %v, want [%s]", got, rgbName(t, "#CB7C94"))
	}

	headerColors := parseSGR(headerStyle.Render("x"))
	if got := uniqueStrings(headerColors.fg); !slices.Equal(got, []string{rgbName(t, "#F3F6F9")}) {
		t.Errorf("gentleman headerStyle foreground = %v, want [%s]", got, rgbName(t, "#F3F6F9"))
	}
	if got := uniqueStrings(headerColors.bg); !slices.Equal(got, []string{rgbName(t, "#7FB4CA")}) {
		t.Errorf("gentleman headerStyle background = %v, want [%s]", got, rgbName(t, "#7FB4CA"))
	}

	ApplyTheme(DefaultThemeName)
	defaultTitle := parseSGR(titleStyle.Render("x"))
	if got := uniqueStrings(defaultTitle.fg); !slices.Equal(got, []string{rgbName(t, "#A9C7EE")}) {
		t.Errorf("default titleStyle foreground after reset = %v, want [%s]", got, rgbName(t, "#A9C7EE"))
	}
}

func TestApplyThemeUnknownFallsBackToDefault(t *testing.T) {
	t.Cleanup(func() { ApplyTheme(DefaultThemeName) })

	ApplyTheme("gentleman")
	ApplyTheme("nope-not-a-theme")

	if got := CurrentTheme(); got != DefaultThemeName {
		t.Fatalf("CurrentTheme() = %q, want %q", got, DefaultThemeName)
	}

	previousDark := lipgloss.HasDarkBackground()
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() { lipgloss.SetHasDarkBackground(previousDark) })
	trueColorProfile(t)

	titleColors := parseSGR(titleStyle.Render("x"))
	if got := uniqueStrings(titleColors.fg); !slices.Equal(got, []string{rgbName(t, "#A9C7EE")}) {
		t.Errorf("unknown theme titleStyle foreground = %v, want default [%s]", got, rgbName(t, "#A9C7EE"))
	}
}

func TestThemeNamesIncludesDefaults(t *testing.T) {
	t.Cleanup(func() { ApplyTheme(DefaultThemeName) })
	names := ThemeNames()
	for _, want := range []string{"default", "gentleman", "gentleman-cute", "monokai", "catppuccin", "kanagawa"} {
		if !slices.Contains(names, want) {
			t.Errorf("ThemeNames() missing %q: %v", want, names)
		}
	}
	if CurrentTheme() != DefaultThemeName {
		t.Errorf("CurrentTheme() = %q, want %q", CurrentTheme(), DefaultThemeName)
	}
}
