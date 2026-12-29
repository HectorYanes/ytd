package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// SettingsVersion is the schema of the settings file.
const SettingsVersion = 1

// SubtitleMode controls how a selected subtitle is delivered.
const (
	SubtitleModeSidecar = "sidecar"
	SubtitleModeEmbed   = "embed"
)

// Settings is the user's saved configuration: where downloads go and which
// browser yt-dlp should read cookies from. Empty values mean "not chosen".
type Settings struct {
	OutDir           string `json:"outdir"`
	CookiesBrowser   string `json:"cookies_browser"`
	SubtitlesEnabled bool   `json:"subtitles_enabled"`
	SubtitleLangs    string `json:"subtitle_langs"`
	SubtitleMode     string `json:"subtitle_mode"`
	Theme            string `json:"theme"`
}

type settingsFile struct {
	Version int `json:"version"`
	Settings
}

// SettingsPath is the per-user settings file, beside the queue.
func SettingsPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(StateDir(runtime.GOOS, home, environ()), "settings.json"), nil
}

// LoadSettings reads the settings file. A missing file is simply empty; a
// corrupt one returns empty settings plus a warning the caller can log, because
// a broken settings file must never keep the app from starting.
func LoadSettings(path string) (Settings, string) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Settings{}, ""
	}
	if err != nil {
		return Settings{}, fmt.Sprintf("settings: cannot read %s: %v", path, err)
	}

	var file settingsFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return Settings{}, fmt.Sprintf("settings: ignoring unreadable %s", filepath.Base(path))
	}
	mode := file.SubtitleMode
	if mode != SubtitleModeEmbed {
		mode = SubtitleModeSidecar
	}
	theme := file.Theme
	if theme == "" {
		theme = "default"
	}
	return Settings{
		OutDir:           file.OutDir,
		CookiesBrowser:   file.CookiesBrowser,
		SubtitlesEnabled: file.SubtitlesEnabled,
		SubtitleLangs:    file.SubtitleLangs,
		SubtitleMode:     mode,
		Theme:            theme,
	}, ""
}

// SaveSettings writes the settings atomically.
func SaveSettings(path string, settings Settings) error {
	payload, err := json.MarshalIndent(settingsFile{Version: SettingsVersion, Settings: settings}, "", " ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	return writeAtomic(path, payload, ".settings-*.tmp")
}

// writeAtomic writes payload to a temporary file in the target directory and
// renames it over path, so a crash never leaves half a file behind.
func writeAtomic(path string, payload []byte, pattern string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	handle, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	name := handle.Name()
	if _, err := handle.Write(payload); err != nil {
		handle.Close()
		os.Remove(name)
		return err
	}
	if err := handle.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
