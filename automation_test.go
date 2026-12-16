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

func TestRemoteProposal(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	const gh = `#!/bin/sh
case "$*" in
  "api -X GET repos/example/tool/pulls"*) if test -f opened; then echo '[{"html_url":"open"}]'; else echo '[]'; fi ;;
  "api -X POST repos/example/tool/git/trees --input -") test ! -f tree || exit 2; cat > tree; echo '{"sha":"updated"}' ;;
  "api -X POST repos/example/tool/git/commits --input -") cat > commit; echo '{"sha":"new"}' ;;
  "api -X POST repos/example/tool/git/refs --input -") cat > ref ;;
  "pr create --repo example/tool --head tachyon/defaults "*) touch opened ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile("gh", []byte(gh), 0755); err != nil {
		t.Fatal(err)
	}
	s := snapshot{"example/tool", "head", "base", map[string]bool{"README.md": true}}
	for _, preview := range []bool{true, false, false} {
		if err := s.propose(map[string]string{"README.md": "never replace", "AGENTS.md": "instructions"}, "tachyon/defaults", "chore: defaults", preview); err != nil {
			t.Fatal(err)
		}
		if preview && localFile("tree") {
			t.Fatal("preview wrote a tree")
		}
	}
	data, err := os.ReadFile("tree")
	if err != nil || strings.Contains(string(data), "README.md") || !strings.Contains(string(data), "AGENTS.md") {
		t.Fatal("unexpected patch", string(data), err)
	}
}

func TestOwnerAuditContinuesAfterFailure(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("XDG_CONFIG_HOME", dir)
	const gh = `#!/bin/sh
case "$*" in
  "repo list example "*) echo '[{"nameWithOwner":"example/empty"},{"nameWithOwner":"example/active"}]' ;;
  "api -X GET repos/example/empty/commits/main") exit 1 ;;
  "api -X GET repos/example/active/commits/main") echo '{"sha":"head","commit":{"tree":{"sha":"root"}}}' ;;
  "api -X GET repos/example/active/git/trees/"*) echo '{"tree":[{"path":"pyproject.toml"}]}' ;;
  "api -X GET repos/example/active") echo '{"default_branch":"main"}' ;;
  "api -X GET repos/example/active/rulesets"*) touch audited; echo '[]' ;;
  *) touch unexpected; exit 1 ;;
esac
`
	if err := os.WriteFile("gh", []byte(gh), 0755); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"audit", "--owner", "example"}); err == nil || !localFile("audited") || localFile("unexpected") {
		t.Fatal("expected a read-only audit of both repositories with a nonzero exit", err)
	}
}
