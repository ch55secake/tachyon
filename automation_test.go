package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectProfiles(t *testing.T) {
	c := defaults()
	for p := range profiles {
		t.Run(string(p), func(t *testing.T) {
			t.Chdir(t.TempDir())
			files, err := c.files("example/my-tool", p, localFile)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := writeFiles(files, false); err != nil {
				t.Fatal(err)
			}
			if detectProfile() != p {
				t.Fatal("wrong detected profile")
			}
			if os.Getenv("TACHYON_SMOKE") == "" {
				return
			}
			workflows, err := filepath.Glob(".github/workflows/*.yml")
			if err != nil {
				t.Fatal(err)
			}
			if err := mustRun("actionlint", workflows...); err != nil {
				t.Fatal(err)
			}
			if p == typescript {
				if err := mustRun("npm", "install", "--no-audit", "--no-fund"); err != nil {
					t.Fatal(err)
				}
			}
			args := strings.Fields(strings.ReplaceAll(profiles[p].build, "__NAME__", "my-tool"))
			output := strings.ReplaceAll(profiles[p].output, "__NAME__", "my-tool")
			if err := mustRun(args[0], args[1:]...); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(output); err != nil {
				t.Fatal(err)
			}
		})
	}
}
