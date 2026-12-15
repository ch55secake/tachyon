package main

import (
	"encoding/json"
	"os"
	"testing"
)

func TestBootstrap(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("README.md", []byte("custom"), 0644); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := scaffold("example/tool", true, false); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile("README.md"); err != nil || string(b) != "custom" {
		t.Fatal("README overwritten")
	}
	if err := mustRun("go", "build", "-o", "tool", "."); err != nil {
		t.Fatal(err)
	}
	if missing, err := scaffold("example/tool", true, true); err != nil || missing {
		t.Fatal("unexpected drift", err)
	}
}

func TestRequiredChecks(t *testing.T) {
	wanted := ruleset(true)
	data, err := json.Marshal(wanted)
	if err != nil {
		t.Fatal(err)
	}
	var got object
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !contains(got, wanted) || contains(got, ruleset(false)) {
		t.Fatal("failed to distinguish check policies")
	}
}
