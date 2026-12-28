# Build a set with an AI

[En français](avec-une-ia.md)

Ask an AI for a set in plain words. It knows the songs of a style or a time, RiddimCrate knows what is in your library and what can be mixed.

> Make me a one-hour party set, 90s and 2000s, a bit of rap, pop and theme tunes.

This is optional. The window of RiddimCrate does everything else without an AI.

## What you need

- RiddimCrate for Windows, newer than version 0.0.4. Open it once and choose your music folder: the AI uses the same one.
- An AI **that can run commands on your computer**, see the table below.
- The skill: one text file, [`SKILL.md`](../skills/riddimcrate-set/SKILL.md), that explains to the AI how to use RiddimCrate.

Keep `RiddimCrate.exe` in Documents, Downloads or on the desktop, so that the AI finds it. If it is elsewhere, the AI asks you where.

## Which AI?

The skill follows an open format, [Agent Skills](https://agentskills.io), which many tools read. Only the folder changes.

| Tool | Folder of the skill, in `%USERPROFILE%` | To call it by name | Tested |
| --- | --- | --- | --- |
| Claude Code, also in the Claude desktop app | `.claude\skills` | `/riddimcrate-set` | Yes |
| ChatGPT desktop app, with Codex | `.agents\skills` | `@`, then choose it | No |
| Codex CLI, or its extension | `.agents\skills` | `$riddimcrate-set` | No |
| GitHub Copilot CLI | `.agents\skills` | Ask for a set | No |
| Gemini CLI | `.agents\skills` | Ask for a set | No |

The lines that are not tested come from the documentation of each tool, read in December 2026.

**A chat in a web page is not enough**, whether it is ChatGPT, Claude or Gemini. It cannot read your library or start RiddimCrate, so it could only invent a list. The same goes for a task that runs in the cloud.

## Install the skill

For Claude Code, paste this in PowerShell:

```powershell
$d = "$env:USERPROFILE\.claude\skills\riddimcrate-set"
New-Item -ItemType Directory -Force $d | Out-Null
Invoke-WebRequest -UseBasicParsing "https://raw.githubusercontent.com/fgouteroux/riddim-crate/main/skills/riddimcrate-set/SKILL.md" -OutFile "$d\SKILL.md"
```

For the others, replace `.claude` with `.agents` in the first line. Then restart the tool.

By hand: download `SKILL.md`, and put it in a folder named `riddimcrate-set` inside the folder of the table.

## Ask for a set

You do not have to name the skill or the program. Some examples:

- "A one-hour lovers rock set that goes up slowly."
- "45 minutes around Murder She Wrote and Bam Bam, clean versions only."
- "A roots warm up, one hour, no remixes."

Then:

1. The AI searches your library for the songs you named, and for others of the same style.
2. RiddimCrate puts them in an order that can be mixed, by tempo and key.
3. You get a table. Ask for changes: "remove number 4", "more rap at the start".
4. Say yes, with Serato closed. The library is backed up, then the set is saved in the crate `Auto - Sets`.
5. In Serato, click the `#` column to see the tracks in the order of the set.

## Permissions

The AI may ask before it runs a command. That is normal.

- `-find`, `-folders`, `-list`, `-list-riddim` and `-set` only read.
- `-save-set` writes: a backup in your Music folder or the one you chose, the crate in Serato, and lines in the log. Tools that work in a sandbox, such as Codex, may ask for a permission here, because these places are outside their folder.

There is no need to give the AI full access to the computer.

## Privacy

RiddimCrate still sends nothing. But the AI is an online service: what you ask, and the titles, artists and folder names that are found, are sent to the company that runs it. The music files are not sent.

## If it does not work

| Problem | What to do |
| --- | --- |
| The AI answers with a list, without searching | Check that the skill is in the right folder, restart the tool, and call the skill by its name |
| It says that RiddimCrate is too old | Download the latest version |
| Few songs are found | The songs need a BPM. Analyze them in Serato |
| Nothing is saved | Close Serato, and ask again |

The AI can be wrong about a style or an artist. Listen before you play.
