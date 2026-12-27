package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// library tells where Serato keeps its files.
type library struct {
	serato   string // _Serato_ folder of the drive in use
	database string // main Serato 4 database
	backups  string // where to create backups
}

func findLibrary(volume string) (library, error) {
	music, err := windows.KnownFolderPath(windows.FOLDERID_Music, 0)
	if err != nil {
		return library{}, err
	}
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return library{}, err
	}
	lib := library{
		serato:   filepath.Join(music, "_Serato_"),
		database: filepath.Join(local, "Serato", "Library"),
		backups:  music,
	}
	// for an external drive, Serato uses <drive>\_Serato_
	if !strings.EqualFold(volume, filepath.VolumeName(local)) {
		lib.serato = volume + `\_Serato_`
	}
	return lib, nil
}

// seratoRunning reports whether Serato is open.
func seratoRunning() (bool, error) {
	id, err := seratoProcess()
	return id != 0, err
}

// seratoProcess looks for Serato in the list of processes; 0 if it is closed.
func seratoProcess() (uint32, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snapshot)
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "Serato DJ Pro.exe") {
			return entry.ProcessID, nil
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return 0, err
	}
	return 0, nil
}

func checkSeratoClosed() error {
	open, err := seratoRunning()
	if err != nil {
		return fmt.Errorf("cannot check whether Serato is closed: %w", err)
	}
	if open {
		return errors.New("Serato is open. Close it, then try again")
	}
	return nil
}

// openSerato starts Serato without waiting for it to close.
func openSerato() error {
	programs, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return err
	}
	dir := filepath.Join(programs, "Serato", "Serato DJ Pro")
	cmd := exec.Command(filepath.Join(dir, "Serato DJ Pro.exe"))
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// showInExplorer opens the folder of a file, with the file selected.
func showInExplorer(file string) error {
	dir, err := windows.GetWindowsDirectory()
	if err != nil {
		return err
	}
	exe := filepath.Join(dir, "explorer.exe")
	cmd := exec.Command(exe)
	// Explorer has its own quoting; a file name cannot contain a quote
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + exe + `" /select,"` + file + `"`}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// seratoItems are the parts of the _Serato_ folder that are backed up.
var seratoItems = []string{"Subcrates", "SmartCrates", "database V2", "neworder.pref"}

// backup copies the Serato crates and databases to a new folder.
func (l library) backup() (string, error) {
	dir := filepath.Join(l.backups, "serato-backup-"+time.Now().Format("2006-01-02-150405"))
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", err
	}
	for _, name := range seratoItems {
		if err := copyTo(filepath.Join(l.serato, name), filepath.Join(dir, name)); err != nil {
			return "", err
		}
	}
	if err := copyTo(l.database, filepath.Join(dir, filepath.Base(l.database))); err != nil {
		return "", err
	}
	return dir, l.writeManifest(dir)
}

// volumeSerial returns the serial number of the drive of a path.
func volumeSerial(path string) (uint32, error) {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	if err != nil {
		return 0, err
	}
	var serial uint32
	err = windows.GetVolumeInformation(root, nil, 0, &serial, nil, nil, nil, 0)
	return serial, err
}

// copyTo copies a file or a folder; a missing source is ignored.
func copyTo(src, dst string) error {
	info, err := os.Stat(src)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if info.IsDir() {
		return os.CopyFS(dst, os.DirFS(src))
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}
