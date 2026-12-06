package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReleaseTargetsCoverTheReleasePlatforms(t *testing.T) {
	want := map[string]bool{
		"linux/amd64":   true,
		"linux/arm64":   true,
		"windows/amd64": true,
		"windows/arm64": true,
	}
	targets := releaseTargets()
	if len(targets) != len(want) {
		t.Fatalf("got %d targets, want %d", len(targets), len(want))
	}
	for _, candidate := range targets {
		key := candidate.goos + "/" + candidate.goarch
		if !want[key] {
			t.Errorf("unexpected target %s", key)
		}
		delete(want, key)

		// Resolve and RuntimeDirs look for these exact names beside ytd.
		if candidate.goos == "windows" {
			if candidate.ytdlpName != "yt-dlp.exe" || candidate.denoName != "deno.exe" {
				t.Errorf("%s: bundled names are %q/%q, want yt-dlp.exe/deno.exe",
					key, candidate.ytdlpName, candidate.denoName)
			}
			continue
		}
		if candidate.ytdlpName != "yt-dlp" || candidate.denoName != "deno" {
			t.Errorf("%s: bundled names are %q/%q, want yt-dlp/deno",
				key, candidate.ytdlpName, candidate.denoName)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing targets: %v", want)
	}
}

func TestWriteBundleKeepsNamesContentAndMode(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "ytd")
	second := filepath.Join(dir, "yt-dlp")
	for path, body := range map[string]string{first: "ytd bytes", second: "yt-dlp bytes"} {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	out := filepath.Join(dir, "bundle.zip")
	files := []bundleFile{{name: "ytd", path: first}, {name: "yt-dlp", path: second}}
	if err := writeBundle(out, files); err != nil {
		t.Fatal(err)
	}

	reader, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if len(reader.File) != 2 {
		t.Fatalf("got %d entries, want 2", len(reader.File))
	}
	want := map[string]string{"ytd": "ytd bytes", "yt-dlp": "yt-dlp bytes"}
	for _, entry := range reader.File {
		body, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(body)
		body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if string(content) != want[entry.Name] {
			t.Errorf("%s holds %q, want %q", entry.Name, content, want[entry.Name])
		}
		if entry.Mode()&0o111 == 0 {
			t.Errorf("%s lost its executable bit: %v", entry.Name, entry.Mode())
		}
		delete(want, entry.Name)
	}
	if len(want) != 0 {
		t.Errorf("missing entries: %v", want)
	}
}

func TestBundleRefusesWithoutTheYtdBinary(t *testing.T) {
	dir := t.TempDir()
	err := bundle(t.Context(), nil, dir, filepath.Join(dir, "assets"),
		releaseTargets()[0], false)
	if err == nil {
		t.Fatal("bundle should refuse when the ytd binary is missing")
	}
	if _, statErr := os.Stat(filepath.Join(dir, "ytd-linux-amd64-bundle.zip")); statErr == nil {
		t.Error("a refused bundle left an archive behind")
	}
}
