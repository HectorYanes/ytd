package ytdlp

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ytd/internal/format"
)

func TestParseProgressLine(t *testing.T) {
	got := ParseProgress("[download]  45.2% of  1.32GiB at    2.10MiB/s ETA 00:12")
	if got == nil {
		t.Fatal("expected a progress line")
	}
	if got.Percent != 45.2 || got.Size != "1.32GiB" || got.Speed != "2.10MiB/s" || got.ETA != "00:12" {
		t.Errorf("parsed %+v", got)
	}
}

func TestParseProgressFinishedVariant(t *testing.T) {
	got := ParseProgress("[download] 100% of    9.80MiB in 00:00:08 at 1.18MiB/s")
	if got == nil {
		t.Fatal("expected a progress line")
	}
	if got.Percent != 100 || got.Size != "9.80MiB" || got.Speed != "1.18MiB/s" || got.ETA != "" {
		t.Errorf("parsed %+v", got)
	}
}

func TestParseProgressIgnoresOtherLines(t *testing.T) {
	for _, line := range []string{
		"[download] Destination: /tmp/a.mp4",
		`[Merger] Merging formats into "/tmp/a.mp4"`,
		"",
		"ERROR: [youtube] x: Video unavailable",
	} {
		if got := ParseProgress(line); got != nil {
			t.Errorf("ParseProgress(%q) = %+v, want nil", line, got)
		}
	}
}

func TestParseProgressFragmentLine(t *testing.T) {
	got := ParseProgress("[download]   0.1% of ~  10.00MiB at    2.00MiB/s ETA 00:05 (frag 1/200)")
	if got == nil {
		t.Fatal("expected a progress line")
	}
	if got.Percent != 0.1 || got.Size != "10.00MiB" || got.Speed != "2.00MiB/s" || got.ETA != "00:05" {
		t.Errorf("parsed %+v", got)
	}
	if got.PartCurrent != 1 || got.PartTotal != 200 {
		t.Errorf("parts = %d/%d, want 1/200", got.PartCurrent, got.PartTotal)
	}
}

func TestConfigCandidatesPerPlatform(t *testing.T) {
	home := "/home/u"
	linux := ConfigCandidates("linux", home, map[string]string{})
	if linux[0] != "/home/u/.config/yt-dlp/config" {
		t.Errorf("linux first candidate = %q", linux[0])
	}
	xdg := ConfigCandidates("linux", home, map[string]string{"XDG_CONFIG_HOME": "/xdg"})
	if xdg[0] != "/xdg/yt-dlp/config" {
		t.Errorf("xdg candidate = %q", xdg[0])
	}
	windows := ConfigCandidates("windows", `C:\Users\u`, map[string]string{"APPDATA": `C:\Users\u\AppData\Roaming`})
	if !strings.Contains(windows[0], "yt-dlp") || !strings.HasSuffix(windows[0], "config") {
		t.Errorf("windows candidates = %v", windows)
	}
	if len(windows) < 3 {
		t.Errorf("windows should check APPDATA and the home fallback: %v", windows)
	}
	darwin := ConfigCandidates("darwin", home, map[string]string{})
	if !strings.Contains(darwin[0], "Application Support") {
		t.Errorf("darwin candidate = %q", darwin[0])
	}
}

func TestParseMergeFormatVariants(t *testing.T) {
	cases := map[string]string{
		"--merge-output-format mp4":  "mp4",
		"--merge-output-format=mkv":  "mkv",
		"  --remux-video webm  ":     "webm",
		"--merge-output-format\nMP4": "mp4",
		"--format bv*+ba/b":          "",
		"":                           "",
	}
	for text, want := range cases {
		if got := ParseMergeFormat(text); got != want {
			t.Errorf("ParseMergeFormat(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestParsePostProcessingVariants(t *testing.T) {
	cases := map[string]bool{
		"--embed-metadata":   true,
		"--add-metadata":     true,
		"--embed-thumbnail":  true,
		"--embed-subs":       true,
		"--embed-chapters":   true,
		"--fixup force":      true,
		"--fixup never":      false,
		"--remux-video mp4":  true,
		"--recode-video mp4": true,
		"--extract-audio":    true,
		"-x":                 true,
		"--postprocessor-args=-movflags +faststart": true,
		"--exec echo done":                          true,
		"--sponsorblock-remove all":                 true,
		"--convert-thumbnails jpg":                  true,
		"--parse-metadata %(title)s":                true,
		"--no-embed-metadata":                       false,
		"--no-add-metadata":                         false,
		"# --embed-metadata":                        false,
		"--merge-output-format mp4":                 false,
		"--format bv*+ba/b":                         false,
		"":                                          false,
	}
	for text, want := range cases {
		if got := ParsePostProcessing(text); got != want {
			t.Errorf("ParsePostProcessing(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestParseFFmpegLocationVariants(t *testing.T) {
	cases := map[string]string{
		"--ffmpeg-location /opt/ffmpeg/bin":    "/opt/ffmpeg/bin",
		"--ffmpeg-location=/usr/bin/ffmpeg":    "/usr/bin/ffmpeg",
		`--ffmpeg-location "/opt/my ffmpeg"`:   "/opt/my ffmpeg",
		"  --ffmpeg-location\n/home/u/tools  ": "/home/u/tools",
		"--format bv*+ba/b":                    "",
		"":                                     "",
	}
	for text, want := range cases {
		if got := ParseFFmpegLocation(text); got != want {
			t.Errorf("ParseFFmpegLocation(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestDetectMergeFormatReadsConfig(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "yt-dlp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "config")
	content := "--embed-metadata\n--merge-output-format mp4\n--ffmpeg-location /opt/ffmpeg/bin\n"
	if err := os.WriteFile(config, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	if got := DetectMergeFormat("linux", home, env); got != "mp4" {
		t.Errorf("merge format = %q, want mp4", got)
	}
	if got := DetectFFmpegLocation("linux", home, env); got != "/opt/ffmpeg/bin" {
		t.Errorf("ffmpeg location = %q, want /opt/ffmpeg/bin", got)
	}
	if got := DetectMergeFormat("linux", t.TempDir(), env); got != "" {
		t.Errorf("missing config should yield empty, got %q", got)
	}
}

func TestDecodeInfoRejectsJunk(t *testing.T) {
	if _, _, err := DecodeInfo("null", "ERROR: [youtube] x: This video is unavailable", 1); err == nil ||
		!strings.Contains(err.Error(), "unavailable") {
		t.Errorf("null payload: err = %v, want the error tail", err)
	}
	if _, _, err := DecodeInfo("", "", 2); err == nil || !strings.Contains(err.Error(), "2") {
		t.Errorf("empty payload: err = %v", err)
	}
	if _, _, err := DecodeInfo("not json", "", 0); err == nil {
		t.Error("garbage payload should fail")
	}
	info, formats, err := DecodeInfo(`{"_type":"video","title":"x"}`, "", 0)
	if err != nil || info.Type != "video" || len(formats) != 0 {
		t.Errorf("valid payload: info=%+v formats=%v err=%v", info, formats, err)
	}
}

func TestAnalyzeAndDownloadCommandShapes(t *testing.T) {
	analyze := AnalyzeCommand([]string{"yt-dlp"}, "URL", true)
	if strings.Join(analyze, " ") != "yt-dlp -J --no-warnings --flat-playlist --no-playlist URL" {
		t.Errorf("analyze command = %v", analyze)
	}
	plain := AnalyzeCommand([]string{"yt-dlp"}, "URL", false)
	if strings.Join(plain, " ") != "yt-dlp -J --no-warnings --no-playlist URL" {
		t.Errorf("flat-less command = %v", plain)
	}

	job := format.NewJob(1, "URL")
	job.VideoID, job.AudioID = "299", "140"
	got := DownloadCommand([]string{"yt-dlp"}, *job, "/out", SubtitleConfig{})
	if strings.Join(got, " ") != "yt-dlp -f 299+140 -P home:/out --newline URL" {
		t.Errorf("download command = %v", got)
	}
	auto := DownloadCommand([]string{"yt-dlp"}, *format.NewJob(1, "URL"), "/out", SubtitleConfig{})
	if strings.Join(auto, " ") != "yt-dlp -P home:/out --newline URL" {
		t.Errorf("auto download command must not pass -f: %v", auto)
	}
}

func TestResolveOrder(t *testing.T) {
	binDir := t.TempDir()
	t.Setenv("YTD_YTDLP", "/custom/yt-dlp")
	resolution, err := Resolve()
	if err != nil || resolution.Prefix[0] != "/custom/yt-dlp" ||
		!strings.HasPrefix(resolution.Origin, "YTD_YTDLP=") {
		t.Errorf("override: %+v err=%v", resolution, err)
	}
	t.Setenv("YTD_YTDLP", "")

	fake := filepath.Join(binDir, "yt-dlp")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	resolution, err = Resolve()
	if err != nil || resolution.Prefix[0] != fake || !strings.HasPrefix(resolution.Origin, "PATH") {
		t.Errorf("PATH: %+v err=%v", resolution, err)
	}

	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("PATH", t.TempDir())
	managedDir := filepath.Join(cache, "ytd", "bin")
	if err := os.MkdirAll(managedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	managed := filepath.Join(managedDir, YtdlpName())
	if err := os.WriteFile(managed, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	resolution, err = Resolve()
	if err != nil || resolution.Prefix[0] != managed || !strings.HasPrefix(resolution.Origin, "managed") {
		t.Errorf("managed: %+v err=%v", resolution, err)
	}

	if err := os.Remove(managed); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(); err == nil || !strings.Contains(err.Error(), "yt-dlp not found") {
		t.Errorf("missing everywhere: err = %v", err)
	}
}

func TestResolveUsesBundleAndLetsManagedWin(t *testing.T) {
	notFound := func(string) (string, error) { return "", os.ErrNotExist }
	exeDir := t.TempDir()
	bundle := filepath.Join(exeDir, YtdlpName())
	if err := os.WriteFile(bundle, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	managedDir := t.TempDir()

	resolution, err := resolveFrom("", exeDir, managedDir, notFound)
	if err != nil || resolution.Prefix[0] != bundle || !strings.HasPrefix(resolution.Origin, "bundle") {
		t.Fatalf("bundle: %+v err=%v", resolution, err)
	}

	managed := filepath.Join(managedDir, YtdlpName())
	if err := os.WriteFile(managed, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	resolution, err = resolveFrom("", exeDir, managedDir, notFound)
	if err != nil || resolution.Prefix[0] != managed || !strings.HasPrefix(resolution.Origin, "managed") {
		t.Fatalf("managed must win so --update upgrades a bundle: %+v err=%v", resolution, err)
	}
}

func TestDenoRuntimePrefersPathThenExtraDirs(t *testing.T) {
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	if got := DenoRuntime(nil); got != "" {
		t.Errorf("DenoRuntime with empty PATH = %q", got)
	}
	extra := t.TempDir()
	deno := filepath.Join(extra, DenoName())
	if err := os.WriteFile(deno, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := DenoRuntime([]string{extra}); got != deno {
		t.Errorf("DenoRuntime(extra) = %q, want %q", got, deno)
	}
}

func TestDenoRuntimeIgnoresRuntimesYtDlpDoesNotEnable(t *testing.T) {
	pathDir := t.TempDir()
	for _, name := range []string{"node", "bun", "qjs"} {
		if err := os.WriteFile(filepath.Join(pathDir, name+ExeSuffix()), []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", pathDir)
	if got := DenoRuntime(nil); got != "" {
		t.Errorf("DenoRuntime = %q, but yt-dlp only enables deno by default", got)
	}
}

func TestChildEnvPrependsManagedBinDir(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	env := ChildEnv([]string{"/extra"})
	var path string
	for _, entry := range env {
		if strings.HasPrefix(entry, "PATH=") {
			path = strings.TrimPrefix(entry, "PATH=")
		}
	}
	want := filepath.Join(cache, "ytd", "bin")
	if !strings.HasPrefix(path, "/extra"+string(os.PathListSeparator)+want) {
		t.Errorf("child PATH = %q, want it to start with /extra and %q", path, want)
	}
}

func TestDoctorRendersMissingPieces(t *testing.T) {
	report := Doctor{Version: "9.9", Ytdlp: "missing", JSRuntime: "", OutDir: "/out"}
	text := strings.Join(report.Lines(), "\n")
	if !strings.Contains(text, "yt-dlp     missing") {
		t.Errorf("missing yt-dlp not reported:\n%s", text)
	}
	if !strings.Contains(text, "optional") {
		t.Errorf("missing ffmpeg not reported as optional:\n%s", text)
	}
	if !strings.Contains(text, "js runtime none") {
		t.Errorf("missing runtime not reported:\n%s", text)
	}
	if report.OK() {
		t.Error("report should not be OK without yt-dlp and ffmpeg")
	}
}

// ---------------------------------------------------------------------------
// verified downloads
// ---------------------------------------------------------------------------

func TestDownloadVerifiedAcceptsMatchingChecksum(t *testing.T) {
	payload := []byte("binary")
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/yt-dlp":
			w.Write(payload)
		case "/SHA2-256SUMS":
			fmt.Fprintf(w, "%s  yt-dlp\n", hex.EncodeToString(sum[:]))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dest := filepath.Join(t.TempDir(), "yt-dlp")
	if err := DownloadVerified(context.Background(), server.Client(),
		server.URL+"/yt-dlp", server.URL+"/SHA2-256SUMS", dest); err != nil {
		t.Fatalf("download: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, payload) {
		t.Errorf("content = %q err=%v", got, err)
	}
}

func TestDownloadVerifiedRejectsWrongChecksum(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/yt-dlp":
			w.Write([]byte("tampered"))
		case "/SHA2-256SUMS":
			fmt.Fprintf(w, "%s  yt-dlp\n", strings.Repeat("0", 64))
		}
	}))
	defer server.Close()

	dest := filepath.Join(t.TempDir(), "yt-dlp")
	err := DownloadVerified(context.Background(), server.Client(),
		server.URL+"/yt-dlp", server.URL+"/SHA2-256SUMS", dest)
	if err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("err = %v, want a checksum failure", err)
	}
	if _, statErr := os.Stat(dest); statErr == nil {
		t.Error("a rejected download must not be left in place")
	}
}

func TestDownloadZipEntryVerifiedExtractsBinary(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	entry, err := writer.Create("deno")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("deno-binary")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(archive.Bytes())

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/deno-x86_64-unknown-linux-gnu.zip":
			w.Write(archive.Bytes())
		case "/deno-x86_64-unknown-linux-gnu.zip.sha256sum":
			fmt.Fprintf(w, "%s  deno-x86_64-unknown-linux-gnu.zip\n", hex.EncodeToString(sum[:]))
		}
	}))
	defer server.Close()

	dest := filepath.Join(t.TempDir(), "deno")
	if err := DownloadZipEntryVerified(context.Background(), server.Client(),
		server.URL+"/deno-x86_64-unknown-linux-gnu.zip",
		server.URL+"/deno-x86_64-unknown-linux-gnu.zip.sha256sum",
		"deno", dest); err != nil {
		t.Fatalf("download: %v", err)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o100 == 0 {
		t.Errorf("extracted binary is not executable: %v", info.Mode())
	}
	data, _ := os.ReadFile(dest)
	if string(data) != "deno-binary" {
		t.Errorf("content = %q", data)
	}
}

// ---------------------------------------------------------------------------
// download pool
// ---------------------------------------------------------------------------

type fakeProc struct {
	reader  io.Reader
	waitErr error
}

func (p *fakeProc) Read(buffer []byte) (int, error) { return p.reader.Read(buffer) }
func (p *fakeProc) Wait() error                     { return p.waitErr }
func (p *fakeProc) Kill() error                     { return nil }

func staticSpawn(lines []string, waitErr error) SpawnFunc {
	return func(ctx context.Context, cmd, env []string) (Proc, error) {
		return &fakeProc{reader: strings.NewReader(strings.Join(lines, "\n") + "\n"), waitErr: waitErr}, nil
	}
}

// stagingDirFrom reads the directory yt-dlp is told to write into.
func stagingDirFrom(cmd []string) (string, bool) {
	for index, arg := range cmd {
		if arg != "-P" || index+1 >= len(cmd) {
			continue
		}
		return strings.CutPrefix(cmd[index+1], "home:")
	}
	return "", false
}

// dirNames lists a directory without touching *testing.T, so the fake spawns
// (which run on the manager goroutine) can report problems as errors.
func dirNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names, nil
}

// writeReportedFiles creates the files the given yt-dlp lines say were written,
// so the staging step has real bytes to copy.
func writeReportedFiles(lines []string) error {
	for _, line := range lines {
		for _, path := range []string{destinationPath(line), alreadyDownloadedPath(line), mergedPath(line)} {
			if path == "" {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte("payload "+filepath.Base(path)), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

// stagedSpawn answers a download the way yt-dlp does: it writes the files its
// lines name inside the staging directory ytd passed through -P home:.
func stagedSpawn(lines func(dir string) []string, waitErr error) SpawnFunc {
	return func(ctx context.Context, cmd, env []string) (Proc, error) {
		dir, ok := stagingDirFrom(cmd)
		if !ok {
			return nil, fmt.Errorf("command has no -P home:<dir>: %v", cmd)
		}
		body := lines(dir)
		if err := writeReportedFiles(body); err != nil {
			return nil, err
		}
		return &fakeProc{reader: strings.NewReader(strings.Join(body, "\n") + "\n"), waitErr: waitErr}, nil
	}
}

// newStagingManager builds a pool whose staging root is a temp dir, so no test
// ever writes to the real user state directory.
func newStagingManager(t *testing.T, outDir string, maxConcurrent int, onUpdate func(format.Job)) *Manager {
	t.Helper()
	manager := NewManager(outDir, maxConcurrent, onUpdate)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	return manager
}

func TestManagerStagesTheDownloadThenCopiesItToTheOutputDir(t *testing.T) {
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	staging := manager.StagingRoot
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		dir, ok := stagingDirFrom(cmd)
		if !ok {
			return nil, fmt.Errorf("command has no -P home:<dir>: %v", cmd)
		}
		if dir == outDir {
			return nil, fmt.Errorf("yt-dlp was pointed at the output directory")
		}
		if names, err := dirNames(outDir); err != nil {
			return nil, err
		} else if len(names) != 0 {
			return nil, fmt.Errorf("the output dir already holds %v before the download finished", names)
		}
		body := []string{
			"[download] Destination: " + filepath.Join(dir, "a.mp4"),
			"[download]  50.0% of 1MiB at 1MiB/s ETA 00:01",
			"[download] 100% of 1MiB in 00:00:01 at 1MiB/s",
		}
		if err := writeReportedFiles(body); err != nil {
			return nil, err
		}
		return &fakeProc{reader: strings.NewReader(strings.Join(body, "\n") + "\n")}, nil
	}

	manager.Submit(*format.NewJob(1, "URL"))
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Done || final.Percent != 100 {
		t.Fatalf("final = %+v", final)
	}
	wantPath := filepath.Join(outDir, "a.mp4")
	if final.Path != wantPath {
		t.Errorf("path = %q, want %q", final.Path, wantPath)
	}
	if content, err := os.ReadFile(wantPath); err != nil || string(content) != "payload a.mp4" {
		t.Errorf("output file = %q err=%v", content, err)
	}
	if names, err := dirNames(outDir); err != nil || len(names) != 1 || names[0] != "a.mp4" {
		t.Errorf("output dir = %v err=%v, want only the finished file", names, err)
	}
	if _, err := os.Stat(filepath.Join(staging, "1")); !os.IsNotExist(err) {
		t.Errorf("the staging dir survived the copy: %v", err)
	}
}

func TestManagerKeepsTheStagedSubdirectoryInTheOutputDir(t *testing.T) {
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	manager.Spawn = stagedSpawn(func(dir string) []string {
		return []string{"[download] Destination: " + filepath.Join(dir, "channel", "a.mp4")}
	}, nil)

	manager.Submit(*format.NewJob(1, "URL"))
	manager.Wait()

	wantPath := filepath.Join(outDir, "channel", "a.mp4")
	final, _ := manager.Snapshot(1)
	if final.Status != format.Done || final.Path != wantPath {
		t.Fatalf("final = %+v, want %q", final, wantPath)
	}
	if _, err := os.Stat(wantPath); err != nil {
		t.Errorf("output file: %v", err)
	}
}

func TestManagerCopyFailureMarksTheRowAndLeavesNoTempFile(t *testing.T) {
	parent := t.TempDir()
	blocked := filepath.Join(parent, "output")
	if err := os.WriteFile(blocked, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	manager := newStagingManager(t, blocked, 1, nil)
	manager.Spawn = stagedSpawn(func(dir string) []string {
		return []string{"[download] Destination: " + filepath.Join(dir, "a.mp4")}
	}, nil)

	manager.Submit(*format.NewJob(1, "URL"))
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Error || final.Error == "" {
		t.Fatalf("final = %+v, want a copy failure", final)
	}
	if content, err := os.ReadFile(blocked); err != nil || string(content) != "keep" {
		t.Errorf("the output path was touched: %q err=%v", content, err)
	}
	if names, err := dirNames(parent); err != nil || len(names) != 1 || names[0] != "output" {
		t.Errorf("temp files left behind: %v err=%v", names, err)
	}
}

func TestManagerCancelRemovesTheStagingDirAndLeavesTheOutputDirEmpty(t *testing.T) {
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	started := make(chan struct{})
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		dir, ok := stagingDirFrom(cmd)
		if !ok {
			return nil, fmt.Errorf("command has no -P home:<dir>: %v", cmd)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.mp4.part"), []byte("partial"), 0o644); err != nil {
			return nil, err
		}
		return &blockingProc{ctx: ctx, started: started}, nil
	}

	manager.Submit(*format.NewJob(1, "URL"))
	<-started
	if !manager.Cancel(1) {
		t.Fatal("Cancel should report a running job")
	}
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Cancelled {
		t.Errorf("status = %q, want cancelled", final.Status)
	}
	if names, err := dirNames(outDir); err != nil || len(names) != 0 {
		t.Errorf("the output dir got partial files: %v err=%v", names, err)
	}
	if _, err := os.Stat(filepath.Join(manager.StagingRoot, "1")); !os.IsNotExist(err) {
		t.Errorf("the staging dir survived the cancel: %v", err)
	}
}

func TestManagerFailureRemovesStagingAndLeavesTheOutputDirEmpty(t *testing.T) {
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		dir, ok := stagingDirFrom(cmd)
		if !ok {
			return nil, fmt.Errorf("command has no -P home:<dir>: %v", cmd)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.mp4.part"), []byte("partial"), 0o644); err != nil {
			return nil, err
		}
		return &fakeProc{reader: strings.NewReader("ERROR: boom\n"), waitErr: fmt.Errorf("exit status 1")}, nil
	}

	manager.Submit(*format.NewJob(1, "URL"))
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Error {
		t.Fatalf("status = %q, want error", final.Status)
	}
	if names, err := dirNames(outDir); err != nil || len(names) != 0 {
		t.Errorf("the output dir got partial files: %v err=%v", names, err)
	}
	if _, err := os.Stat(filepath.Join(manager.StagingRoot, "1")); !os.IsNotExist(err) {
		t.Errorf("the staging dir survived the failure: %v", err)
	}
}

func TestManagerResumesInsideTheExistingStagingDir(t *testing.T) {
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	staged := filepath.Join(manager.StagingRoot, "1", "a.mp4")
	if err := os.MkdirAll(filepath.Dir(staged), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("already here"), 0o644); err != nil {
		t.Fatal(err)
	}
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		dir, ok := stagingDirFrom(cmd)
		if !ok {
			return nil, fmt.Errorf("command has no -P home:<dir>: %v", cmd)
		}
		if dir != filepath.Dir(staged) {
			return nil, fmt.Errorf("staging dir = %q, want %q", dir, filepath.Dir(staged))
		}
		if _, err := os.Stat(staged); err != nil {
			return nil, fmt.Errorf("the staged file was wiped at job start: %w", err)
		}
		return &fakeProc{reader: strings.NewReader("[download] " + staged + " has already been downloaded\n")}, nil
	}

	manager.Submit(*format.NewJob(1, "URL"))
	manager.Wait()

	wantPath := filepath.Join(outDir, "a.mp4")
	final, _ := manager.Snapshot(1)
	if final.Status != format.Done || final.Path != wantPath {
		t.Fatalf("final = %+v, want %q", final, wantPath)
	}
	if content, err := os.ReadFile(wantPath); err != nil || string(content) != "already here" {
		t.Errorf("output file = %q err=%v", content, err)
	}
	if _, err := os.Stat(filepath.Join(manager.StagingRoot, "1")); !os.IsNotExist(err) {
		t.Errorf("the staging dir survived the copy: %v", err)
	}
}

func TestManagerRefusesToCopyAFileStagedOutsideTheStagingDir(t *testing.T) {
	outDir := t.TempDir()
	elsewhere := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		path := filepath.Join(elsewhere, "a.mp4")
		if err := os.WriteFile(path, []byte("foreign"), 0o644); err != nil {
			return nil, err
		}
		return &fakeProc{reader: strings.NewReader("[download] Destination: " + path + "\n")}, nil
	}

	manager.Submit(*format.NewJob(1, "URL"))
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Error {
		t.Fatalf("status = %q, want error", final.Status)
	}
	if names, err := dirNames(outDir); err != nil || len(names) != 0 {
		t.Errorf("a file outside the staging dir reached the output dir: %v err=%v", names, err)
	}
}

func TestManagerRemoveNeverStartsAQueuedJob(t *testing.T) {
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	started := make(chan struct{})
	var mu sync.Mutex
	var commands [][]string
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		mu.Lock()
		commands = append(commands, append([]string{}, cmd...))
		index := len(commands)
		mu.Unlock()
		if index == 1 {
			return &blockingProc{ctx: ctx, started: started}, nil
		}
		return &fakeProc{reader: strings.NewReader("")}, nil
	}

	manager.Submit(*format.NewJob(1, "https://example.test/first"))
	<-started
	manager.Submit(*format.NewJob(2, "https://example.test/second"))
	manager.Remove(2)
	manager.Cancel(1)
	manager.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(commands) != 1 {
		t.Fatalf("spawned %d processes, want only the first job: %v", len(commands), commands)
	}
	if _, ok := manager.Snapshot(2); ok {
		t.Error("the removed job is still tracked")
	}
	if _, err := os.Stat(filepath.Join(manager.StagingRoot, "2")); !os.IsNotExist(err) {
		t.Errorf("the removed job kept its staging dir: %v", err)
	}
}

func TestManagerCancelQueuedJobNeverStartsIt(t *testing.T) {
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	started := make(chan struct{})
	var mu sync.Mutex
	var commands [][]string
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		mu.Lock()
		commands = append(commands, append([]string{}, cmd...))
		index := len(commands)
		mu.Unlock()
		if index == 1 {
			return &blockingProc{ctx: ctx, started: started}, nil
		}
		return &fakeProc{reader: strings.NewReader("")}, nil
	}

	manager.Submit(*format.NewJob(1, "https://example.test/first"))
	<-started
	manager.Submit(*format.NewJob(2, "https://example.test/second"))
	if !manager.Cancel(2) {
		t.Fatal("Cancel should report the queued job")
	}
	manager.Cancel(1)
	manager.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(commands) != 1 {
		t.Fatalf("spawned %d processes, want only the first job: %v", len(commands), commands)
	}
	if _, err := os.Stat(filepath.Join(manager.StagingRoot, "2")); !os.IsNotExist(err) {
		t.Errorf("the cancelled queued job kept its staging dir: %v", err)
	}
}

func TestManagerReplaceRunsTheNewSelectionAfterTheOldProcessExits(t *testing.T) {
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	started := make(chan struct{})
	var mu sync.Mutex
	var commands [][]string
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		mu.Lock()
		commands = append(commands, append([]string{}, cmd...))
		index := len(commands)
		mu.Unlock()
		if index == 1 {
			return &blockingProc{ctx: ctx, started: started}, nil
		}
		dir, ok := stagingDirFrom(cmd)
		if !ok {
			return nil, fmt.Errorf("command has no -P home:<dir>: %v", cmd)
		}
		body := []string{
			"[download] Destination: " + filepath.Join(dir, "b.mp4"),
			"[download] 100% of 1MiB in 00:00:01 at 1MiB/s",
		}
		if err := writeReportedFiles(body); err != nil {
			return nil, err
		}
		return &fakeProc{reader: strings.NewReader(strings.Join(body, "\n") + "\n")}, nil
	}

	job := *format.NewJob(1, "URL")
	job.VideoID = "137"
	manager.Submit(job)
	<-started
	job.VideoID = "399"
	if !manager.Replace(job) {
		t.Fatal("Replace should accept the new row")
	}
	manager.Wait()

	mu.Lock()
	defer mu.Unlock()
	if len(commands) != 2 {
		t.Fatalf("spawned %d processes, want 2: %v", len(commands), commands)
	}
	if first := strings.Join(commands[0], " "); !strings.Contains(first, "-f 137") {
		t.Errorf("first command = %v", commands[0])
	}
	if second := strings.Join(commands[1], " "); !strings.Contains(second, "-f 399") {
		t.Errorf("the new selection never ran: %v", commands[1])
	}
	final, _ := manager.Snapshot(1)
	if final.Status != format.Done || final.Path != filepath.Join(outDir, "b.mp4") {
		t.Errorf("final = %+v", final)
	}
}

func recorder() (func(format.Job), func() []format.Job) {
	var mu sync.Mutex
	var updates []format.Job
	return func(job format.Job) {
			mu.Lock()
			updates = append(updates, job)
			mu.Unlock()
		}, func() []format.Job {
			mu.Lock()
			defer mu.Unlock()
			out := make([]format.Job, len(updates))
			copy(out, updates)
			return out
		}
}

func TestManagerReportsProgressThenDone(t *testing.T) {
	onUpdate, updates := recorder()
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, onUpdate)
	manager.Spawn = stagedSpawn(func(dir string) []string {
		return []string{
			"[download] Destination: " + filepath.Join(dir, "a.mp4"),
			"[download]  45.2% of 1.32GiB at 2.10MiB/s ETA 00:12",
			"[download] 100% of 9.80MiB in 00:00:08 at 1.18MiB/s",
		}
	}, nil)

	job := format.NewJob(1, "URL")
	if added := manager.Submit(*job); added != 1 {
		t.Fatalf("added = %d", added)
	}
	manager.Wait()

	final, ok := manager.Snapshot(1)
	if !ok {
		t.Fatal("job missing from the manager")
	}
	if final.Status != format.Done || final.Percent != 100 {
		t.Errorf("final = %+v", final)
	}
	if want := filepath.Join(outDir, "a.mp4"); final.Path != want {
		t.Errorf("path = %q, want %q", final.Path, want)
	}
	seenProgress := false
	for _, update := range updates() {
		if update.Status == format.Downloading && update.Percent == 45.2 {
			seenProgress = true
		}
	}
	if !seenProgress {
		t.Error("no progress update reached the callback")
	}
}

func TestManagerForwardsYtDlpChatterToTheLog(t *testing.T) {
	manager := NewManager(t.TempDir(), 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.Spawn = staticSpawn([]string{
		"[youtube] Extracting URL: https://example.test/a",
		"[download]   0.0% of    2.07MiB at   13.90KiB/s ETA 02:32",
		"[download] Got error: Network is unreachable. Retrying (1/10)...",
		"[Merger] Merging formats into \"/out/a.mp4\"",
		"ERROR: boom",
	}, fmt.Errorf("exit status 1"))
	var mu sync.Mutex
	var lines []string
	manager.OnLine = func(uid int, line string) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, line)
	}

	manager.Submit(*format.NewJob(3, "URL"))
	manager.Wait()

	mu.Lock()
	defer mu.Unlock()
	for _, want := range []string{
		"Extracting URL",
		"Network is unreachable",
		"Merging formats",
		"ERROR: boom",
	} {
		found := false
		for _, line := range lines {
			if strings.Contains(line, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("the log never saw %q: %v", want, lines)
		}
	}
	for _, line := range lines {
		if strings.Contains(line, "% of") {
			t.Errorf("a progress line leaked into the log: %q", line)
		}
	}
}

func TestManagerCapsForwardedLines(t *testing.T) {
	manager := NewManager(t.TempDir(), 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	chatter := make([]string, 0, 200)
	for index := 0; index < 200; index++ {
		chatter = append(chatter, fmt.Sprintf("[youtube] line %d", index))
	}
	manager.Spawn = staticSpawn(chatter, nil)
	counted := 0
	manager.OnLine = func(uid int, line string) { counted++ }

	manager.Submit(*format.NewJob(4, "URL"))
	manager.Wait()

	if counted != maxForwardedLines {
		t.Errorf("forwarded %d lines, want %d", counted, maxForwardedLines)
	}
}

func TestManagerSkipsRepeatedChatter(t *testing.T) {
	manager := NewManager(t.TempDir(), 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.Spawn = staticSpawn([]string{
		"[download] Got error: timeout. Retrying (1/10)...",
		"[download] Got error: timeout. Retrying (1/10)...",
	}, nil)
	var lines []string
	manager.OnLine = func(uid int, line string) { lines = append(lines, line) }

	manager.Submit(*format.NewJob(5, "URL"))
	manager.Wait()

	if len(lines) != 1 {
		t.Errorf("lines = %v", lines)
	}
}

func TestManagerReportsTheMergedFile(t *testing.T) {
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	manager.Spawn = stagedSpawn(func(dir string) []string {
		return []string{
			`[download] Destination: ` + filepath.Join(dir, "a.f398.mp4"),
			`[download] Destination: ` + filepath.Join(dir, "a.f140.m4a"),
			`[Merger] Merging formats into "` + filepath.Join(dir, "a.mp4") + `"`,
		}
	}, nil)

	manager.Submit(*format.NewJob(9, "URL"))
	manager.Wait()

	final, _ := manager.Snapshot(9)
	wantPath := filepath.Join(outDir, "a.mp4")
	if final.Path != wantPath {
		t.Errorf("path = %q, want the merged file at %q", final.Path, wantPath)
	}
	if content, err := os.ReadFile(wantPath); err != nil || string(content) != "payload a.mp4" {
		t.Errorf("merged output = %q err=%v", content, err)
	}
	if names, err := dirNames(outDir); err != nil || len(names) != 1 || names[0] != "a.mp4" {
		t.Errorf("output dir = %v err=%v, the stream files must not be copied", names, err)
	}
}

func TestManagerMarksErrors(t *testing.T) {
	manager := NewManager(t.TempDir(), 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	message := "ERROR: [youtube] x: Video unavailable " + strings.Repeat("and the explanation keeps going ", 8) + "END"
	manager.Spawn = staticSpawn([]string{message}, fmt.Errorf("exit status 1"))

	manager.Submit(*format.NewJob(7, "URL"))
	manager.Wait()

	final, _ := manager.Snapshot(7)
	if final.Status != format.Error {
		t.Errorf("status = %q", final.Status)
	}
	if !strings.Contains(final.Error, "unavailable") {
		t.Errorf("error = %q", final.Error)
	}
	// The log wraps the reason, so nothing can be cut here.
	if !strings.Contains(final.Error, "END") {
		t.Errorf("manager truncated the error before the log: %q", final.Error)
	}
}

func TestManagerCapsConcurrency(t *testing.T) {
	var mu sync.Mutex
	live, peak := 0, 0
	spawn := func(ctx context.Context, cmd, env []string) (Proc, error) {
		mu.Lock()
		live++
		if live > peak {
			peak = live
		}
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		live--
		mu.Unlock()
		return &fakeProc{reader: strings.NewReader("[download] 100% of 1MiB at 1MiB/s\n")}, nil
	}
	manager := NewManager(t.TempDir(), 2, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.Spawn = spawn

	jobs := []format.Job{}
	for uid := 1; uid <= 4; uid++ {
		jobs = append(jobs, *format.NewJob(uid, "URL"))
	}
	if added := manager.Submit(jobs...); added != 4 {
		t.Fatalf("added = %d", added)
	}
	manager.Wait()
	if peak > 2 {
		t.Errorf("peak concurrency = %d, want at most 2", peak)
	}
	if manager.MaxObserved() > 2 {
		t.Errorf("MaxObserved = %d", manager.MaxObserved())
	}
}

func TestManagerDedupesSubmits(t *testing.T) {
	manager := NewManager(t.TempDir(), 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.Spawn = staticSpawn([]string{"[download] 100% of 1MiB at 1MiB/s"}, nil)
	job := format.NewJob(3, "URL")
	if added := manager.Submit(*job, *job); added != 1 {
		t.Errorf("added = %d, want 1", added)
	}
	manager.Wait()
	// Duplicates are skipped only while queued or running; a finished row can
	// be retried, which is how a failed download is re-queued.
	if added := manager.Submit(*job); added != 1 {
		t.Errorf("re-submit after completion = %d, want 1 (retry allowed)", added)
	}
	manager.Wait()
}

func TestManagerCancelMarksCancelled(t *testing.T) {
	manager := NewManager(t.TempDir(), 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	blocked := make(chan struct{})
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		return &blockingProc{ctx: ctx, started: blocked}, nil
	}

	manager.Submit(*format.NewJob(9, "URL"))
	<-blocked
	if !manager.Cancel(9) {
		t.Fatal("Cancel should report a running job")
	}
	manager.Wait()

	final, _ := manager.Snapshot(9)
	if final.Status != format.Cancelled {
		t.Errorf("status = %q, want cancelado", final.Status)
	}
	if manager.Cancel(9) {
		t.Error("Cancel on a finished job should be false")
	}
}

type blockingProc struct {
	ctx     context.Context
	started chan struct{}
	once    sync.Once
}

func (p *blockingProc) Read(buffer []byte) (int, error) {
	p.once.Do(func() { close(p.started) })
	<-p.ctx.Done()
	return 0, p.ctx.Err()
}

func (p *blockingProc) Wait() error { return p.ctx.Err() }
func (p *blockingProc) Kill() error { return nil }

func TestHybridCommandShapes(t *testing.T) {
	job := format.NewJob(1, "URL")
	job.VideoID, job.AudioID = "137", "140"

	stream := StreamCommand([]string{"yt-dlp"}, *job, "/out", job.VideoID)
	wantStream := "yt-dlp -f 137 --fixup never --no-embed-metadata --no-embed-thumbnail --no-embed-subs --no-exec -P home:/out --newline URL"
	if strings.Join(stream, " ") != wantStream {
		t.Errorf("stream command = %v", stream)
	}

	neutral := NeutralDownloadCommand([]string{"yt-dlp"}, *job, "/out", SubtitleConfig{})
	wantNeutral := "yt-dlp -f 137+140 --fixup never --no-embed-metadata --no-embed-thumbnail --no-embed-subs --no-exec -P home:/out --newline URL"
	if strings.Join(neutral, " ") != wantNeutral {
		t.Errorf("neutral command = %v", neutral)
	}
}

func int64Ptr(value int64) *int64 { return &value }

// hybridJob is a row whose streams the native muxer can merge.
func hybridJob() format.Job {
	job := *format.NewJob(1, "URL")
	job.VideoID, job.AudioID = "137", "140"
	job.Formats = []format.Fmt{
		{ID: "137", Ext: "mp4", VCodec: "avc1.640028", Kind: format.Video, Size: int64Ptr(800)},
		{ID: "140", Ext: "m4a", ACodec: "mp4a.40.2", Kind: format.Audio, Size: int64Ptr(200)},
	}
	return job
}

// hybridSpawn serves one single-stream download: it creates the destination
// inside the staging directory ytd passed and reports it the way yt-dlp does.
func hybridSpawn(commands *[][]string) SpawnFunc {
	return func(ctx context.Context, cmd, env []string) (Proc, error) {
		*commands = append(*commands, append([]string{}, cmd...))
		dir, ok := stagingDirFrom(cmd)
		if !ok {
			return nil, fmt.Errorf("command has no -P home:<dir>: %v", cmd)
		}
		formatID := ""
		for index, arg := range cmd {
			if arg == "-f" && index+1 < len(cmd) {
				formatID = cmd[index+1]
			}
		}
		ext := ".mp4"
		if formatID == "140" {
			ext = ".m4a"
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		path := filepath.Join(dir, "stream-"+formatID+ext)
		if err := os.WriteFile(path, []byte("stream-"+formatID), 0o644); err != nil {
			return nil, err
		}
		lines := []string{
			"[download] Destination: " + path,
			"[download]  50.0% of 1MiB at 1MiB/s ETA 00:01",
			"[download] 100% of 1MiB in 00:00:01 at 1MiB/s",
		}
		return &fakeProc{reader: strings.NewReader(strings.Join(lines, "\n") + "\n")}, nil
	}
}

func TestManagerMergesStreamsInGoWithoutFFmpeg(t *testing.T) {
	outDir := t.TempDir()
	onUpdate, updates := recorder()
	manager := NewManager(outDir, 1, onUpdate)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.FFmpegPath = ""
	manager.NativeMerge = false
	manager.MergeFormat = "mp4"

	var commands [][]string
	manager.Spawn = hybridSpawn(&commands)
	manager.Merge = func(videoPath, audioPath, outPath string) error {
		if _, err := os.Stat(videoPath); err != nil {
			t.Errorf("merge started before the video existed: %v", err)
		}
		if _, err := os.Stat(audioPath); err != nil {
			t.Errorf("merge started before the audio existed: %v", err)
		}
		if filepath.Dir(videoPath) == outDir || filepath.Dir(audioPath) == outDir {
			t.Errorf("the streams were written into the output dir: %s %s", videoPath, audioPath)
		}
		return os.WriteFile(outPath, []byte("merged"), 0o644)
	}

	manager.Submit(hybridJob())
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Done || final.Percent != 100 {
		t.Fatalf("final = %+v", final)
	}
	wantPath := filepath.Join(outDir, "stream-137.mp4")
	if final.Path != wantPath {
		t.Errorf("path = %q, want %q", final.Path, wantPath)
	}
	content, err := os.ReadFile(wantPath)
	if err != nil || string(content) != "merged" {
		t.Errorf("merged file = %q err=%v", content, err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "stream-140.m4a")); !os.IsNotExist(err) {
		t.Error("the audio intermediate must be removed")
	}
	if names, err := dirNames(outDir); err != nil || len(names) != 1 || names[0] != "stream-137.mp4" {
		t.Errorf("output dir = %v err=%v, want only the merged file", names, err)
	}
	if _, err := os.Stat(filepath.Join(manager.StagingRoot, "1")); !os.IsNotExist(err) {
		t.Errorf("the staging dir survived the merge: %v", err)
	}
	if len(commands) != 2 {
		t.Fatalf("spawned %d processes, want 2", len(commands))
	}
	if joined := strings.Join(commands[0], " "); !strings.Contains(joined, "-f 137") || !strings.Contains(joined, "--fixup never") {
		t.Errorf("video command = %v", commands[0])
	}
	if joined := strings.Join(commands[1], " "); !strings.Contains(joined, "-f 140") || !strings.Contains(joined, "--fixup never") {
		t.Errorf("audio command = %v", commands[1])
	}

	var sawVideo, sawAudio bool
	for _, update := range updates() {
		if update.Status != format.Downloading {
			continue
		}
		if update.Percent > 0 && update.Percent < 80 {
			sawVideo = true
		}
		if update.Percent > 80 {
			sawAudio = true
		}
	}
	if !sawVideo || !sawAudio {
		t.Errorf("progress was not weighted across both downloads: %v", updates())
	}
}

func TestManagerWeightsClassicMergeProgressByStreamSize(t *testing.T) {
	outDir := t.TempDir()
	onUpdate, updates := recorder()
	manager := NewManager(outDir, 1, onUpdate)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.FFmpegPath = "/usr/bin/ffmpeg"
	manager.MergeFormat = "webm"
	manager.NativeMerge = false
	manager.UserPostProcessing = false
	manager.Spawn = stagedSpawn(func(dir string) []string {
		return []string{
			"[download] Destination: " + filepath.Join(dir, "a.f303.webm"),
			"[download]  50.0% of 800B at 100B/s ETA 00:01",
			"[download] 100% of 800B in 00:00:04 at 100B/s",
			"[download] Destination: " + filepath.Join(dir, "a.f251.webm"),
			"[download]  50.0% of 200B at 100B/s ETA 00:01",
			"[download] 100% of 200B in 00:00:01 at 100B/s",
			`[Merger] Merging formats into "` + filepath.Join(dir, "a.webm") + `"`,
		}
	}, nil)

	job := *format.NewJob(1, "URL")
	job.VideoID, job.AudioID = "303", "251"
	job.Formats = []format.Fmt{
		{ID: "303", Ext: "webm", VCodec: "vp9", Kind: format.Video, Size: int64Ptr(800)},
		{ID: "251", Ext: "webm", ACodec: "opus", Kind: format.Audio, Size: int64Ptr(200)},
	}
	manager.Submit(job)
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Done || final.Percent != 100 {
		t.Fatalf("final = %+v", final)
	}

	var sawVideoHalf, sawAudioHalf bool
	last := 0.0
	for _, update := range updates() {
		if update.Status != format.Downloading {
			continue
		}
		if update.Percent < last {
			t.Errorf("progress went backwards: %.1f after %.1f", update.Percent, last)
		}
		last = update.Percent
		if update.Percent > 39.9 && update.Percent < 40.1 {
			sawVideoHalf = true
		}
		if update.Percent > 89.9 && update.Percent < 90.1 {
			sawAudioHalf = true
		}
	}
	if !sawVideoHalf || !sawAudioHalf {
		t.Errorf("progress was not weighted across both streams (saw 40%%=%v, saw 90%%=%v): %v",
			sawVideoHalf, sawAudioHalf, updates())
	}
}

func TestManagerWeightsClassicMergeProgressWhenSizesAreUnknown(t *testing.T) {
	outDir := t.TempDir()
	onUpdate, updates := recorder()
	manager := NewManager(outDir, 1, onUpdate)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.FFmpegPath = "/usr/bin/ffmpeg"
	manager.MergeFormat = "webm"
	manager.NativeMerge = false
	manager.UserPostProcessing = false
	manager.Spawn = stagedSpawn(func(dir string) []string {
		return []string{
			"[download] Destination: " + filepath.Join(dir, "a.f303.webm"),
			"[download]  50.0% of 800MiB at 1MiB/s ETA 00:01",
			"[download] 100% of 800MiB in 00:00:04 at 1MiB/s",
			"[download] Destination: " + filepath.Join(dir, "a.f251.webm"),
			"[download]  50.0% of 200MiB at 1MiB/s ETA 00:01",
			"[download] 100% of 200MiB in 00:00:01 at 1MiB/s",
		}
	}, nil)

	job := *format.NewJob(1, "URL")
	job.VideoID, job.AudioID = "303", "251"
	job.Formats = []format.Fmt{
		{ID: "303", Ext: "webm", VCodec: "vp9", Kind: format.Video},
		{ID: "251", Ext: "webm", ACodec: "opus", Kind: format.Audio},
	}
	manager.Submit(job)
	manager.Wait()

	var sawAudioHalf bool
	last := 0.0
	for _, update := range updates() {
		if update.Status != format.Downloading {
			continue
		}
		if update.Percent < last {
			t.Errorf("progress went backwards: %.1f after %.1f", update.Percent, last)
		}
		last = update.Percent
		if update.Percent > 89.9 && update.Percent < 90.1 {
			sawAudioHalf = true
		}
	}
	if !sawAudioHalf {
		t.Errorf("unknown sizes should fall back to the 80/20 weights: %v", updates())
	}
}

func TestManagerRefusesSeparateStreamsWithoutFFmpeg(t *testing.T) {
	manager := NewManager(t.TempDir(), 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.FFmpegPath = ""
	manager.NativeMerge = false
	manager.MergeFormat = "webm"
	spawned := false
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		spawned = true
		return &fakeProc{reader: strings.NewReader("")}, nil
	}

	job := *format.NewJob(1, "URL")
	job.VideoID, job.AudioID = "303", "251"
	job.Formats = []format.Fmt{
		{ID: "303", Ext: "webm", VCodec: "vp9", Kind: format.Video},
		{ID: "251", Ext: "webm", ACodec: "opus", Kind: format.Audio},
	}
	manager.Submit(job)
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Error {
		t.Fatalf("status = %q, want error", final.Status)
	}
	if !strings.Contains(final.Error, "ffmpeg") {
		t.Errorf("error = %q, want it to name ffmpeg", final.Error)
	}
	if spawned {
		t.Error("an unsupported pair must fail before spawning a download")
	}
}

func TestManagerKeepsClassicMergeWhenTheConfigPostProcesses(t *testing.T) {
	manager := NewManager(t.TempDir(), 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.FFmpegPath = "/usr/bin/ffmpeg"
	manager.NativeMerge = false
	manager.UserPostProcessing = true
	manager.MergeFormat = "mp4"

	var got []string
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		got = append([]string{}, cmd...)
		dir, ok := stagingDirFrom(cmd)
		if !ok {
			return nil, fmt.Errorf("command has no -P home:<dir>: %v", cmd)
		}
		lines := []string{`[Merger] Merging formats into "` + filepath.Join(dir, "a.mp4") + `"`}
		if err := writeReportedFiles(lines); err != nil {
			return nil, err
		}
		return &fakeProc{reader: strings.NewReader(strings.Join(lines, "\n") + "\n")}, nil
	}

	manager.Submit(hybridJob())
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Done {
		t.Fatalf("final = %+v", final)
	}
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "-f 137+140") {
		t.Errorf("classic merge lost the selector: %v", got)
	}
	if strings.Contains(joined, "--fixup never") {
		t.Errorf("classic merge must keep the user's config: %v", got)
	}
}

func TestManagerTriesGoFirstWhenFFmpegExists(t *testing.T) {
	outDir := t.TempDir()
	manager := NewManager(outDir, 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.FFmpegPath = "/usr/bin/ffmpeg"
	manager.NativeMerge = false
	manager.UserPostProcessing = false
	manager.MergeFormat = "mp4"

	var commands [][]string
	manager.Spawn = hybridSpawn(&commands)
	manager.Merge = func(videoPath, audioPath, outPath string) error {
		return os.WriteFile(outPath, []byte("merged"), 0o644)
	}

	manager.Submit(hybridJob())
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Done {
		t.Fatalf("final = %+v", final)
	}
	if len(commands) != 2 {
		t.Fatalf("spawned %d processes, want 2 native stream downloads", len(commands))
	}
	for index, id := range []string{"137", "140"} {
		joined := strings.Join(commands[index], " ")
		if !strings.Contains(joined, "-f "+id) || !strings.Contains(joined, "--fixup never") {
			t.Errorf("command %d = %v", index, commands[index])
		}
	}
}

func TestManagerFallsBackToFFmpegWhenTheGoMergeFails(t *testing.T) {
	outDir := t.TempDir()
	manager := NewManager(outDir, 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.FFmpegPath = "/usr/bin/ffmpeg"
	manager.NativeMerge = false
	manager.UserPostProcessing = false
	manager.MergeFormat = "mp4"

	var commands [][]string
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		commands = append(commands, append([]string{}, cmd...))
		dir, ok := stagingDirFrom(cmd)
		if !ok {
			return nil, fmt.Errorf("command has no -P home:<dir>: %v", cmd)
		}
		formatID := ""
		for index, arg := range cmd {
			if arg == "-f" && index+1 < len(cmd) {
				formatID = cmd[index+1]
			}
		}
		if strings.Contains(formatID, "+") {
			lines := []string{`[Merger] Merging formats into "` + filepath.Join(dir, "final.mp4") + `"`}
			if err := writeReportedFiles(lines); err != nil {
				return nil, err
			}
			return &fakeProc{reader: strings.NewReader(strings.Join(lines, "\n") + "\n")}, nil
		}
		ext := ".mp4"
		if formatID == "140" {
			ext = ".m4a"
		}
		path := filepath.Join(dir, "stream-"+formatID+ext)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte("stream"), 0o644); err != nil {
			return nil, err
		}
		return &fakeProc{reader: strings.NewReader("[download] Destination: " + path + "\n")}, nil
	}
	manager.Merge = func(videoPath, audioPath, outPath string) error {
		return fmt.Errorf("unsupported layout")
	}

	manager.Submit(hybridJob())
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Done || final.Percent != 100 {
		t.Fatalf("final = %+v", final)
	}
	if len(commands) != 3 {
		t.Fatalf("spawned %d processes, want 2 streams + 1 classic merge", len(commands))
	}
	if want := filepath.Join(outDir, "final.mp4"); final.Path != want {
		t.Errorf("path = %q, want the fallback output %q", final.Path, want)
	}
	classic := strings.Join(commands[2], " ")
	if !strings.Contains(classic, "-f 137+140") || strings.Contains(classic, "--fixup never") {
		t.Errorf("classic fallback = %v", commands[2])
	}
}

func TestManagerMergeFailureWithoutFFmpegStaysAnError(t *testing.T) {
	outDir := t.TempDir()
	manager := NewManager(outDir, 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.FFmpegPath = ""
	manager.NativeMerge = false
	manager.UserPostProcessing = false
	manager.MergeFormat = "mp4"

	var commands [][]string
	manager.Spawn = hybridSpawn(&commands)
	manager.Merge = func(videoPath, audioPath, outPath string) error {
		return fmt.Errorf("unsupported layout")
	}

	manager.Submit(hybridJob())
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Error {
		t.Fatalf("status = %q, want error", final.Status)
	}
	if len(commands) != 2 {
		t.Errorf("spawned %d processes, want only the two stream downloads", len(commands))
	}
}

// TestNeutralFlagsExistInTheResolvedYtDlp pins the neutral postprocessor flags
// to the yt-dlp help of the binary this machine actually runs. A flag yt-dlp
// does not know makes it print its usage and exit 2, which looks like a
// download failure to the user.
func TestNeutralFlagsExistInTheResolvedYtDlp(t *testing.T) {
	resolution, err := Resolve()
	if err != nil {
		t.Skipf("no yt-dlp available: %v", err)
	}
	cmd := exec.Command(resolution.Prefix[0], append(resolution.Prefix[1:], "--help")...)
	cmd.Env = ChildEnv(nil)
	help, err := cmd.Output()
	if err != nil {
		t.Skipf("yt-dlp --help failed: %v", err)
	}
	for _, flag := range neutralPostprocessors {
		if !strings.HasPrefix(flag, "--") {
			continue
		}
		if !bytes.Contains(help, []byte(flag)) {
			t.Errorf("neutral flag %q is not in this yt-dlp's help", flag)
		}
	}
}

// ---------------------------------------------------------------------------
// real network probe (opt-in: YTD_E2E=1)
// ---------------------------------------------------------------------------

func TestAnalyzeRealURL(t *testing.T) {
	if os.Getenv("YTD_E2E") == "" {
		t.Skip("set YTD_E2E=1 to run the real yt-dlp probe")
	}
	if _, err := Resolve(); err != nil {
		t.Skipf("no yt-dlp available: %v", err)
	}
	result, err := Analyze(context.Background(),
		"https://www.youtube.com/watch?v=aqz-KE-bpKQ", true, 120*time.Second)
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if len(result.Formats) == 0 {
		t.Fatal("no formats")
	}
	videoID, audioID := format.DefaultSelection(result.Formats, "")
	t.Logf("title=%q formats=%d default=%s+%s", result.Info.Title, len(result.Formats), videoID, audioID)
	if result.Info.Title == "" || videoID == "" {
		t.Errorf("unexpected result: title=%q formats=%d default=%q+%q infoType=%q",
			result.Info.Title, len(result.Formats), videoID, audioID, result.Info.Type)
	}
}

// TestHybridDownloadRealURL runs the whole hybrid path against a tiny public
// video: two yt-dlp runs, the Go merge, and the finished file. It is opt-in
// because it downloads from YouTube and needs the user's cookies config.
func TestHybridDownloadRealURL(t *testing.T) {
	if os.Getenv("YTD_E2E") == "" {
		t.Skip("set YTD_E2E=1 to run the real hybrid download")
	}
	resolution, err := Resolve()
	if err != nil {
		t.Skipf("no yt-dlp available: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	url := "https://www.youtube.com/watch?v=jNQXAC9IVRw"
	result, err := Analyze(ctx, url, true, 180*time.Second)
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	videoID, audioID := format.DefaultMP4Selection(result.Formats)
	if videoID == "" || audioID == "" {
		t.Fatalf("no muxable MP4/AAC pair in %d formats", len(result.Formats))
	}

	job := *format.NewJob(1, url)
	job.Formats = result.Formats
	job.VideoID, job.AudioID = videoID, audioID
	outDir := t.TempDir()
	manager := NewManager(outDir, 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = resolution.Prefix
	manager.NativeMerge = true
	// Force the Go path even when this machine has ffmpeg.
	manager.FFmpegPath = ""
	manager.Submit(job)
	manager.Wait()

	final, _ := manager.Snapshot(1)
	if final.Status != format.Done {
		t.Fatalf("status=%s error=%s", final.Status, final.Error)
	}
	if !strings.HasPrefix(final.Path, outDir) {
		t.Fatalf("wrote outside the temp dir: %s", final.Path)
	}
	if info, err := os.Stat(final.Path); err != nil || info.Size() == 0 {
		t.Fatalf("merged file = %v err=%v", info, err)
	}

	if ffprobe, err := exec.LookPath("ffprobe"); err == nil {
		out, probeErr := exec.Command(ffprobe, "-v", "error",
			"-show_entries", "stream=codec_type", "-of", "csv=p=0", final.Path).Output()
		if probeErr != nil {
			t.Fatalf("ffprobe: %v", probeErr)
		}
		if !strings.Contains(string(out), "video") || !strings.Contains(string(out), "audio") {
			t.Errorf("merged file streams = %q", out)
		}
	}

	filepath.WalkDir(outDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		if path != final.Path {
			t.Errorf("leftover file: %s", path)
		}
		return nil
	})
}

// deno's Windows builds publish a PowerShell-style checksum instead of the
// `<hash>  <name>` list the Linux builds use; the body below is the real shape,
// CRLF included.
func TestFetchChecksumReadsDenoWindowsShape(t *testing.T) {
	hash := strings.Repeat("b4", 32)
	body := "\r\nAlgorithm : SHA256\r\nHash      : " + strings.ToUpper(hash) +
		"\r\nPath      : C:\\a\\deno\\deno\\target\\release\\deno-x86_64-pc-windows-msvc.zip\r\n\r\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body)
	}))
	defer server.Close()

	got, err := fetchChecksum(context.Background(), server.Client(),
		server.URL+"/deno-x86_64-pc-windows-msvc.zip.sha256sum",
		"deno-x86_64-pc-windows-msvc.zip")
	if err != nil {
		t.Fatalf("checksum: %v", err)
	}
	if got != hash {
		t.Errorf("hash = %q, want %q", got, hash)
	}
}

func TestFetchChecksumRejectsAnotherAssetInDenoWindowsShape(t *testing.T) {
	body := "\r\nAlgorithm : SHA256\r\nHash      : " + strings.Repeat("B4", 32) +
		"\r\nPath      : C:\\a\\deno\\deno\\target\\release\\deno-x86_64-pc-windows-msvc.zip\r\n\r\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, body)
	}))
	defer server.Close()

	if _, err := fetchChecksum(context.Background(), server.Client(),
		server.URL+"/deno-aarch64-pc-windows-msvc.zip.sha256sum",
		"deno-aarch64-pc-windows-msvc.zip"); err == nil {
		t.Fatal("a checksum naming another asset must not be accepted")
	}
}

func TestManagerPauseKeepsStagingAndResumes(t *testing.T) {
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	started := make(chan struct{})
	var mu sync.Mutex
	commands := 0
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		mu.Lock()
		commands++
		n := commands
		mu.Unlock()
		if n == 1 {
			return &blockingProc{ctx: ctx, started: started}, nil
		}
		staging := filepath.Join(manager.StagingRoot, "1")
		if err := os.MkdirAll(staging, 0o755); err != nil {
			return nil, err
		}
		name := "video.mp4"
		path := filepath.Join(staging, name)
		if err := os.WriteFile(path, []byte("ok"), 0o644); err != nil {
			return nil, err
		}
		lines := "[download] Destination: " + path + "\n[download] 100% of 2.00KiB at 1.00MiB/s ETA 00:00\n"
		return &fakeProc{reader: strings.NewReader(lines)}, nil
	}

	job := format.NewJob(1, "https://example.test/a")
	manager.Submit(*job)
	<-started
	if !manager.Pause(1) {
		t.Fatal("Pause should report a running job")
	}
	manager.Wait()

	paused, _ := manager.Snapshot(1)
	if paused.Status != format.Paused {
		t.Fatalf("status = %q, want paused", paused.Status)
	}
	if _, err := os.Stat(filepath.Join(manager.StagingRoot, "1")); err != nil {
		t.Fatalf("staging should remain after pause: %v", err)
	}
	if entries, _ := os.ReadDir(outDir); len(entries) != 0 {
		t.Fatalf("output dir should stay empty on pause: %v", entries)
	}

	// Resume.
	manager.Submit(*job)
	manager.Wait()
	final, _ := manager.Snapshot(1)
	if final.Status != format.Done {
		t.Fatalf("final status = %q, want done", final.Status)
	}
	if final.Path != filepath.Join(outDir, "video.mp4") {
		t.Fatalf("final path = %q", final.Path)
	}
}

func TestManagerRestartClearsStaleProgressForNonPausedJobs(t *testing.T) {
	outDir := t.TempDir()
	manager := newStagingManager(t, outDir, 1, nil)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		started <- struct{}{}
		<-release
		staging := filepath.Join(manager.StagingRoot, "1")
		_ = os.MkdirAll(staging, 0o755)
		path := filepath.Join(staging, "video.mp4")
		_ = os.WriteFile(path, []byte("ok"), 0o644)
		lines := "[download] Destination: " + path + "\n[download] 100% of 2.00KiB at 1.00MiB/s ETA 00:00\n"
		return &fakeProc{reader: strings.NewReader(lines)}, nil
	}

	job := format.Job{UID: 1, URL: "https://example.test/a", Status: format.Error, Percent: 55, Size: "10MiB", PartCurrent: 3, PartTotal: 10}
	manager.Submit(job)
	<-started
	snap, _ := manager.Snapshot(1)
	close(release)
	manager.Wait()
	if snap.Status != format.Downloading {
		t.Fatalf("status=%q, want downloading", snap.Status)
	}
	if snap.Percent != 0 || snap.Size != "" || snap.PartCurrent != 0 || snap.PartTotal != 0 {
		t.Fatalf("stale progress carried into restart: percent=%v size=%q part=%d/%d", snap.Percent, snap.Size, snap.PartCurrent, snap.PartTotal)
	}
}

func TestDownloadCommandIncludesSubtitleSidecarArgs(t *testing.T) {
	job := format.NewJob(1, "URL")
	job.VideoID = "137"
	job.AudioID = "140"
	job.SubtitleLang = "es"
	got := DownloadCommand([]string{"yt-dlp"}, *job, "/out", SubtitleConfig{Enabled: true, Mode: "sidecar"})
	joined := strings.Join(got, " ")
	for _, want := range []string{"--write-subs", "--sub-langs es", "--sub-format srt/best", "--convert-subs srt"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("command missing %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "--embed-subs") {
		t.Fatalf("sidecar mode should not embed subs: %s", joined)
	}
}

func TestDownloadCommandIncludesEmbedSubtitleArgs(t *testing.T) {
	job := format.NewJob(1, "URL")
	job.VideoID = "137"
	job.AudioID = "140"
	job.SubtitleLang = "en"
	got := DownloadCommand([]string{"yt-dlp"}, *job, "/out", SubtitleConfig{Enabled: true, Mode: "embed"})
	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "--embed-subs") {
		t.Fatalf("embed mode should include --embed-subs: %s", joined)
	}
}
