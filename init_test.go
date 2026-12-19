package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitEmptyRemote(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeConfig(t, "owner = 'example'\nprofile = 'rust'\n")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("REMOTE", filepath.Join(dir, "remote.git"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	if err := mustRun("git", "init", "--bare", "-q", "remote.git"); err != nil {
		t.Fatal(err)
	}
	const gh = `#!/bin/sh
case "$*" in
  "repo view example/tool "*) echo '{"isEmpty":true,"description":"A useful tool"}' ;;
  "repo clone example/tool "*) exec git clone -q --no-checkout "$REMOTE" "$4" ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile("gh", []byte(gh), 0755); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"init", "tool", "--dry-run"}); err != nil {
		t.Fatal(err)
	}
	if refs, err := command(nil, "git", "-C", "remote.git", "for-each-ref"); err != nil || refs != "" {
		t.Fatal("preview changed remote", refs, err)
	}
	if err := run([]string{"init", "tool"}); err != nil {
		t.Fatal(err)
	}
	readme, err := command(nil, "git", "-C", "remote.git", "show", "main:README.md")
	if err != nil || !strings.Contains(readme, "A useful tool") || !strings.Contains(readme, "cargo build") || localFile("Cargo.toml") {
		t.Fatal("expected Rust bootstrap only on remote", readme, err)
	}
	if err := run([]string{"init", "tool", "--go"}); err == nil {
		t.Fatal("expected concurrent first commit to stop init")
	}
}

func TestInitPopulatedRemote(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	const gh = `#!/bin/sh
case "$*" in
  "repo view other/tool "*) echo '{"isEmpty":false,"defaultBranchRef":{"name":"trunk"}}' ;;
  "api -X GET repos/other/tool/commits/trunk") echo '{"sha":"head","commit":{"tree":{"sha":"root"}}}' ;;
  "api -X GET repos/other/tool/git/trees/root?recursive=1") echo '{"tree":[{"path":"README.md"},{"path":"Cargo.toml"}]}' ;;
  "api -X GET repos/other/tool/pulls?state=open&base=trunk&head="*) echo '[]' ;;
  "api -X POST repos/other/tool/git/trees --input -") cat > tree; echo '{"sha":"next"}' ;;
  "api -X POST repos/other/tool/git/commits --input -") echo '{"sha":"commit"}' ;;
  "api -X POST repos/other/tool/git/refs --input -") cat > ref ;;
  "pr create --repo other/tool --head tachyon/repository-defaults --base trunk "*) touch opened ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile("gh", []byte(gh), 0755); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"init", "other/tool", "--dry-run"}); err != nil || localFile("tree") {
		t.Fatal("unexpected preview", err)
	}
	if err := run([]string{"init", "other/tool"}); err != nil {
		t.Fatal(err)
	}
	tree, err := os.ReadFile("tree")
	if err != nil || !localFile("opened") || !strings.Contains(string(tree), "clippy") || strings.Contains(string(tree), `"path":"README.md"`) || strings.Contains(string(tree), `"path":"Cargo.toml"`) {
		t.Fatal("expected only missing Rust files in PR", err)
	}
}
