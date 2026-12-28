package gui

import (
	"errors"
	"os"
	"path/filepath"

	"riddim-crate/skills"
)

// skillPlaces are the folders where the assistants look for skills, in the
// folder of the user.
var skillPlaces = map[string]string{"claude": ".claude", "others": ".agents"}

// skillFile gives the place of the skill for a kind of assistant, and the
// content that it should have.
func (g *gui) skillFile(kind string) (file, content string, err error) {
	if g.home == "" {
		return "", "", errors.New("installing the skill is not possible in test mode")
	}
	dir, ok := skillPlaces[kind]
	if !ok {
		return "", "", errors.New("unknown assistant")
	}
	exe, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	return filepath.Join(g.home, dir, "skills", skills.SetName, "SKILL.md"), skills.Set(filepath.Dir(exe)), nil
}

type skillState struct {
	File  string `json:"file"`
	State string `json:"state"` // "", other or ready
}

// skillStates tells where the skill is installed, and whether it is the one of
// this program.
func (g *gui) skillStates(request) (any, error) {
	out := map[string]skillState{}
	for kind := range skillPlaces {
		file, content, err := g.skillFile(kind)
		if err != nil {
			return nil, err
		}
		s := skillState{File: file}
		if data, err := os.ReadFile(file); err == nil {
			s.State = "other"
			if string(data) == content {
				s.State = "ready"
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		out[kind] = s
	}
	return out, nil
}

// installSkill writes the skill. The one that was there, which the user may have
// changed, goes to the Recycle Bin.
func (g *gui) installSkill(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	file, content, err := g.skillFile(req.Kind)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return nil, err
	}
	tmp := file + ".new"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return nil, err
	}
	defer os.Remove(tmp) // nothing is left there once it is renamed
	if old, err := os.ReadFile(file); err == nil && string(old) != content {
		if err := g.recycle(file); err != nil {
			return nil, err
		}
	}
	if err := os.Rename(tmp, file); err != nil {
		return nil, err
	}
	return map[string]string{"file": file}, nil
}
