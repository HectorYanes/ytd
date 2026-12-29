package ui

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/atotto/clipboard"

	"ytd/internal/format"
)

var (
	// writeClipboard is clipboard.WriteAll behind a variable so tests never
	// touch the host clipboard.
	writeClipboard = clipboard.WriteAll
	// runFolderOpener starts the platform file manager; tests replace it so
	// they never open a window or depend on xdg-open being installed.
	runFolderOpener = func(name string, args ...string) error {
		return exec.Command(name, args...).Run()
	}
)

// folderOpener picks the command that reveals path in the platform's file
// manager. The path is always passed as an argument, never through a shell.
func folderOpener(goos, path string) (string, []string) {
	switch goos {
	case "darwin":
		return "open", []string{"-R", path}
	case "windows":
		return "explorer", []string{"/select," + path}
	default:
		return "xdg-open", []string{filepath.Dir(path)}
	}
}

// completedPath returns the focused row's downloaded path, notifying when the
// row is missing or has no finished file.
func (m *Model) completedPath() (string, bool) {
	job := m.focusedJob()
	if job == nil {
		m.writeLog("warn", "Nada seleccionado.")
		m.notifyWarn("Nada seleccionado.")
		return "", false
	}
	if job.Status != format.Done || strings.TrimSpace(job.Path) == "" {
		m.writeLog("warn", "Esa fila no tiene un archivo descargado.")
		m.notifyWarn("Esa fila no tiene un archivo descargado.")
		return "", false
	}
	return job.Path, true
}

// openJobFolder reveals a completed row's file in the platform file manager.
func (m *Model) openJobFolder() {
	path, ok := m.completedPath()
	if !ok {
		return
	}
	name, args := folderOpener(runtime.GOOS, path)
	if err := runFolderOpener(name, args...); err != nil {
		m.writeLog("warn", "abrir carpeta: "+err.Error())
		m.notifyError("No se pudo abrir la carpeta: " + err.Error())
	}
}

// copyJobPath copies a completed row's full path to the clipboard.
func (m *Model) copyJobPath() {
	path, ok := m.completedPath()
	if !ok {
		return
	}
	if err := writeClipboard(path); err != nil {
		m.writeLog("warn", "copiar ruta: "+err.Error())
		m.notifyError("No se pudo copiar la ruta: " + err.Error())
		return
	}
	m.notify("Ruta copiada: " + path)
}
