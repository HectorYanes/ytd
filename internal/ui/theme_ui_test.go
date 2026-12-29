package ui

import (
	"path/filepath"
	"testing"

	"ytd/internal/store"
)

func TestNewAppliesSavedTheme(t *testing.T) {
	t.Cleanup(func() { ApplyTheme(DefaultThemeName) })

	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	if err := store.SaveSettings(settingsPath, store.Settings{Theme: "monokai"}); err != nil {
		t.Fatal(err)
	}

	_ = newModel(t, Options{SettingsPath: settingsPath})
	if got := CurrentTheme(); got != "monokai" {
		t.Fatalf("CurrentTheme() = %q, want monokai", got)
	}
	if paletteRose.Dark != "#F92672" {
		t.Fatalf("paletteRose.Dark = %q, want monokai rose", paletteRose.Dark)
	}
}

func TestSettingsThemeRowCyclesAndPersists(t *testing.T) {
	t.Cleanup(func() { ApplyTheme(DefaultThemeName) })
	ApplyTheme(DefaultThemeName)

	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	model := newModel(t, Options{SettingsPath: settingsPath})

	press(model, "f2") // settings
	// move to theme row
	for model.settings.row != settingsRowTheme {
		press(model, "down")
	}

	press(model, "enter") // cycle from default -> gentleman
	if got := CurrentTheme(); got != "gentleman" {
		t.Fatalf("after cycle CurrentTheme() = %q, want gentleman", got)
	}

	saved, warning := store.LoadSettings(settingsPath)
	if warning != "" {
		t.Fatalf("warning = %q", warning)
	}
	if saved.Theme != "gentleman" {
		t.Fatalf("saved.Theme = %q, want gentleman", saved.Theme)
	}
}
