package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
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
	c.Homebrew.Tap = "example/homebrew-tools"
	for p := range profiles {
		t.Run(string(p), func(t *testing.T) {
			t.Chdir(t.TempDir())
			files, err := c.files("example/my-tool", p, "Example tool", p.binary(), localFile)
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
			if p.binary() && (!strings.Contains(files["README.md"], "brew install example/tools/my-tool") || !strings.Contains(files[".github/workflows/release.yml"], "example/homebrew-tools")) {
				t.Fatal("tap mismatch")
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

func TestTapRenderer(t *testing.T) {
	t.Chdir(t.TempDir())
	files, err := defaults().tapFiles("example/my-tool")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeFiles(files, false); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("TACHYON_SMOKE") != "" {
		if err := mustRun("actionlint", ".github/workflows/update-my-tool.yml"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("requires python3")
	}
	assets := []object{}
	render := func() error {
		data, err := json.Marshal(object{"tag_name": "v1.0.0", "assets": assets})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("python3", "scripts/update_my-tool.py")
		cmd.Stdin = strings.NewReader(string(data))
		return cmd.Run()
	}
	if render() == nil {
		t.Fatal("accepted incomplete release")
	}
	for _, platform := range []string{"darwin_arm64", "darwin_amd64", "linux_arm64", "linux_amd64"} {
		assets = append(assets, object{"name": fmt.Sprintf("my-tool_1.0.0_%s.tar.gz", platform), "digest": "sha256:" + strings.Repeat("a", 64)})
	}
	if err := render(); err != nil {
		t.Fatal(err)
	}
	formula, err := os.ReadFile("Formula/m/my-tool.rb")
	if err != nil || !strings.Contains(string(formula), "class MyTool < Formula") || strings.Count(string(formula), "sha256 ") != 4 {
		t.Fatal("invalid formula", err)
	}
	if os.Getenv("TACHYON_SMOKE") != "" {
		if err := mustRun("ruby", "-c", "Formula/m/my-tool.rb"); err != nil {
			t.Fatal(err)
		}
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
	s := snapshot{repo: "example/tool", base: "main", head: "head", tree: "base", paths: map[string]bool{"README.md": true}}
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
