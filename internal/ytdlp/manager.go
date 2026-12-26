package ytdlp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

	"ytd/internal/format"
	"ytd/internal/remux"
)

// Proc is the part of a running yt-dlp process the pool needs. Tests provide
// fakes so the pool can be checked without spawning anything.
type Proc interface {
	Read(p []byte) (int, error)
	Wait() error
	Kill() error
}

// SpawnFunc starts one process. The context cancels it.
type SpawnFunc func(ctx context.Context, cmd, env []string) (Proc, error)

type execProc struct {
	cmd    *exec.Cmd
	output *os.File
}

func (p *execProc) Read(buffer []byte) (int, error) { return p.output.Read(buffer) }

func (p *execProc) Wait() error {
	err := p.cmd.Wait()
	p.output.Close()
	return err
}

func (p *execProc) Kill() error {
	if p.cmd.Process == nil {
		return nil
	}
	return p.cmd.Process.Kill()
}

// DefaultSpawn runs a real process with stdout and stderr merged, so the
// progress reader sees ERROR lines and progress lines in order.
func DefaultSpawn(ctx context.Context, cmd, env []string) (Proc, error) {
	if len(cmd) == 0 {
		return nil, fmt.Errorf("empty command")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	process := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	process.Env = env
	process.Stdout = writer
	process.Stderr = writer
	if err := process.Start(); err != nil {
		writer.Close()
		reader.Close()
		return nil, err
	}
	writer.Close()
	return &execProc{cmd: process, output: reader}, nil
}

// Manager is a bounded pool of yt-dlp downloads. It owns the job state and
// publishes snapshots, so callers never share mutable rows with it.
type Manager struct {
	OutDir string
	// StagingRoot is where in-progress downloads live, one subdirectory per
	// job. Empty uses the per-user state directory.
	StagingRoot   string
	MaxConcurrent int
	OnUpdate      func(format.Job)
	// OnLine receives the yt-dlp output that is not a progress line, so the UI
	// can show why a download is idle (extracting cookies, retrying a dead
	// connection, merging). It is optional.
	OnLine func(uid int, line string)
	Spawn  SpawnFunc
	Prefix []string
	// MergeFormat is the configured merge container. Empty lets yt-dlp decide.
	MergeFormat string
	// FFmpegPath is the ffmpeg found on PATH; empty means the machine has none.
	FFmpegPath string
	// NativeMerge forces the pure-Go muxer even when ffmpeg exists. It is off
	// unless YTD_NATIVE_MERGE is set.
	NativeMerge bool
	// UserPostProcessing is true when the user's yt-dlp config asks for
	// postprocessing the pure-Go merge cannot do (metadata, thumbnail,
	// subtitles, fixup…). With ffmpeg available, such a config keeps the
	// classic merge so nothing requested is silently dropped.
	UserPostProcessing bool
	// Merge joins a video and an audio file; tests replace it with a fake.
	Merge func(videoPath, audioPath, outPath string) error

	mu             sync.Mutex
	cookies        string
	subtitles      SubtitleConfig
	jobs           map[int]*format.Job
	running        map[int]context.CancelFunc
	queued         map[int]bool
	sem            chan struct{}
	wg             sync.WaitGroup
	maxObserved    int
	pendingReplace map[int]format.Job
}

// NativeMergeEnabled reports whether the environment forces the pure-Go muxer
// even when ffmpeg exists.
func NativeMergeEnabled() bool {
	return os.Getenv("YTD_NATIVE_MERGE") != ""
}

// NewManager builds a pool. maxConcurrent below one is raised to one.
func NewManager(outDir string, maxConcurrent int, onUpdate func(format.Job)) *Manager {
	if maxConcurrent < 1 {
		maxConcurrent = 1
	}
	return &Manager{
		OutDir:             outDir,
		MaxConcurrent:      maxConcurrent,
		OnUpdate:           onUpdate,
		MergeFormat:        DetectUserMergeFormat(),
		FFmpegPath:         DetectFFmpeg(),
		NativeMerge:        NativeMergeEnabled(),
		UserPostProcessing: DetectUserPostProcessing(),
		Merge:              remux.MergeMP4,
		jobs:               map[int]*format.Job{},
		running:            map[int]context.CancelFunc{},
		queued:             map[int]bool{},
		pendingReplace:     map[int]format.Job{},
		sem:                make(chan struct{}, maxConcurrent),
	}
}

// Submit queues the given rows, skipping any uid already queued or running.
// It returns how many were actually added.
func (m *Manager) Submit(jobs ...format.Job) int {
	added := 0
	for _, job := range jobs {
		copyOfJob := job
		if copyOfJob.Status == format.Paused {
			copyOfJob.Status = format.Loaded
			copyOfJob.Error = ""
		} else {
			copyOfJob.Percent = 0
			copyOfJob.Speed = ""
			copyOfJob.ETA = ""
			copyOfJob.Size = ""
			copyOfJob.Error = ""
			copyOfJob.PartCurrent = 0
			copyOfJob.PartTotal = 0
		}
		m.mu.Lock()
		if m.queued[job.UID] {
			m.mu.Unlock()
			continue
		}
		if _, running := m.running[job.UID]; running {
			m.mu.Unlock()
			continue
		}
		m.queued[job.UID] = true
		stored := &copyOfJob
		m.jobs[job.UID] = stored
		m.mu.Unlock()

		added++
		m.wg.Add(1)
		go m.run(job.UID)
	}
	return added
}

func (m *Manager) run(uid int) {
	defer m.wg.Done()
	m.sem <- struct{}{}
	defer func() { <-m.sem }()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	m.mu.Lock()
	job := m.jobs[uid]
	m.queued[uid] = false
	if job == nil || job.Status == format.Cancelled {
		delete(m.jobs, uid)
		m.mu.Unlock()
		m.ClearStaging(uid)
		return
	}
	if job.Status == format.Paused {
		m.mu.Unlock()
		return
	}
	m.running[uid] = cancel
	if len(m.running) > m.maxObserved {
		m.maxObserved = len(m.running)
	}
	job.Status = format.Downloading
	job.Error = ""
	job.Speed = ""
	job.ETA = ""
	m.mu.Unlock()
	m.emit(uid)

	prefix := m.Prefix
	var err error
	if len(prefix) == 0 {
		resolution, resolveErr := Resolve()
		if resolveErr != nil {
			err = resolveErr
		} else {
			prefix = resolution.Prefix
		}
	}
	m.mu.Lock()
	outDir := m.OutDir
	cookies := m.cookies
	m.mu.Unlock()
	stagingDir := m.StagingDir(uid)
	if err == nil {
		if mkErr := os.MkdirAll(stagingDir, 0o755); mkErr != nil {
			err = mkErr
		}
	}
	if err == nil {
		prefix = withCookies(prefix, cookies)
		err = m.download(ctx, uid, job, prefix, stagingDir, outDir)
	}

	m.mu.Lock()
	delete(m.running, uid)
	status := job.Status
	replacement, hasReplacement := m.pendingReplace[uid]
	if hasReplacement {
		delete(m.pendingReplace, uid)
	}
	m.mu.Unlock()

	if status == format.Paused {
		m.emit(uid)
		return
	}

	if status == format.Cancelled {
		m.ClearStaging(uid)
		if hasReplacement {
			m.mu.Lock()
			job.Status = format.Loaded
			job.Percent = 0
			job.Speed = ""
			job.ETA = ""
			job.Size = ""
			job.Error = ""
			job.Path = ""
			m.mu.Unlock()
			m.emit(uid)
			m.Submit(replacement)
			return
		}
		m.emit(uid)
		return
	}
	if err != nil {
		m.ClearStaging(uid)
		var lastError string
		if exit, ok := err.(*exitFailure); ok {
			lastError = exit.message
		}
		if lastError == "" {
			lastError = err.Error()
		}
		lastError = explainDownloadError(lastError, cookies)
		m.mu.Lock()
		job.Status = format.Error
		job.Error = truncate(lastError, 2000)
		m.mu.Unlock()
	} else {
		m.mu.Lock()
		job.Status = format.Done
		job.Percent = 100
		m.mu.Unlock()
	}
	m.emit(uid)
}

// Remove forgets a job: a queued job never starts and its staged files are
// removed. A running job is cancelled; its process clears the staging dir as
// it exits.
func (m *Manager) Remove(uid int) {
	m.mu.Lock()
	delete(m.pendingReplace, uid)
	if m.queued[uid] {
		delete(m.queued, uid)
		delete(m.jobs, uid)
		m.mu.Unlock()
		m.ClearStaging(uid)
		return
	}
	cancel, running := m.running[uid]
	if job := m.jobs[uid]; running && job != nil {
		job.Status = format.Cancelled
	}
	delete(m.jobs, uid)
	m.mu.Unlock()
	if running {
		cancel()
	}
	m.ClearStaging(uid)
}

// Replace cancels the current run for the row (if any) and submits the given
// row again. If the row is already running, the new selection is queued to run
// after the old process exits so Submit's running/queued dedupe never drops it.
func (m *Manager) Replace(job format.Job) bool {
	m.mu.Lock()
	cancel, running := m.running[job.UID]
	wasQueued := m.queued[job.UID]
	oldJob := m.jobs[job.UID]
	if running {
		if oldJob != nil {
			oldJob.Status = format.Cancelled
		}
		copyOfJob := job
		stored := &copyOfJob
		stored.Status = format.Loaded
		stored.Percent = 0
		stored.Speed = ""
		stored.ETA = ""
		stored.Size = ""
		stored.Error = ""
		stored.Path = ""
		m.jobs[job.UID] = stored
		m.pendingReplace[job.UID] = *stored
		m.mu.Unlock()
		cancel()
		m.ClearStaging(job.UID)
		return true
	}
	if wasQueued {
		delete(m.queued, job.UID)
	}
	m.mu.Unlock()
	m.ClearStaging(job.UID)
	return m.Submit(job) > 0
}

// SetOutDir changes where subsequent downloads land. The UI calls it when the
// user edits the output directory in the settings page.
func (m *Manager) SetOutDir(dir string) {
	m.mu.Lock()
	m.OutDir = dir
	m.mu.Unlock()
}

// SetCookiesBrowser changes the browser yt-dlp reads cookies from. An empty
// name leaves the user's config in charge.
func (m *Manager) SetCookiesBrowser(browser string) {
	m.mu.Lock()
	m.cookies = browser
	m.mu.Unlock()
}

// CookiesBrowser reports the browser currently configured, for the UI and for
// tests that assert the setting reached the manager.
func (m *Manager) CookiesBrowser() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cookies
}

// SetSubtitleConfig updates subtitle download behavior.
func (m *Manager) SetSubtitleConfig(cfg SubtitleConfig) {
	m.mu.Lock()
	m.subtitles = cfg
	m.mu.Unlock()
}

// SetFFmpegPath updates the ffmpeg later downloads will use. It is safe to call
// while jobs run; a download reads the path once when it starts.
func (m *Manager) SetFFmpegPath(path string) {
	m.mu.Lock()
	m.FFmpegPath = path
	m.mu.Unlock()
}

// download chooses how this row is fetched: the pure-Go merge first for
// MP4-compatible pairs (always when ffmpeg is missing or forced), falling back
// to yt-dlp's classic ffmpeg merge when the muxer cannot handle the files. A
// config that asks for postprocessing the muxer cannot do keeps the classic
// path so nothing is silently dropped.
func (m *Manager) download(ctx context.Context, uid int, job *format.Job, prefix []string, stagingDir, outDir string) error {
	m.mu.Lock()
	ffmpegPath := m.FFmpegPath
	subCfg := m.subtitles
	m.mu.Unlock()

	subActive := subCfg.Enabled && strings.TrimSpace(job.SubtitleLang) != ""
	mergeable := job.NativeMP4Merge(m.MergeFormat)
	forced := m.NativeMerge || ffmpegPath == ""
	if mergeable && !subActive && (forced || !m.UserPostProcessing) {
		err := m.hybridDownload(ctx, uid, job, prefix, stagingDir, outDir)
		if err == nil {
			return nil
		}
		var mergeErr mergeFailure
		if ffmpegPath == "" || !errors.As(err, &mergeErr) {
			return err
		}
		if m.OnLine != nil {
			m.OnLine(uid, "native merge failed, retrying through ffmpeg: "+mergeErr.Error())
		}
	}
	if job.HasSeparateStreams() && ffmpegPath == "" {
		return fmt.Errorf(
			"merging %s + %s into %s needs ffmpeg, which is not installed; pick a muxed format or install ffmpeg",
			job.VideoID, job.AudioID, familyOrMP4(m.MergeFormat))
	}
	if subActive && subCfg.Mode == "embed" && ffmpegPath == "" {
		return fmt.Errorf("embeber subtítulos necesita ffmpeg; instalalo o cambiá el modo a descarga aparte (.srt)")
	}

	cmd := DownloadCommand(prefix, *job, stagingDir, subCfg)
	if ffmpegPath == "" {
		cmd = NeutralDownloadCommand(prefix, *job, stagingDir, subCfg)
	}
	weights := mergeWeightsFor(job)
	separate := job.HasSeparateStreams()
	seenStream, stage := false, 0
	stagedPath := ""
	sink := &lineSink{manager: m, uid: uid}
	err := m.execute(ctx, uid, cmd,
		func(progress Progress) {
			percent := progress.Percent
			if separate {
				percent = weightedPercent(weights, stage, progress.Percent)
			}
			job.Percent = percent
			job.Speed = progress.Speed
			job.ETA = progress.ETA
			job.Size = progress.Size
			if progress.PartTotal > 0 {
				job.PartCurrent = progress.PartCurrent
				job.PartTotal = progress.PartTotal
			}
		},
		func(line string) {
			destination := destinationPath(line)
			if separate && (destination != "" || alreadyDownloadedPath(line) != "") {
				if seenStream {
					stage = 1
				}
				seenStream = true
			}
			if destination != "" {
				stagedPath = destination
			}
			if path := alreadyDownloadedPath(line); path != "" {
				stagedPath = path
			}
			if merged := mergedPath(line); merged != "" {
				stagedPath = merged
			}
			sink.forward(line)
		})
	if err != nil {
		return err
	}
	if stagedPath == "" {
		return fmt.Errorf("yt-dlp did not report the output file")
	}
	finalPath, err := m.finalizeStagedFile(uid, stagedPath, outDir)
	if err != nil {
		return err
	}
	job.Path = finalPath
	return nil
}

// hybridDownload fetches the video and the audio as two single-stream runs and
// merges them in Go, reporting one weighted percent for the pair.
func (m *Manager) hybridDownload(ctx context.Context, uid int, job *format.Job, prefix []string, stagingDir, outDir string) error {
	sink := &lineSink{manager: m, uid: uid}
	weights := mergeWeightsFor(job)
	var videoPath, audioPath string
	finished := false
	defer func() {
		if finished {
			return
		}
		if videoPath != "" {
			os.Remove(videoPath + mergeSuffix)
		}
		if audioPath != "" && audioPath != videoPath {
			os.Remove(audioPath)
		}
		if videoPath != "" {
			os.Remove(videoPath)
		}
	}()

	alreadyDownloaded := false
	err := m.execute(ctx, uid, StreamCommand(prefix, *job, stagingDir, job.VideoID),
		func(progress Progress) {
			job.Percent = weightedPercent(weights, 0, progress.Percent)
			job.Speed = progress.Speed
			job.ETA = progress.ETA
			job.Size = progress.Size
			if progress.PartTotal > 0 {
				job.PartCurrent = progress.PartCurrent
				job.PartTotal = progress.PartTotal
			}
		},
		func(line string) {
			if destination := destinationPath(line); destination != "" {
				videoPath = destination
			}
			if destination := alreadyDownloadedPath(line); destination != "" {
				videoPath = destination
				alreadyDownloaded = true
			}
			sink.forward(line)
		})
	if err != nil {
		return err
	}
	if videoPath == "" {
		return fmt.Errorf("yt-dlp did not report the video file")
	}
	job.Path = videoPath
	if alreadyDownloaded {
		// A previous run left the finished file in place; there is nothing to
		// merge and downloading the audio again would duplicate it.
		finalPath, err := m.finalizeStagedFile(uid, videoPath, outDir)
		if err != nil {
			return err
		}
		job.Path = finalPath
		finished = true
		return nil
	}
	m.emit(uid)

	err = m.execute(ctx, uid, StreamCommand(prefix, *job, stagingDir, job.AudioID),
		func(progress Progress) {
			job.Percent = weightedPercent(weights, 1, progress.Percent)
			job.Speed = progress.Speed
			job.ETA = progress.ETA
			job.Size = progress.Size
			if progress.PartTotal > 0 {
				job.PartCurrent = progress.PartCurrent
				job.PartTotal = progress.PartTotal
			}
		},
		func(line string) {
			if destination := destinationPath(line); destination != "" {
				audioPath = destination
			}
			if destination := alreadyDownloadedPath(line); destination != "" {
				audioPath = destination
			}
			sink.forward(line)
		})
	if err != nil {
		return err
	}
	if audioPath == "" {
		return fmt.Errorf("yt-dlp did not report the audio file")
	}

	sink.forward("merging video and audio in Go")
	job.Percent = 99
	m.emit(uid)

	merged := videoPath + mergeSuffix
	merge := m.Merge
	if merge == nil {
		merge = remux.MergeMP4
	}
	if err := merge(videoPath, audioPath, merged); err != nil {
		return mergeFailure{err: err}
	}
	if err := replaceFile(merged, videoPath); err != nil {
		return err
	}
	if audioPath != videoPath {
		os.Remove(audioPath)
	}
	finalPath, err := m.finalizeStagedFile(uid, videoPath, outDir)
	if err != nil {
		return err
	}
	job.Path = finalPath
	job.Percent = 100
	finished = true
	return nil
}

// execute runs one yt-dlp process, feeding progress lines to onProgress and
// every other non-empty line to onLine.
func (m *Manager) execute(ctx context.Context, uid int, cmd []string,
	onProgress func(Progress), onLine func(string)) error {
	spawn := m.Spawn
	if spawn == nil {
		spawn = DefaultSpawn
	}
	process, err := spawn(ctx, cmd, ChildEnv(nil))
	if err != nil {
		return err
	}

	reader := bufio.NewReaderSize(process, 64*1024)
	lastError := ""
	for {
		line, readErr := reader.ReadString('\n')
		if line != "" {
			trimmed := strings.TrimRight(line, "\r\n")
			if strings.HasPrefix(trimmed, "ERROR:") {
				lastError = strings.TrimSpace(trimmed[len("ERROR:"):])
			}
			if progress := ParseProgress(trimmed); progress != nil {
				onProgress(*progress)
				m.emit(uid)
			} else {
				onLine(trimmed)
			}
		}
		if readErr != nil {
			break
		}
	}
	waitErr := process.Wait()
	if waitErr != nil {
		if lastError != "" {
			return &exitFailure{message: lastError, code: exitCode(waitErr)}
		}
		return waitErr
	}
	return nil
}

const mergeSuffix = ".ytd-merge"

// lineSink forwards a bounded number of non-progress lines for one job.
type lineSink struct {
	manager   *Manager
	uid       int
	forwarded int
	last      string
}

func (s *lineSink) forward(line string) {
	s.forwarded, s.last = s.manager.forwardLine(s.uid, line, s.forwarded, s.last)
}

// streamWeights splits the single progress bar between a video and an audio
// stream. The two add up to 1.
type streamWeights struct {
	video float64
	audio float64
}

// weightedPercent maps one stream's percentage into the pair's overall
// percentage: stage 0 is the video (fetched first) and stage 1 is the audio.
func weightedPercent(weights streamWeights, stage int, percent float64) float64 {
	if stage == 0 {
		return percent * weights.video
	}
	return weights.video*100 + percent*weights.audio
}

// mergeWeightsFor splits the single progress bar between the two downloads by
// expected size, falling back to 80/20 when a size is unknown.
func mergeWeightsFor(job *format.Job) streamWeights {
	var videoSize, audioSize int64
	if video := job.Video(); video != nil && video.Size != nil {
		videoSize = *video.Size
	}
	if audio := job.Audio(); audio != nil && audio.Size != nil {
		audioSize = *audio.Size
	}
	if videoSize > 0 && audioSize > 0 {
		total := float64(videoSize + audioSize)
		return streamWeights{video: float64(videoSize) / total, audio: float64(audioSize) / total}
	}
	return streamWeights{video: 0.8, audio: 0.2}
}

// destinationPath extracts the file yt-dlp is writing.
func destinationPath(line string) string {
	const marker = "Destination:"
	index := strings.Index(line, marker)
	if index < 0 {
		return ""
	}
	return strings.TrimSpace(line[index+len(marker):])
}

// alreadyDownloadedPath extracts the file yt-dlp skipped as complete.
func alreadyDownloadedPath(line string) string {
	const prefix = "[download] "
	const suffix = " has already been downloaded"
	if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, suffix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(line, prefix), suffix))
}

// replaceFile puts source at target, replacing it. The rename-overwrite does
// not work on Windows, so the target is removed first.
func replaceFile(source, target string) error {
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		return err
	}
	return os.Rename(source, target)
}

func familyOrMP4(container string) string {
	if family := format.ContainerFamily(container); family != "" {
		return family
	}
	return "mp4"
}

// mergedPath is the file yt-dlp reports when it joins a video and an audio
// stream. The per-stream Destination lines point at files it deletes, so the
// merged name is the only one worth showing.
func mergedPath(line string) string {
	const marker = "[Merger] Merging formats into "
	if !strings.HasPrefix(line, marker) {
		return ""
	}
	return strings.Trim(strings.TrimSpace(line[len(marker):]), `"`)
}

// maxForwardedLines bounds the yt-dlp chatter that reaches the UI log for one
// download. The first lines are the ones that explain an idle transfer, and a
// chatty one must not evict the rest of the log.
const maxForwardedLines = 40

// forwardLine hands one non-progress line to OnLine, skipping blanks, repeats
// and anything past the cap. It returns the updated counters.
func (m *Manager) forwardLine(uid int, line string, forwarded int, last string) (int, string) {
	if m.OnLine == nil || line == "" || line == last || forwarded >= maxForwardedLines {
		return forwarded, last
	}
	m.OnLine(uid, line)
	return forwarded + 1, line
}

// mergeFailure wraps an error from the pure-Go muxer so the pool can tell it
// from a download failure and retry through ffmpeg when one is available.
type mergeFailure struct {
	err error
}

func (e mergeFailure) Error() string { return "merge video and audio: " + e.err.Error() }
func (e mergeFailure) Unwrap() error { return e.err }

type exitFailure struct {
	message string
	code    int
}

func (e *exitFailure) Error() string {
	if e.code > 0 {
		return fmt.Sprintf("exit %d: %s", e.code, e.message)
	}
	return e.message
}

func exitCode(err error) int {
	var exit *exec.ExitError
	if asExitError(err, &exit) {
		return exit.ExitCode()
	}
	return -1
}

func truncate(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func (m *Manager) emit(uid int) {
	if m.OnUpdate == nil {
		return
	}
	m.mu.Lock()
	job := m.jobs[uid]
	var snapshot format.Job
	if job != nil {
		snapshot = *job
	}
	m.mu.Unlock()
	m.OnUpdate(snapshot)
}

// Cancel terminates a running or queued job and marks it cancelled. It reports
// whether the job was actually running or waiting.
func (m *Manager) Cancel(uid int) bool {
	m.mu.Lock()
	cancel, running := m.running[uid]
	job := m.jobs[uid]
	wasQueued := m.queued[uid]
	wasPaused := job != nil && job.Status == format.Paused
	if (running || wasQueued || wasPaused) && job != nil {
		job.Status = format.Cancelled
		job.Speed = ""
		job.ETA = ""
	}
	if wasQueued {
		delete(m.queued, uid)
	}
	m.mu.Unlock()
	if running {
		cancel()
		m.emit(uid)
		return true
	}
	if wasQueued {
		m.ClearStaging(uid)
		m.emit(uid)
		m.mu.Lock()
		delete(m.jobs, uid)
		m.mu.Unlock()
		return true
	}
	if wasPaused {
		m.ClearStaging(uid)
		m.emit(uid)
		return true
	}
	return false
}

// Pause stops a running or queued job without discarding staged data. The job
// stays in the manager so it can be resumed by submitting it again.
func (m *Manager) Pause(uid int) bool {
	m.mu.Lock()
	cancel, running := m.running[uid]
	job := m.jobs[uid]
	wasQueued := m.queued[uid]
	if (running || wasQueued) && job != nil {
		job.Status = format.Paused
		job.Speed = ""
		job.ETA = ""
	}
	if wasQueued {
		delete(m.queued, uid)
	}
	m.mu.Unlock()
	if running {
		cancel()
		m.emit(uid)
		return true
	}
	if wasQueued {
		m.emit(uid)
		return true
	}
	return false
}

// KillAll terminates every running job, used when the app exits.
func (m *Manager) KillAll() {
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.running))
	for _, cancel := range m.running {
		cancels = append(cancels, cancel)
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// Wait blocks until every submitted job finished.
func (m *Manager) Wait() { m.wg.Wait() }

// Busy reports whether anything is running or queued.
func (m *Manager) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.running) > 0 {
		return true
	}
	for _, queued := range m.queued {
		if queued {
			return true
		}
	}
	return false
}

// RunningCount is how many jobs hold a slot right now.
func (m *Manager) RunningCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.running)
}

// MaxObserved is the peak concurrency seen, used by the tests.
func (m *Manager) MaxObserved() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.maxObserved
}

// Snapshot returns a copy of a job's current state.
func (m *Manager) Snapshot(uid int) (format.Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	job, ok := m.jobs[uid]
	if !ok {
		return format.Job{}, false
	}
	return *job, true
}

// asExitError unwraps an error chain looking for *exec.ExitError.
func asExitError(err error, target **exec.ExitError) bool {
	for err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			*target = exit
			return true
		}
		unwrapper, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = unwrapper.Unwrap()
	}
	return false
}
