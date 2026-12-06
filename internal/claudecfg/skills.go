package claudecfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// SkillMarker is the file that marks a skill directory as written by agent-bus.
const SkillMarker = ".agent-bus-skill.json"

// SkillStatus classifies what sits at <skills>/<name>.
type SkillStatus int

const (
	SkillMissing SkillStatus = iota
	// SkillOurs: a directory with the marker, written by install-skills or setup.
	SkillOurs
	// SkillDevLink: a symlink (a developer pointing at a checkout).
	SkillDevLink
	// SkillForeign: anything else (a directory without the marker, or a file).
	SkillForeign
)

// SkillInfo is the result of InspectSkill.
type SkillInfo struct {
	Status  SkillStatus
	Version string // the stamp, for SkillOurs
	Target  string // the link target, for SkillDevLink
}

type skillMarker struct {
	InstalledBy string `json:"installed_by"`
	Version     string `json:"version"`
}

// InspectSkill looks at <skillsDir>/<name> without changing anything.
func InspectSkill(skillsDir, name string) SkillInfo {
	dir := filepath.Join(skillsDir, name)
	fi, err := os.Lstat(dir)
	if err != nil {
		return SkillInfo{Status: SkillMissing}
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		target, _ := os.Readlink(dir)
		return SkillInfo{Status: SkillDevLink, Target: target}
	}
	if !fi.IsDir() {
		return SkillInfo{Status: SkillForeign}
	}
	data, err := os.ReadFile(filepath.Join(dir, SkillMarker))
	if err != nil {
		return SkillInfo{Status: SkillForeign}
	}
	var m skillMarker
	_ = json.Unmarshal(data, &m)
	return SkillInfo{Status: SkillOurs, Version: m.Version}
}

// What InstallSkill did.
const (
	SkillWritten   = "written"
	SkillUnchanged = "unchanged"
	SkillLeft      = "left alone"
)

// SkillResult says what InstallSkill did, and what it found.
type SkillResult struct {
	Action string
	Info   SkillInfo // what was there before
}

// InstallSkill writes <skillsDir>/<name>/SKILL.md and the marker stamped with
// version. A symlink, a directory without the marker and a plain file are left
// alone (reported through Info, not as an error). A directory of ours with
// the same content and stamp is "unchanged".
func InstallSkill(skillsDir, name string, content []byte, version string) (SkillResult, error) {
	info := InspectSkill(skillsDir, name)
	res := SkillResult{Info: info}
	switch info.Status {
	case SkillDevLink, SkillForeign:
		res.Action = SkillLeft
		return res, nil
	}
	dir := filepath.Join(skillsDir, name)
	marker, err := json.Marshal(skillMarker{InstalledBy: "agent-bus", Version: version})
	if err != nil {
		return res, err
	}
	marker = append(marker, '\n')
	if info.Status == SkillOurs {
		oldSkill, _ := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		oldMarker, _ := os.ReadFile(filepath.Join(dir, SkillMarker))
		if bytes.Equal(oldSkill, content) && bytes.Equal(oldMarker, marker) {
			res.Action = SkillUnchanged
			return res, nil
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return res, err
	}
	// the marker first: a crash between the two leaves a directory we own
	if err := writeFileAtomic(filepath.Join(dir, SkillMarker), marker, 0o644); err != nil {
		return res, err
	}
	if err := writeFileAtomic(filepath.Join(dir, "SKILL.md"), content, 0o644); err != nil {
		return res, err
	}
	res.Action = SkillWritten
	return res, nil
}

// RemoveSkill deletes <skillsDir>/<name> when it is ours. It reports what it
// found; anything not ours stays and removed is false.
func RemoveSkill(skillsDir, name string) (removed bool, info SkillInfo, err error) {
	info = InspectSkill(skillsDir, name)
	if info.Status != SkillOurs {
		return false, info, nil
	}
	if err := os.RemoveAll(filepath.Join(skillsDir, name)); err != nil {
		return false, info, err
	}
	return true, info, nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".agent-bus-tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		_ = os.Remove(name)
		return errors.Join(err)
	}
	return nil
}
