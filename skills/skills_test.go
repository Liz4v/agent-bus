package skills

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestEmbeddedSetMatchesDisk(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var onDisk []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(e.Name(), "SKILL.md")); err == nil {
			onDisk = append(onDisk, e.Name())
		}
	}
	sort.Strings(onDisk)
	names := Names()
	if len(names) != len(onDisk) {
		t.Fatalf("embedded %v, on disk %v", names, onDisk)
	}
	for i, n := range names {
		if n != onDisk[i] {
			t.Fatalf("embedded %v, on disk %v", names, onDisk)
		}
		want, err := os.ReadFile(filepath.Join(n, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		got, err := Read(n)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("skill %s differs from disk (err %v)", n, err)
		}
	}
	if _, err := Read(Hostmaster); err != nil {
		t.Errorf("hostmaster skill: %v", err)
	}
	if _, err := Read("nope"); err == nil {
		t.Error("Read of an unknown skill succeeded")
	}
}
