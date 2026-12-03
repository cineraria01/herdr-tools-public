package knob

import (
	"os"
	"testing"
	"time"
)

func TestSaveConfRelativePathNoPanic(t *testing.T) {
	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	if err := SaveConf("knobs.tsv", "idle", "15", "relpath"); err != nil {
		t.Fatalf("SaveConf relative path: %v", err)
	}
	cf := LoadConf("knobs.tsv", nil)
	if cf["idle"].Value != "15" {
		t.Fatalf("idle = %q, want 15", cf["idle"].Value)
	}
}

func TestSetUnsetRelativePathNoPanic(t *testing.T) {
	dir := t.TempDir()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	now := time.Unix(1700000000, 0)
	e := Entry{Name: "idle", Value: "20", By: "test", Why: "relpath", At: now.Unix()}
	if err := Set("knobs.tsv", e, false, now); err != nil {
		t.Fatalf("Set relative path: %v", err)
	}
	es, err := Load("knobs.tsv")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if es["idle"].Value != "20" {
		t.Fatalf("idle = %q, want 20", es["idle"].Value)
	}
	had, err := Unset("knobs.tsv", "idle", false, now)
	if err != nil || !had {
		t.Fatalf("Unset relative path: had=%v err=%v", had, err)
	}
}
