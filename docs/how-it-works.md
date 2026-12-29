# How RiddimCrate works

This page explains what the program reads, what it writes, and how. File names point to the code.

## In short

| What | Where | Access |
| --- | --- | --- |
| Music files | The folder that you choose | Read only. A file you check can go to the Recycle Bin, or be repaired |
| Crates | `_Serato_\Subcrates\*.crate` | Read and written, Serato closed, after a backup |
| Serato 4 database | `%LOCALAPPDATA%\Serato\Library\master.sqlite` | Read only. Only replaced when you restore a backup |
| Settings and log | `%APPDATA%\RiddimCrate` | Read and written |
| Skill for an AI | `.claude\skills` or `.agents\skills`, in the user folder | Written only when you click Install |

It is written in Go, without cgo on Windows. On a Mac, cgo is only used for the window, in `internal/win/native_darwin.m`. The only libraries outside the standard one are `golang.org/x/sys` (Windows functions) and `golang.org/x/text` (accents).

## On a Mac

The rest of this page is written for Windows; this is what differs. The files are those that end with `_darwin.go`.

| What | On a Mac |
| --- | --- |
| Crates | `~/Music/_Serato_/Subcrates`, or `/Volumes/NAME/_Serato_/Subcrates` for the music of an external disk |
| Serato 4 database | `~/Library/Application Support/Serato/Library`, with `master.sqlite` and `root.sqlite` |
| Settings and log | `~/Library/Application Support/RiddimCrate` |
| Path in a crate | From the start of the disk, without the first `/`: `Users/me/Music/song.mp3`, or `Music/song.mp3` on an external disk |
| Accents | macOS can give an accented letter in two pieces. Paths are written with one, as Serato does, and compared in both forms. On exFAT, macOS lists but cannot open a name that another system wrote in two pieces: the track is shown under Problems, to rename on Windows |
| Window | A window of the program that shows the page with WebKit, the engine of Safari, and keeps nothing on the disk. Built without cgo: Google Chrome, in a private window without an address bar, or the default browser |
| Dragging a track | A drag of macOS that carries the address of the file, as from the Finder. It can only be copied, never moved |
| Removed files | The Trash, with `trashItemAtURL`, which never deletes a file instead |
| SQLite | The `sqlite3` command of macOS, with `-readonly` |
| Serato closed | No process is named exactly `Serato DJ Pro`. If the list cannot be read, nothing is changed |

- **Disks in a backup.** A disk is known by its UUID, not by its name. If another disk has its name, or if it is now mounted under another one, such as `NAME 1`, the restore is refused and nothing is changed. Two exFAT disks formatted in the same second have the same UUID, and cannot be told apart.
- **Open files.** An open file can be replaced on a Mac, so nothing would stop a restore while Serato runs. The program checks again that Serato is closed after each backup, and just before the files are exchanged.
- **Files that macOS adds.** On exFAT, macOS keeps a `._name` file next to some files. These, the Trash of a disk and the index of Spotlight are never taken for crates or tracks, and are not backed up. The program removes those that macOS puts next to the files that it writes, if they hold only the mark of macOS (`com.apple.provenance`): one with a tag or a comment stays. On Windows, `._name.crate` is not taken for a crate either.
- **Other system.** The backups made on Windows are not listed on a Mac, nor the reverse: their folders do not exist there. The Serato backups tab says when there are some.
- **The small window.** A second window of the program takes the page. It stays above the others, and is also set to show above a program in full screen, without any permission. It never takes the keyboard, and a click or a drag works in it while Serato stays in front. macOS only allows it above a full screen for a program without an icon in the Dock: the icon goes away while the window is small.
- **The application.** `tools/macapp` puts the programs for Intel and Apple chips together in `RiddimCrate.app`, with the icon and the texts that macOS shows when it asks to allow a disk or a folder. It is signed without an account of Apple (an "ad hoc" signature), so macOS does not know who made it, and takes each version for a new program. Started from the Finder, it shows its errors in a dialog. macOS gives it a folder dropped on its icon in a message, not on the command line, also while it is open.
- **Without cgo.** Dragging a track and the small window are not available, and their buttons are hidden.

## The window

`internal/gui`

The program starts a small web server on `127.0.0.1`, on a free port, and shows its page in a window of its own. The page, `ui.html`, and its French texts, `fr.json`, are inside the `.exe`.

- The address contains a random token, new at each start. A request without it, or for another host, is refused, so another web page cannot use the server.
- The page and the program exchange JSON, on addresses such as `/api/match`.
- The page keeps one connection open, `/events`. It receives the state of Serato every 2 seconds. When it closes, the window was closed, and the program stops.
- The window is made by `internal/win/native_windows.go`, and the page is drawn in it by WebView2, the engine of Edge that comes with Windows 11 and most Windows 10 (`webview_windows.go`). The program finds it in the registry and calls it directly, so it stays a single `.exe` and downloads nothing.
- The page is private: its address and what it shows are not kept. WebView2 has its own files in `%LOCALAPPDATA%\RiddimCrate\WebView2`, which can be deleted when the program is closed.
- If the program stops by itself, the reason is in `%APPDATA%\RiddimCrate\riddimcrate-crash.txt`. It stays on the computer.
- Without WebView2, or if it does not start, the page opens in Microsoft Edge, in a private window without an address bar, or else in the default browser.
- Since Windows 11 24H2, a double-click no longer shows a black console before the window. The program asks for it in its manifest, made by `tools/resources`. In a terminal, it still writes there.

## Reading the music

`internal/music/index.go`, `tags.go`, `sound.go`

The program goes through the folder, then reads the MP3s, up to 8 at a time. Other formats are listed, but their tags are not read. A file whose size and date did not change is not read again while the window is open.

### The ID3 tag

An MP3 usually starts with an ID3v2 tag: `ID3`, a version, a size, then a series of frames, each with a name and a size. The program reads versions 2.2, 2.3 and 2.4 itself:

| Frame (2.3 and 2.4) | Content |
| --- | --- |
| `TIT2`, `TPE1` | Title, artist |
| `TBPM` | BPM, kept if it is from 40 to 250 |
| `TKEY` | Key, converted to Camelot notation: `Am` becomes `8A` |
| `GEOB` | Data of Serato, see below |

The file is read by blocks of 16 KB, so most need a single read, and pictures are skipped without being read. Without a title, the name of the file is used.

### What Serato adds

Serato writes its own data in the MP3, in `GEOB` frames:

- `Serato Autotags`: the BPM, as text. It is used when `TBPM` is missing.
- `Serato BeatGrid`: only its presence is noted.
- `Serato Markers2`: cue points and loops, in base64. Each entry has a type (`CUE` or `LOOP`), a size, a number, a position in milliseconds, a color and a name. The format was documented by [Holzhaus/serato-tags](https://github.com/Holzhaus/serato-tags).

RiddimCrate does not compute BPMs or keys: it uses those that are written there.

### Riddim and version

- The riddim comes from the name of the folder: `93 PEPPERSEED RIDDIM (1994)` gives `pepperseed`.
- Remix, Intro, Clean, Raw and the others come from words in the title and the name of the file.

## Reading the history of Serato

`internal/gui/live.go`, `top.go`, `internal/win/sqlite_windows.go`

Serato DJ Pro 4 keeps its library in an SQLite database, `master.sqlite`. RiddimCrate reads one table for the tracks, `history_entry`, with one line for each track sent to a deck, and `history_session` to find the current evening.

Windows comes with SQLite, in `winsqlite3.dll`. The program calls it directly:

1. `sqlite3_open_v2` with the flag `SQLITE_OPEN_READONLY`: SQLite then refuses any change.
2. `sqlite3_prepare_v2` and `sqlite3_step`, to run one `SELECT` and get its lines.
3. `sqlite3_finalize` and `sqlite3_close`, at once, so that Serato never waits.

**Live now** reads the session that is still open, every second, only while Serato runs. The columns are the deck, the start and end times, the path, the artist, the title, the BPM and the key.

**Dragging a track** starts in the page, but a web page cannot give a file of the disk to another program. When a handle is dragged, the program starts a real Windows drag of that file, as File Explorer would, and Serato receives it. Only a copy is allowed, so the file cannot be moved.

**Most played** counts the lines of the whole history. A track that was not marked as played, or that left the deck after less than 30 seconds, does not count. While Serato is open, the database is read in place. While it is closed, the program reads a temporary copy, because opening the original could leave files next to it. A song whose file was moved or removed is found again by its artist and title, or else by its file name.

**Past events** (`evenings.go`) lists the sessions in which a track was played. One session is one line of `history_session`, so closing Serato in the middle of a night makes two. The time of a track is its end minus its start: it is the time on the deck, even stopped, and not the time it was played. A track that stays on a stopped deck gets a long time, so the length of the file is shown next to it. A short time is sure: the track was not played longer. Those under 30 seconds are shown but unchecked. Saving uses the same crates as **Build a set**; a crate holds a track once, so one that was played twice stays at its first place.

The structure of this database is not documented by Serato, and could change in a later version.

## Choosing what to play next

`internal/music/match.go`, `set.go`

Two tracks are compared by:

1. their riddim, which comes first;
2. their key: the same Camelot number, or the next or previous one with the same letter;
3. their tempo: half and double count as the same, so 75 goes with 150.

**The tempo gap** is chosen in **Live now** and in **Find matches**: 1, 2, 3, 5 or 8 BPM. It applies around the tempo, its half and its double. After a track at 70 with a gap of 5, the tracks from 65 to 75 are listed, and those from 130 to 150. A track at 140 is then shown as "same BPM", and one at 144 as "+2 BPM", as it is heard at 72. The program cannot tell a fast track from one that was analyzed at twice its tempo. **Build a set** has no such choice: it looks for the next track within 3 BPM, then within 6 if there is none.

**Where it searches:** in the music folder chosen at the top of the window, with its subfolders, also on an external drive. The crates and the rest of the Serato library are not searched. **Find matches** can be limited to some of these folders.

**Without a BPM,** a track is only suggested when it is on the same riddim. As tags are only read in MP3s, this is the case of all the other formats. For the track that is playing, the BPM and the key in the history of Serato are used when its file has none.

**Live now** leaves out the songs already played in the evening, and shows the 40 best.

A set is built one track at a time. Each candidate gets a score from the same rules, the wanted tempo, and penalties for an artist who was just there or a riddim that was already left. The best one is added if its sound is not damaged.

When you ask for other tracks in the set, 8 at most, the program first puts them in the order with the easiest tempos and keys, then fills the space between them. One that cannot be linked is reported.

The set is then compared with those saved in `Auto - Sets` (`alike.go`). Those that already have half of its tracks or more are shown, the closest first. Another file of the same song, by artist and title, counts as the same track. It is only a warning. A set that you moved out of `Auto - Sets` in Serato is not compared.

## The commands for an AI

`args.go`, `sets.go`, `skills/riddimcrate-set`

`-find`, `-folders`, `-list`, `-list-riddim` and `-set` print JSON and write nothing. Each track has a short id, the start of the SHA-256 of its path, that `-set` and `-save-set` accept. `-save-set` follows the same steps as the window: Serato closed, a backup, then the crate and the log.

The skill is a text file that explains these commands to an AI. There is no AI in RiddimCrate, and no key or account to give it. The file is inside the `.exe`. The Settings tab writes it where the AI looks for skills, and adds the folder of the program so that the AI finds it (`internal/gui/skill.go`). A different file that was there goes to the Recycle Bin. See [Build a set with an AI](https://fgouteroux.github.io/riddim-crate/with-an-ai.html).

## Finding duplicates

`internal/music/duplicates.go`, `sound.go`

Names and tags are not used: the program compares the sound, without the tags.

1. It groups the files whose sound has exactly the same size.
2. In each group, it computes a SHA-256 of three blocks of 64 KB: the start, the middle and the end.
3. Before a file is removed, the whole sound is compared.

So the same song in 320 and in 128 kbit/s is not a duplicate. Those are listed apart, by artist and title.

Files, and the backups that you delete, go to the Recycle Bin with the Windows function `SHFileOperationW`. Nothing is removed on a drive that has no Recycle Bin.

Some MP3 files are wrapped in a WAV: tags, then a `RIFF` header, then MP3 sound. The repair copies the tags and the content of the `data` part, byte for byte, to a new file in the same folder. The copy is read again and checked before the original goes to the Recycle Bin, then it takes the name of the original, so the crates do not change.

## Reading and writing crates

`internal/serato/crate.go`, `moved.go`

There is one `.crate` file for each crate. A subcrate has the name of its parents, separated by `%%`: `Reggae%%Roots.crate`. The file is a series of blocks: a name of 4 letters, a size on 4 bytes, then the data.

```
vrsn  "1.0/Serato ScratchLive Crate"
otrk                                    one for each track
  ptrk  "Music/Reggae/song.mp3"         its path, without the drive letter
```

Texts are in UTF-16, and numbers start with their largest byte. Blocks that the program does not know are kept as they are.

When you move a crate in Serato, its file is renamed. The program finds it again by its content: nearly all its tracks must be in the folder.

## Before anything is changed

`internal/job`, `internal/serato/library.go`

1. Serato must be closed: the program looks for `Serato DJ Pro.exe` in the list of processes.
2. The start of the operation is written in the log. If that fails, nothing is done.
3. For crates, `Subcrates`, `SmartCrates`, `database V2`, `neworder.pref` and the database are copied to a folder named `serato-backup-<date>`, in the Music folder or in the one chosen in the Serato backups tab. Serato keeps the crates of a track on the drive of that track, so the `_Serato_` folders of the other connected drives are copied too, each in a folder such as `Drive D`. A restore puts all of them back, and needs the same drives. If the backup folder is not there, for example because its drive is not connected, nothing is changed.
4. Then the crates are written, with a line in the log for each.

The Serato backups tab compares the `.crate` files of a backup with the present ones, by the paths of their tracks. This only reads, so Serato can stay open. If the drive of the backup is not connected, or if another drive has its letter, nothing is compared.

A restore first backs up the present state, copies everything next to the current files, then exchanges them by renaming. If a step fails, the previous files are put back.

## What leaves the computer

Nothing. The program makes no connection to the internet. The buttons of the About tab open your usual browser.

If you use the commands through an AI, that AI sends what they print, such as titles and folder names, to its own service.
