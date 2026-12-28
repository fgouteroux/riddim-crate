package gui

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/job"
	"riddim-crate/internal/music"
)

func TestSettings(t *testing.T) {
	g, srv := startGUI(t, t.TempDir())
	g.settings = filepath.Join(t.TempDir(), "New", "settings.json")
	var s struct {
		Settings map[string]any
		File     string `json:"settingsFile"`
		French   struct{ UI, Messages map[string]string }
	}
	if code := post(t, srv, "/api/start?token=secret", request{}, &s); code != 200 || len(s.Settings) != 0 || s.File != g.settings || len(s.French.UI) == 0 {
		t.Fatalf("%d %+v", code, s)
	}
	for _, lang := range []string{"fr", "en"} {
		if code := post(t, srv, "/api/settings?token=secret", request{Settings: json.RawMessage(`{"lang":"` + lang + `"}`)}, nil); code != 200 {
			t.Fatal(code)
		}
		post(t, srv, "/api/start?token=secret", request{}, &s)
		if s.Settings["lang"] != lang {
			t.Errorf("%v", s.Settings)
		}
	}
	for _, bad := range []string{`null`, `[1]`, `"x"`} {
		if code := post(t, srv, "/api/settings?token=secret", request{Settings: json.RawMessage(bad)}, nil); code == 200 {
			t.Errorf("%s was saved", bad)
		}
	}
	reading, err := os.Open(g.settings)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(60*time.Millisecond, func() { reading.Close() })
	if code := post(t, srv, "/api/settings?token=secret", request{Settings: json.RawMessage(`{"lang":"en"}`)}, nil); code != 200 {
		t.Errorf("not saved while the file is read: %d", code)
	}
	for _, bad := range []string{"", "{", "null", "[]"} {
		os.WriteFile(g.settings, []byte(bad), 0o644)
		if got := string(loadSettings(g.settings)); got != "{}" {
			t.Errorf("%q gives %s", bad, got)
		}
	}
	if job.SettingsFile("") == job.SettingsFile("x") || filepath.Dir(job.SettingsFile("x")) != "x" {
		t.Error("the test mode uses the settings of the user")
	}
}

var (
	placeholder = regexp.MustCompile(`\{(\d)[^}]*\}`)
	verb        = regexp.MustCompile(`%(\.\d+)?[a-z]|%%`)
)

func readFrench(t *testing.T) (f struct{ UI, Messages map[string]string }) {
	t.Helper()
	if err := json.Unmarshal(french, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// Every text of the page needs its French translation, and each translation
// must be in use.
func TestFrenchPage(t *testing.T) {
	f := readFrench(t)
	html, script, ok := strings.Cut(string(page), "<script>")
	if !ok {
		t.Fatal("no script")
	}
	used := map[string]bool{}
	for _, m := range regexp.MustCompile(`\bt[rx]\('((?:[^'\\]|\\.)*)'`).FindAllStringSubmatch(script, -1) {
		used[strings.ReplaceAll(m[1], `\'`, `'`)] = true
	}
	_, html, _ = strings.Cut(html, "<body>")
	for _, m := range regexp.MustCompile(`>([^<>]*[A-Za-z][^<>]*)<|(?:placeholder|title|aria-label)="([^"]+)"`).FindAllStringSubmatch(html, -1) {
		used[strings.TrimSpace(m[1]+m[2])] = true
	}
	// the same in both languages
	same := regexp.MustCompile(`^(RiddimCrate|Rekordbox|English|Français|[\d h]+(min)?( \d+)?|\d BPM)$`)
	for text := range used {
		if f.UI[text] == "" && !same.MatchString(text) {
			t.Errorf("no translation: %q", text)
		}
	}
	for text, fr := range f.UI {
		if !used[text] {
			t.Errorf("not used: %q", text)
		}
		checkPlaceholders(t, text, fr)
	}
}

func checkPlaceholders(t *testing.T, text, fr string) {
	t.Helper()
	set := func(s string) []string {
		var out []string
		for _, m := range placeholder.FindAllStringSubmatch(s, -1) {
			out = append(out, m[1])
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	if !slices.Equal(set(text), set(fr)) {
		t.Errorf("not the same values: %q and %q", text, fr)
	}
}

// Every error of the program that the window can show needs a translation.
func TestFrenchMessages(t *testing.T) {
	f := readFrench(t)
	files, err := filepath.Glob("../*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	need := func(where, text string) {
		n := -1
		text = verb.ReplaceAllStringFunc(text, func(v string) string {
			if v == "%%" {
				return "%"
			}
			n++
			return "{" + strconv.Itoa(n) + "}"
		})
		if f.Messages[text] == "" {
			t.Errorf("%s: no translation: %q", where, text)
		}
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || filepath.Base(filepath.Dir(name)) == "fixture" {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			var args []ast.Expr
			switch n := n.(type) {
			case *ast.CallExpr:
				if s, ok := n.Fun.(*ast.SelectorExpr); ok && (s.Sel.Name == "Errorf" || s.Sel.Name == "Sprintf" || s.Sel.Name == "stage" ||
					s.Sel.Name == "New" && len(n.Args) == 1) {
					args = n.Args[:min(1, len(n.Args))]
				}
			case *ast.CompositeLit:
				if id, ok := n.Type.(*ast.Ident); ok && strings.EqualFold(id.Name, "problem") && len(n.Elts) == 2 {
					args = n.Elts[1:]
				}
			}
			for _, a := range args {
				if lit, ok := a.(*ast.BasicLit); ok {
					text, _ := strconv.Unquote(lit.Value)
					if regexp.MustCompile(`[a-z]{3}`).MatchString(text) && !strings.Contains(text, "%%%%") {
						need(name, text)
					}
				} else if _, ok := a.(*ast.BinaryExpr); ok {
					t.Errorf("%s: a text in several parts cannot be translated: use a format", name)
				}
			}
			return true
		})
	}
	for _, k := range music.ProblemKinds {
		need("problems.go", k.Name)
	}
	for text, fr := range f.Messages {
		checkPlaceholders(t, text, fr)
	}
}

// On a Mac, no text may name what only Windows has.
func TestMacWords(t *testing.T) {
	var words map[string][][2]string
	if err := json.Unmarshal(macWords, &words); err != nil || len(words) != 2 {
		t.Fatal(words, err)
	}
	f := readFrench(t)
	texts := map[string][]string{}
	for _, m := range []map[string]string{f.UI, f.Messages} {
		for en, fr := range m {
			texts["en"], texts["fr"] = append(texts["en"], en), append(texts["fr"], fr)
		}
	}
	foreign := regexp.MustCompile(`(?i)windows|recycle|notepad|bloc-notes|\w:\\|ctrl|powershell|\.exe|appdata`)
	// about both systems, or sent by the Windows part of the program
	fine := regexp.MustCompile(`Windows (or|ou) Mac|(rename it on|renommez-le sur) Windows|^Windows (did not let|n'a pas laissé)|^Windows (could not|n'a pas pu)|path is too long for|chemin est trop long pour|has no Recycle Bin`)
	for lang, list := range texts {
		used := map[string]bool{}
		for _, text := range list {
			for _, w := range words[lang] {
				if strings.Contains(text, w[0]) {
					used[w[0]] = true
					text = strings.ReplaceAll(text, w[0], w[1])
				}
			}
			if foreign.MatchString(text) && !fine.MatchString(text) {
				t.Errorf("%s: %q", lang, text)
			}
		}
		for _, w := range words[lang] {
			if !used[w[0]] {
				t.Errorf("%s: not used: %q", lang, w[0])
			}
		}
	}
}

// The preferences and the log of CrateMate, the former name, are taken over.
func TestFormerName(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("HOME", dir)
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	settings, log := filepath.Join(dir, "RiddimCrate", "settings.json"), filepath.Join(dir, "RiddimCrate", "riddimcrate-log.txt")
	if got := job.SettingsFile(""); got != settings || job.Exists(filepath.Dir(got)) {
		t.Fatal(got)
	}
	fixture.Put(t, filepath.Join(dir, "CrateMate", "settings.json"), `{"lang":"fr"}`)
	fixture.Put(t, filepath.Join(dir, "CrateMate", "cratemate-log.txt"), "first\r\n")
	for range 2 { // the second start finds nothing to do
		if got := string(loadSettings(job.SettingsFile(""))); got != `{"lang":"fr"}` {
			t.Fatal(got)
		}
		if j := job.NewJournal(""); j.File != log {
			t.Fatal(j.File)
		}
	}
	if data, err := os.ReadFile(log); err != nil || string(data) != "first\r\n" || job.Exists(filepath.Join(dir, "CrateMate")) {
		t.Fatal(string(data), err)
	}
	// a folder that already has the new name is never replaced
	fixture.Put(t, filepath.Join(dir, "CrateMate", "settings.json"), `{"lang":"en"}`)
	if got := string(loadSettings(job.SettingsFile(""))); got != `{"lang":"fr"}` {
		t.Error(got)
	}
}

func TestMenu(t *testing.T) {
	g := &gui{settings: filepath.Join(t.TempDir(), "settings.json")}
	if got := g.menu(false); got[0] != "Hide" {
		t.Errorf("%q", got)
	}
	for i, w := range g.menu(true) {
		if w == menuWords[i] {
			t.Errorf("not translated: %s", w)
		}
	}
	os.WriteFile(g.settings, []byte(`{"lang":"en"}`), 0o644)
	if got := g.menu(true); got[0] != "Hide" {
		t.Errorf("English was chosen: %q", got)
	}
	os.WriteFile(g.settings, []byte(`{"lang":"fr"}`), 0o644)
	if got := g.menu(false); got[0] != "Masquer" {
		t.Errorf("French was chosen: %q", got)
	}
}
