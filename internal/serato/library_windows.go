package serato

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Library tells where Serato keeps its files.
type Library struct {
	Serato   string // _Serato_ folder of the drive in use
	Database string // main Serato 4 database
	Backups  string // where to create backups
	Music    string // Music folder of Windows, where backups go by default

	// Folders lists the _Serato_ folders of the drives that are connected. Serato
	// keeps the crates of a track on the drive of that track, so a backup needs
	// them all. nil if there is only one.
	Folders func() []string
}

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

// SeratoRunning reports whether Serato is open.
func SeratoRunning() (bool, error) {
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

func CheckSeratoClosed() error {
	open, err := SeratoRunning()
	if err != nil {
		return fmt.Errorf("cannot check whether Serato is closed: %w", err)
	}
	if open {
		return errors.New("Serato is open. Close it, then try again")
	}
	return nil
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

// seratoItems are the parts of the _Serato_ folder that are backed up.
var seratoItems = []string{"Subcrates", "SmartCrates", "database V2", "neworder.pref"}

// Serato 4 also keeps a small database in the _Serato_ folder of an external
// drive. Its name in a backup is not the one of the main database.
const (
	driveDatabase      = "Library"
	savedDriveDatabase = "Drive Library"
)

// saveFolder copies what matters in a _Serato_ folder.
func saveFolder(from, to string) error {
	for _, name := range seratoItems {
		if err := copyTo(filepath.Join(from, name), filepath.Join(to, name)); err != nil {
			return err
		}
	}
	return copyTo(filepath.Join(from, driveDatabase), filepath.Join(to, savedDriveDatabase))
}

// others returns the _Serato_ folders to back up besides l.Serato, with the
// name of their folder in a backup.
func (l Library) others() []part {
	if l.Folders == nil {
		return nil
	}
	var out []part
	used := map[string]bool{PathKey(l.Serato): true}
	names := map[string]bool{}
	for _, dir := range l.Folders() {
		if used[PathKey(dir)] {
			continue
		}
		used[PathKey(dir)] = true
		base := "Drive " + strings.TrimSuffix(filepath.VolumeName(dir), ":")
		name := base
		for i := 2; names[name]; i++ {
			name = fmt.Sprintf("%s %d", base, i)
		}
		names[name] = true
		out = append(out, part{Serato: dir, dir: name})
	}
	return out
}

// Backup copies the Serato crates and databases to a new folder, with those of
// the other drives that are connected.
func (l Library) Backup() (saved string, err error) {
	if info, err := os.Stat(l.Backups); err != nil || !info.IsDir() {
		return "", fmt.Errorf("the backup folder %s is not there: connect its drive, or choose another folder in the Serato backups tab", l.Backups)
	}
	dir := filepath.Join(l.Backups, "serato-backup-"+time.Now().Format("2006-01-02-150405"))
	if err := os.Mkdir(dir, 0o755); err != nil {
		return "", err
	}
	defer func() {
		if err != nil { // for example when the drive is full
			os.RemoveAll(dir)
			saved = ""
		}
	}()
	if err := saveFolder(l.Serato, dir); err != nil {
		return "", err
	}
	others := l.others()
	for _, o := range others {
		if err := os.Mkdir(filepath.Join(dir, o.dir), 0o755); err != nil {
			return "", err
		}
		if err := saveFolder(o.Serato, filepath.Join(dir, o.dir)); err != nil {
			return "", err
		}
	}
	if err := copyTo(l.Database, filepath.Join(dir, filepath.Base(l.Database))); err != nil {
		return "", err
	}
	return dir, l.writeManifest(dir, others)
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

// LocalLibrary returns the library of this computer.
func LocalLibrary() (Library, error) {
	return FindLibrary(filepath.VolumeName(os.Getenv("LOCALAPPDATA")))
}
