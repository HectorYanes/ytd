package ytdlp

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ytd/internal/store"
)

// StagingDir is the scratch directory a job downloads into: its own
// subdirectory under the manager's StagingRoot (or the per-user default).
func (m *Manager) StagingDir(uid int) string {
	m.mu.Lock()
	root := m.StagingRoot
	m.mu.Unlock()
	if root == "" {
		root = store.StagingDir()
	}
	return filepath.Join(root, strconv.Itoa(uid))
}

// ClearStaging removes a job's staging directory and everything in it.
func (m *Manager) ClearStaging(uid int) {
	os.RemoveAll(m.StagingDir(uid))
}

// finalizeStagedFile copies a completed file from the staging dir into outDir,
// preserving its path relative to the staging dir. It refuses files outside the
// staging dir, copies atomically (temp in the destination dir then rename), and
// removes the job's staging dir on success.
func (m *Manager) finalizeStagedFile(uid int, stagedPath, outDir string) (string, error) {
	stagingDir := m.StagingDir(uid)
	relative, err := stagedRelativePath(stagingDir, stagedPath)
	if err != nil {
		return "", err
	}
	target := filepath.Join(outDir, relative)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if err := copyFileAtomic(stagedPath, target); err != nil {
		return "", err
	}
	m.ClearStaging(uid)
	return target, nil
}

func stagedRelativePath(stagingDir, stagedPath string) (string, error) {
	stagingDir = filepath.Clean(stagingDir)
	stagedPath = filepath.Clean(stagedPath)
	relative, err := filepath.Rel(stagingDir, stagedPath)
	if err != nil {
		return "", err
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("staged file %q is outside %q", stagedPath, stagingDir)
	}
	return relative, nil
}

func copyFileAtomic(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()

	temp, err := os.CreateTemp(filepath.Dir(target), ".ytd-copy-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tempName)
		}
	}()

	if _, err := io.Copy(temp, input); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempName, target); err != nil {
		if removeErr := os.Remove(target); removeErr != nil && !os.IsNotExist(removeErr) {
			return err
		}
		if err := os.Rename(tempName, target); err != nil {
			return err
		}
	}
	cleanup = false
	return nil
}
