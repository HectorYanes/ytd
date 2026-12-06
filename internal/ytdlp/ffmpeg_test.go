package ytdlp

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveFFmpegOrder(t *testing.T) {
	managedDir := t.TempDir()
	exeDir := t.TempDir()
	configDir := t.TempDir()
	configFile := filepath.Join(t.TempDir(), "ffmpeg")
	for _, path := range []string{
		filepath.Join(managedDir, FFmpegName()),
		filepath.Join(exeDir, FFmpegName()),
		filepath.Join(configDir, FFmpegName()),
		configFile,
	} {
		if err := os.WriteFile(path, []byte("bin"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	lookPathMissing := func(string) (string, error) { return "", errors.New("not found") }
	lookPathFound := func(string) (string, error) { return "/usr/bin/ffmpeg", nil }
	emptyManaged := t.TempDir()

	cases := []struct {
		name     string
		override string
		lookPath func(string) (string, error)
		config   string
		managed  string
		want     string
		origin   string
	}{
		{"override wins", "/custom/ffmpeg", lookPathFound, configDir, managedDir, "/custom/ffmpeg", "YTD_FFMPEG"},
		{"path before config", "", lookPathFound, configDir, managedDir, "/usr/bin/ffmpeg", "PATH"},
		{"config directory", "", lookPathMissing, configDir, managedDir, filepath.Join(configDir, FFmpegName()), "yt-dlp config"},
		{"config file", "", lookPathMissing, configFile, managedDir, configFile, "yt-dlp config"},
		{"missing config falls through", "", lookPathMissing, filepath.Join(t.TempDir(), "nope"), managedDir, filepath.Join(managedDir, FFmpegName()), "managed"},
		{"bundle last", "", lookPathMissing, "", emptyManaged, filepath.Join(exeDir, FFmpegName()), "bundle"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveFFmpegFrom(tc.override, tc.lookPath, tc.config, tc.managed, exeDir)
			if got.Path != tc.want {
				t.Errorf("path = %q, want %q", got.Path, tc.want)
			}
			if tc.origin != "" && !strings.Contains(got.Origin, tc.origin) {
				t.Errorf("origin = %q, want it to mention %q", got.Origin, tc.origin)
			}
		})
	}

	empty := resolveFFmpegFrom("", lookPathMissing, "", t.TempDir(), t.TempDir())
	if empty.Path != "" || empty.Origin != "" {
		t.Errorf("nothing found should be empty, got %+v", empty)
	}
}

func TestExtractSevenZipEntry(t *testing.T) {
	archive := filepath.Join("testdata", "ffmpeg-fixture.7z")
	dest := filepath.Join(t.TempDir(), "ffmpeg")
	if err := extractSevenZipEntry(archive, ffmpegArchiveEntry, dest); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "ffmpeg-binary-fixture" {
		t.Errorf("content = %q", got)
	}

	if err := extractSevenZipEntry(archive, "/bin/does-not-exist", filepath.Join(t.TempDir(), "x")); err == nil {
		t.Error("a missing entry should be an error")
	}
}

func fixtureArchive(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "ffmpeg-fixture.7z"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestInstallFFmpegFromVerifiesAndExtracts(t *testing.T) {
	archive := fixtureArchive(t)
	sum := sha256.Sum256(archive)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ffmpeg.7z":
			w.Write(archive)
		case "/ffmpeg.7z.sha256":
			fmt.Fprintf(w, "%x\n", sum)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	var logs []string
	err := installFFmpegFrom(context.Background(), server.Client(), dir,
		server.URL+"/ffmpeg.7z", server.URL+"/ffmpeg.7z.sha256",
		func(line string) { logs = append(logs, line) })
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) == 0 {
		t.Error("install should report progress")
	}

	for name, want := range map[string]string{
		FFmpegName():  "ffmpeg-binary-fixture",
		FFprobeName(): "ffprobe-binary-fixture",
	} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "ffmpeg-essentials.7z.part")); !os.IsNotExist(err) {
		t.Error("the downloaded archive should be cleaned up")
	}
}

func TestInstallFFmpegFromRejectsBadChecksum(t *testing.T) {
	archive := fixtureArchive(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ffmpeg.7z":
			w.Write(archive)
		case "/ffmpeg.7z.sha256":
			other := sha256.Sum256([]byte("something else"))
			fmt.Fprintf(w, "%x\n", other)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	err := installFFmpegFrom(context.Background(), server.Client(), dir,
		server.URL+"/ffmpeg.7z", server.URL+"/ffmpeg.7z.sha256", nil)
	if !errors.Is(err, ErrChecksum) {
		t.Fatalf("error = %v, want ErrChecksum", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, FFmpegName())); !os.IsNotExist(statErr) {
		t.Error("a bad checksum must not leave a binary")
	}
}

func TestFetchPlainHashRejectsGarbage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "not a hash\n")
	}))
	defer server.Close()
	if _, err := fetchPlainHash(context.Background(), server.Client(), server.URL); err == nil {
		t.Error("garbage should not pass as a SHA-256")
	}
}

func TestRemoveManagedFFmpegOnlyRemovesManagedCopy(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("HOME", cache)

	dir, err := ManagedBinDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, FFmpegName()), []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !HasManagedFFmpeg() {
		t.Fatal("managed ffmpeg should be detected")
	}
	if err := RemoveManagedFFmpeg(); err != nil {
		t.Fatal(err)
	}
	if HasManagedFFmpeg() {
		t.Error("the managed ffmpeg should be gone")
	}
	if err := RemoveManagedFFmpeg(); err != nil {
		t.Errorf("removing an absent copy should be a no-op, got %v", err)
	}
}
