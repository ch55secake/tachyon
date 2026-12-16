package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestGuidedCreation(t *testing.T) {
	c := defaults()
	c.Profile = rustCLI
	args, err := c.prompt(strings.NewReader("tool\n\nprivate\nA tool\nY\n"), io.Discard)
	if err != nil || strings.Join(args, " ") != "tool --rust --private --description A tool" {
		t.Fatalf("%q: %v", args, err)
	}
	if _, err := c.prompt(strings.NewReader("tool\n\n\n\n\n"), io.Discard); err == nil {
		t.Fatal("accepted without confirmation")
	}
}

func TestProjectProfiles(t *testing.T) {
	c := defaults()
	c.Integrations.Izanami = true
	c.Integrations.Nova = true
	for p := range profiles {
		t.Run(string(p), func(t *testing.T) {
			t.Chdir(t.TempDir())
			files, err := c.files("example/my-tool", p, "Example tool", localFile)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := writeFiles(files, false); err != nil {
				t.Fatal(err)
			}
			if detectProfile() != p {
				t.Fatal("wrong detected profile")
			}
			if _, ok := files[".github/workflows/izanami.yml"]; ok != p.binary() {
				t.Fatal("incorrect inspection coverage")
			}
			var nova struct {
				Requirements struct{ Tools []string }
				Artifacts    []struct{ Command, Paths []string }
			}
			if _, err := toml.Decode(files["nova.toml"], &nova); err != nil || len(nova.Requirements.Tools) != 1 {
				t.Fatal("invalid nova.toml", err)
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
			if p != swift && p != nix {
				args = nova.Artifacts[0].Command
				output = nova.Artifacts[0].Paths[0]
			}
			if err := mustRun(args[0], args[1:]...); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(output); err != nil {
				t.Fatal(err)
			}
		})
	}
}
