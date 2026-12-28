package serato

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func FindLibrary(volume string) (Library, error) {
	music, err := windows.KnownFolderPath(windows.FOLDERID_Music, 0)
	if err != nil {
		return Library{}, err
	}
	local, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return Library{}, err
	}
	lib := Library{
		Serato:   filepath.Join(music, "_Serato_"),
		Database: filepath.Join(local, "Serato", "Library"),
		Backups:  music,
		Music:    music,
		Folders:  func() []string { return seratoFolders(filepath.Join(music, "_Serato_")) },
	}
	// for an external drive, Serato uses <drive>\_Serato_
	if !strings.EqualFold(volume, filepath.VolumeName(local)) {
		lib.Serato = volume + `\_Serato_`
	}
	return lib, nil
}

// seratoFolders returns the _Serato_ folder of this computer, and those of the
// other drives that hold crates. Network drives are left out: Serato does not
// use them, and they can be slow to answer.
func seratoFolders(local string) []string {
	var out []string
	add := func(dir string) {
		if info, err := os.Stat(filepath.Join(dir, "Subcrates")); err == nil && info.IsDir() {
			out = append(out, dir)
		}
	}
	add(local)
	drives, err := windows.GetLogicalDrives()
	if err != nil {
		return out
	}
	for i := range 26 {
		volume := string(rune('A'+i)) + ":"
		if drives&(1<<i) == 0 || strings.EqualFold(volume, filepath.VolumeName(os.Getenv("LOCALAPPDATA"))) {
			continue
		}
		root, err := windows.UTF16PtrFromString(volume + `\`)
		if err != nil {
			continue
		}
		if kind := windows.GetDriveType(root); kind == windows.DRIVE_FIXED || kind == windows.DRIVE_REMOVABLE {
			if dir := volume + `\_Serato_`; PathKey(dir) != PathKey(local) {
				add(dir)
			}
		}
	}
	return out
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

// OpenSerato starts Serato without waiting for it to close.
func OpenSerato() error {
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

// diskName is the letter of the drive of a folder.
func diskName(dir string) string { return strings.TrimSuffix(filepath.VolumeName(dir), ":") }

// driveOf returns the serial number of the drive of a path.
func driveOf(path string) (drive, error) {
	root, err := windows.UTF16PtrFromString(filepath.VolumeName(path) + `\`)
	if err != nil {
		return drive{}, err
	}
	var d drive
	err = windows.GetVolumeInformation(root, nil, 0, &d.serial, nil, nil, nil, 0)
	return d, err
}

// noManifest accepts the backups of the first version, which have none.
const noManifest = true

// LocalLibrary returns the library of this computer.
func LocalLibrary() (Library, error) {
	return FindLibrary(filepath.VolumeName(os.Getenv("LOCALAPPDATA")))
}
