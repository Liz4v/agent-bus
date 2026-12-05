package claudecfg

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstallSkillFreshAndUpdate(t *testing.T) {
	dir := t.TempDir()
	res, err := InstallSkill(dir, "agent-bus", []byte("# one\n"), "0.1.0")
	if err != nil || res.Action != SkillWritten || res.Info.Status != SkillMissing {
		t.Fatalf("fresh: %+v %v", res, err)
	}
	info := InspectSkill(dir, "agent-bus")
	if info.Status != SkillOurs || info.Version != "0.1.0" {
		t.Fatalf("inspect: %+v", info)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "agent-bus", "SKILL.md")); string(b) != "# one\n" {
		t.Errorf("content %q", b)
	}
	res, _ = InstallSkill(dir, "agent-bus", []byte("# one\n"), "0.1.0")
	if res.Action != SkillUnchanged {
		t.Errorf("second run: %+v", res)
	}
	res, err = InstallSkill(dir, "agent-bus", []byte("# two\n"), "0.2.0")
	if err != nil || res.Action != SkillWritten || res.Info.Version != "0.1.0" {
		t.Fatalf("update: %+v %v", res, err)
	}
	if info := InspectSkill(dir, "agent-bus"); info.Version != "0.2.0" {
		t.Errorf("stamp %+v", info)
	}
	// a new stamp alone also rewrites
	res, _ = InstallSkill(dir, "agent-bus", []byte("# two\n"), "0.3.0")
	if res.Action != SkillWritten {
		t.Errorf("stamp change: %+v", res)
	}
}

func TestInstallSkillLeavesOthersAlone(t *testing.T) {
	dir := t.TempDir()
	// a developer symlink
	checkout := filepath.Join(t.TempDir(), "skills", "agent-bus")
	write(t, filepath.Join(checkout, "SKILL.md"), "dev")
	if err := os.Symlink(checkout, filepath.Join(dir, "agent-bus")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	res, err := InstallSkill(dir, "agent-bus", []byte("x"), "1")
	if err != nil || res.Action != SkillLeft || res.Info.Status != SkillDevLink || res.Info.Target != checkout {
		t.Fatalf("link: %+v %v", res, err)
	}
	if b, _ := os.ReadFile(filepath.Join(checkout, "SKILL.md")); string(b) != "dev" {
		t.Error("the link target was written")
	}
	// a foreign directory
	write(t, filepath.Join(dir, "mine", "SKILL.md"), "hand written")
	res, _ = InstallSkill(dir, "mine", []byte("x"), "1")
	if res.Action != SkillLeft || res.Info.Status != SkillForeign {
		t.Fatalf("foreign dir: %+v", res)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "mine", "SKILL.md")); string(b) != "hand written" {
		t.Error("foreign skill overwritten")
	}
	// a file where the directory should be
	write(t, filepath.Join(dir, "file"), "x")
	res, _ = InstallSkill(dir, "file", []byte("x"), "1")
	if res.Action != SkillLeft || res.Info.Status != SkillForeign {
		t.Fatalf("file: %+v", res)
	}
}

func TestRemoveSkillOursOnly(t *testing.T) {
	dir := t.TempDir()
	if _, err := InstallSkill(dir, "agent-bus", []byte("x"), "1"); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "foreign", "SKILL.md"), "keep")
	if removed, info, err := RemoveSkill(dir, "agent-bus"); err != nil || !removed || info.Status != SkillOurs {
		t.Fatalf("ours: %v %+v %v", removed, info, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "agent-bus")); !os.IsNotExist(err) {
		t.Error("still there")
	}
	if removed, info, _ := RemoveSkill(dir, "foreign"); removed || info.Status != SkillForeign {
		t.Errorf("foreign removed: %v %+v", removed, info)
	}
	if _, err := os.Stat(filepath.Join(dir, "foreign", "SKILL.md")); err != nil {
		t.Error("foreign skill gone")
	}
	if removed, info, err := RemoveSkill(dir, "nothing"); removed || err != nil || info.Status != SkillMissing {
		t.Errorf("missing: %v %+v %v", removed, info, err)
	}
}
