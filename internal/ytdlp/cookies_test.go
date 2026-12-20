package ytdlp

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"ytd/internal/format"
)

func TestCookieArgs(t *testing.T) {
	if got := CookieArgs(""); got != nil {
		t.Errorf("CookieArgs(\"\") = %v, want nil", got)
	}
	if got := CookieArgs("  firefox  "); strings.Join(got, " ") != "--cookies-from-browser firefox" {
		t.Errorf("CookieArgs = %v", got)
	}
}

func TestWithCookiesKeepsTheExistingArguments(t *testing.T) {
	base := []string{"yt-dlp", "--no-warnings"}
	got := withCookies(base, "edge")
	want := []string{"yt-dlp", "--no-warnings", "--cookies-from-browser", "edge"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("withCookies = %v, want %v", got, want)
	}
	if strings.Join(base, " ") != "yt-dlp --no-warnings" {
		t.Errorf("withCookies mutated its input: %v", base)
	}
	if got := withCookies(base, ""); strings.Join(got, " ") != "yt-dlp --no-warnings" {
		t.Errorf("withCookies with no browser = %v", got)
	}
}

func TestManagerPassesCookiesAndTheCurrentOutDir(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "videos")
	manager := NewManager(t.TempDir(), 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.FFmpegPath = "/usr/bin/ffmpeg"
	manager.MergeFormat = "mp4"
	manager.SetOutDir(outDir)
	manager.SetCookiesBrowser("firefox")

	var got []string
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		got = append([]string{}, cmd...)
		dir, ok := stagingDirFrom(cmd)
		if !ok {
			return nil, fmt.Errorf("command has no -P home:<dir>: %v", cmd)
		}
		lines := []string{"[download] Destination: " + filepath.Join(dir, "a.mp4")}
		if err := writeReportedFiles(lines); err != nil {
			return nil, err
		}
		return &fakeProc{reader: strings.NewReader(strings.Join(lines, "\n") + "\n")}, nil
	}

	manager.Submit(*format.NewJob(1, "https://example.test/a"))
	manager.Wait()

	joined := strings.Join(got, " ")
	if !strings.Contains(joined, "--cookies-from-browser firefox") {
		t.Errorf("download lost the cookies flag: %v", got)
	}
	if !strings.Contains(joined, "-P home:"+filepath.Join(manager.StagingRoot, "1")) {
		t.Errorf("download did not use the staging directory: %v", got)
	}
	final, _ := manager.Snapshot(1)
	if final.Status != format.Done || final.Path != filepath.Join(outDir, "a.mp4") {
		t.Errorf("final = %+v, want done file in the output dir", final)
	}
}

func TestManagerWithoutCookiesAddsNoFlag(t *testing.T) {
	manager := NewManager(t.TempDir(), 1, nil)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.FFmpegPath = "/usr/bin/ffmpeg"
	manager.MergeFormat = "mp4"

	var got []string
	manager.Spawn = func(ctx context.Context, cmd, env []string) (Proc, error) {
		got = append([]string{}, cmd...)
		return &fakeProc{reader: strings.NewReader("")}, nil
	}

	manager.Submit(*format.NewJob(1, "https://example.test/a"))
	manager.Wait()

	if strings.Contains(strings.Join(got, " "), "--cookies-from-browser") {
		t.Errorf("no browser should mean no flag: %v", got)
	}
}

func TestExplainDownloadErrorAddsHintForLockedCookieDB(t *testing.T) {
	msg := "Could not copy Chrome cookie database. See  https://github.com/yt-dlp/yt-dlp/issues/7271  for more info"
	got := explainDownloadError(msg, "edge")
	if !strings.Contains(got, msg) {
		t.Fatalf("original message lost: %q", got)
	}
	if !strings.Contains(got, "Microsoft Edge") {
		t.Fatalf("browser name missing: %q", got)
	}
	if !strings.Contains(got, "Cerrá el navegador por completo") {
		t.Fatalf("actionable hint missing: %q", got)
	}
}

func TestExplainDownloadErrorLeavesOtherErrorsAlone(t *testing.T) {
	msg := "HTTP Error 403: Forbidden"
	if got := explainDownloadError(msg, "edge"); got != msg {
		t.Fatalf("got %q, want %q", got, msg)
	}
}

func TestExplainDownloadErrorLeavesEmptyBrowserAlone(t *testing.T) {
	msg := "Could not copy Chrome cookie database. See  https://github.com/yt-dlp/yt-dlp/issues/7271  for more info"
	if got := explainDownloadError(msg, ""); got != msg {
		t.Fatalf("got %q, want %q", got, msg)
	}
}

func TestManagerEnrichesCookieDBLockError(t *testing.T) {
	onUpdate, updates := recorder()
	manager := NewManager(t.TempDir(), 1, onUpdate)
	manager.StagingRoot = t.TempDir()
	manager.Prefix = []string{"yt-dlp"}
	manager.FFmpegPath = "/usr/bin/ffmpeg"
	manager.MergeFormat = "mp4"
	manager.SetCookiesBrowser("edge")
	manager.Spawn = staticSpawn(
		[]string{"ERROR: Could not copy Chrome cookie database. See  https://github.com/yt-dlp/yt-dlp/issues/7271  for more info"},
		&exitFailure{message: "Could not copy Chrome cookie database. See  https://github.com/yt-dlp/yt-dlp/issues/7271  for more info", code: 1},
	)

	manager.Submit(*format.NewJob(1, "https://example.test/a"))
	manager.Wait()

	var last format.Job
	for _, update := range updates() {
		last = update
	}
	if last.Status != format.Error {
		t.Fatalf("status = %v, want error", last.Status)
	}
	if !strings.Contains(last.Error, "Microsoft Edge") || !strings.Contains(last.Error, "Cerrá el navegador por completo") {
		t.Fatalf("error missing hint: %q", last.Error)
	}
}
