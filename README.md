# RiddimCrate

A companion for Serato DJ Pro, on Windows and Mac. It turns music folders into crates, suggests what to play next, and cleans up a large library.

It is a single program: nothing to install and no account. It works offline, collects no data, and nothing leaves the computer, unless you choose to [use it with an AI](#with-an-ai).

Presentation: [English](https://fgouteroux.github.io/riddim-crate/en.html), [français](https://fgouteroux.github.io/riddim-crate/)

![The Live now tab: the two decks, and the tracks that go well after the one that is playing](docs/img/en-live.png)

*The artists and songs in these pictures are made up.*

## What it does

| Tab | Purpose |
| --- | --- |
| **Import folders** | One crate per folder, with subcrates. Later imports only add the new tracks. Crates that were moved or renamed in Serato are recognized. |
| **Automatic crates** | Crates by BPM, and one with the MP3s that still have to be analyzed. |
| **Live now** | Follows the history of Serato and suggests tracks for the one that is playing. Drag a track by its handle to a deck, or click it to copy the title and show Serato. Can shrink to a small window that stays on top. |
| **Most played** | The tracks you play the most, from the history of Serato, to listen to and save as a crate. |
| **Past events** | What you played at each event, from the history of Serato, in order and with the time each track stayed on the deck. Uncheck what you do not want, then save the rest as a set. |
| **Find matches** | Tracks that go well after another: same riddim, close tempo, compatible key, and the quality you want. The tracks have a handle here too. |
| **Build a set** | A whole set from one first track, with the other tracks that you want in it, to adjust and save as a crate. It tells when a saved set already has half of these tracks or more. |
| **Duplicates** | The same recording in several folders, even when the names or tags differ. |
| **Problems** | Files that are unreadable, cut short, badly named, or without tags. An MP3 inside a WAV file can be repaired without loss. |
| **Clean copy** | Copies the music to another drive without the duplicates, with the crates. |
| **Rekordbox** | Playlists, BPM, keys, cue points and loops, in a file that rekordbox can import. |
| **Serato backups** | Puts the crates and the history of Serato back as they were before a change. You can see what a backup holds and what changed since, make one at any time, or delete one. Music files are not part of it. |
| **Log** | Everything that was removed or changed, with a search and filters. |
| **Settings** | Language, first tab to open, choices to remember, and the skill for an AI. |

A *riddim* is the instrumental of a reggae or dancehall song. Many artists record on the same one, so those songs mix easily. RiddimCrate finds it in the name of the folder, such as `Harbour Light Riddim`.

## Safety

- The sound is never modified. A repaired file is a new file, and the original goes to the Recycle Bin (the Trash on a Mac).
- A file is only removed if you ask for it and confirm, and it goes to the Recycle Bin.
- The Serato library is backed up before crates are written there, and whenever you ask. The crates of the external drives that are connected are included. Backups go to the Music folder, or to another one that you choose, for example on an external drive.
- Serato must be closed for anything that changes its library.
- Every change is written to a log, with its date and time. The Log tab shows it.

## Use

- **Windows**: [download RiddimCrate.exe](https://github.com/fgouteroux/riddim-crate/releases/latest/download/RiddimCrate.exe) (64-bit Windows 10 or 11).
- **Mac**: [download RiddimCrate-mac.zip](https://github.com/fgouteroux/riddim-crate/releases/latest/download/RiddimCrate-mac.zip) (macOS 13 or later), then see [On a Mac](#on-a-mac).

### On Windows

The program is not signed, so Windows may show a warning: click *More info*, then *Run anyway*.

Double-click it, or drag a music folder onto it. The window is in English or French; see the Settings tab.

To update, close RiddimCrate and replace the old file with the new one: your settings are kept. The [releases](https://github.com/fgouteroux/riddim-crate/releases) tell what is new. The About tab shows your version.

The program has its own window, which uses WebView2, a part of Windows 11 that most Windows 10 also have. Without it, the window opens in Microsoft Edge, or else in the default browser. Nothing is downloaded. It was tested with Serato DJ Pro 4.0.9.

It also works from the command line:

```powershell
.\RiddimCrate.exe -dry-run "E:\Music\REGGAE"   # show what would be done
.\RiddimCrate.exe -update "E:\Music\REGGAE"    # import, and add new tracks to existing crates
.\RiddimCrate.exe -find "murder she wrote"     # find tracks; the answer is in JSON, with their ids
.\RiddimCrate.exe -set ID1,ID2 -minutes 60     # build a set around these tracks, without saving it
.\RiddimCrate.exe -h                           # every option
```

The settings and the log are in `%APPDATA%\RiddimCrate`.

### On a Mac

It does the same as on Windows, and needs macOS 13 or later. The [same download](https://github.com/fgouteroux/riddim-crate/releases/latest/download/RiddimCrate-mac.zip) is for Intel and Apple chips, but **it was never run on an Apple chip yet** (M1 and later): [tell us](https://github.com/fgouteroux/riddim-crate/issues) if you try it.

1. Open `RiddimCrate-mac.zip`, and move `RiddimCrate.app` to the Applications folder.
2. Double-click it. It is not signed with an account of Apple, so macOS refuses the first time.
3. Open *System Settings*, then *Privacy & Security*. At the bottom, next to the message about RiddimCrate, click *Open Anyway*, and confirm. [Apple explains it](https://support.apple.com/guide/mac-help/mh40616/mac).
4. macOS may ask to let RiddimCrate read a disk or a folder: allow it for those that hold your music. It can ask again after an update.

To update, close RiddimCrate and replace the application: your settings are kept.

You can also drag a music folder onto its icon.

- Files that you remove go to the Trash. A disk without a Trash is refused.
- The program has its own window. Built without cgo, it opens Google Chrome instead, or else the default browser, without the small window, and a track cannot be dragged from there.
- Crates go to `~/Music/_Serato_` for the music of the Mac, and to `/Volumes/NAME/_Serato_` for an external disk. Network disks and read-only disks are left out.
- A backup made on Windows cannot be restored on a Mac, nor the reverse.
- The settings and the log are in `~/Library/Application Support/RiddimCrate`.

```sh
/Applications/RiddimCrate.app/Contents/MacOS/RiddimCrate -dry-run "/Volumes/NAME/Music/REGGAE"
```

It was tested on an Intel Mac with macOS 13 and Serato DJ Pro 4.0.10: an import, a restore, Live now, the small window and dropping a track on a deck with a real Serato library on an exFAT disk, and the rest with made-up music. Not tested yet: opening Serato, the folder dialog, the Finder and the log from the program, the first opening of the application after a download, and what macOS asks then. The program for Macs with an Apple chip is compiled, but was never run: the automatic tests run on Windows and on an Intel Mac.

### With an AI

Ask for a set in plain words, such as "one hour around Murder She Wrote and Bam Bam". The AI suggests songs of the same style, looks for them in your library with the commands `-find`, `-list` and `-set`, and saves the set with `-save-set` once you agree.

To set it up:

1. Open the Settings tab of RiddimCrate.
2. Under *Ask an AI for a set*, click *Install* next to your tool.
3. Restart the tool if it was open, then ask it for a set.

The AI must be able to run commands on your computer; a chat in a web page is not enough. Claude Code was tested. The ChatGPT desktop app with Codex, Copilot CLI and Gemini CLI read the same kind of file, but were not tested. [The guide](https://fgouteroux.github.io/riddim-crate/with-an-ai.html) ([en français](https://fgouteroux.github.io/riddim-crate/avec-une-ia.html)) says more.

What is installed is a text file, [`skills/riddimcrate-set/SKILL.md`](skills/riddimcrate-set/SKILL.md), in the open [Agent Skills](https://agentskills.io) format. It explains to the AI how to use RiddimCrate. The button shows *Update* when the file is not the one of your version.

This part is optional, and it is not offline: what you ask, and the titles, artists and folder names that are found, are sent to the AI. RiddimCrate itself still sends nothing.

## Limits

- It was tested with Serato DJ Pro 4, and not with Serato DJ Pro 5 yet.
- It never loads or starts a track by itself: you drop the track on the deck.
- It does not compute BPMs or keys. It uses those that Serato, or another program, wrote in the files. For suggestions, only the BPMs and keys of MP3s are read: a track in another format is suggested only when it is on the same riddim.
- It only suggests tracks of the music folder that you chose, with its subfolders, and not the rest of your Serato library.
- 70 and 140 BPM count as the same tempo, so a track at 140 can be suggested after one at 70. See [how tracks are compared](docs/how-it-works.md#choosing-what-to-play-next).
- Beatgrids are not exported to rekordbox.

## Build

With the version of Go given in `go.mod`:

```powershell
go build -trimpath -o RiddimCrate.exe .
```

On a Mac:

```sh
go build -trimpath -o RiddimCrate .
```

This needs the command line tools of Xcode, for the window: `xcode-select --install`. To make `RiddimCrate.app` and its zip, for both kinds of Macs:

```sh
go run ./tools/macapp
```

`rsrc_windows_amd64.syso` holds the icon, made from `icon.ico`, and what Windows shows in the properties of the program. After a change of the icon, or of the version in `internal/about`, make it again:

```powershell
go run ./tools/resources
```

## Code

[How it works](docs/how-it-works.md) explains what the program reads and writes, and how.

| Folder | Content |
| --- | --- |
| `main.go`, `args.go`, `sets.go`, `system_*.go` | Start of the program, and command line |
| `skills` | How an AI builds a set with the command line. The Settings tab installs it from the `.exe` |
| `internal/gui` | The window: the page `ui.html`, its French texts `fr.json`, and the local web server behind it |
| `internal/job` | What changes something: import, settings folder, log |
| `internal/music` | Reading of the tracks, matches, sets, duplicates, problems, clean copy, rekordbox |
| `internal/serato` | Crates, backup and restore of the Serato library |
| `internal/win` | What needs Windows or macOS: disks, Recycle Bin or Trash, windows, SQLite |
| `internal/disk` | The disk of a file, and its path as Serato writes it |
| `internal/about` | Version, and addresses of the project |
| `internal/fixture` | False music for the tests |
| `tools/resources` | Makes the icon and the properties of the program |

Each folder only uses those below it. The window is a web page served on `127.0.0.1` with a random token, so other pages cannot reach it.

## Tests

```powershell
go vet ./...
go test ./...
```

The tests use false music in temporary folders, and leave the settings of the user alone. Some more are run on demand, with an environment variable:

| Variable | Effect |
| --- | --- |
| `RIDDIMCRATE_MUSIC` | Folder of real music to try the searches on, read only |
| `RIDDIMCRATE_DEMO` | Empty folder where the demo of the pictures above is made. Create a file named `stop` there to end it |

```powershell
$env:RIDDIMCRATE_DEMO = 'C:\demo'
go test ./internal/gui -run TestServeDemo -v -timeout 60m
```

## License

[Apache License 2.0](LICENSE). The program also contains code from Go and two of its libraries, under [their own license](internal/about/license.go), which the About tab shows.

---

RiddimCrate is a personal project. It is not affiliated with Serato or AlphaTheta (rekordbox).
