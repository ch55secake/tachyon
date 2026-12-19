package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func scaffold(repo string, project profile, readOnly bool) (bool, error) {
	files, err := defaults().files(repo, project, "", false, localFile)
	if err != nil {
		return false, err
	}
	return writeFiles(files, readOnly)
}

func TestRustBootstrap(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := scaffold("example/my-tool", rustCLI, false); err != nil {
		t.Fatal(err)
	}
	if detectProfile() != rustCLI {
		t.Fatal("Cargo.toml not detected")
	}
	if missing, err := scaffold("example/my-tool", detectProfile(), true); missing || err != nil {
		t.Fatal("unexpected drift", err)
	}
	ci, err := os.ReadFile(".github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range checkNames[rustCLI] {
		if !strings.Contains(string(ci), "check: "+check+"\n") {
			t.Errorf("missing required job %s", check)
		}
	}
	if _, err := exec.LookPath("cargo"); err == nil {
		out, err := command(nil, "cargo", "run", "--offline", "--bin", "my-tool")
		if err != nil || out != "my-tool" {
			t.Fatalf("generated CLI: %q, %v", out, err)
		}
	}
}

func TestApplyDefaultsAndSecrets(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Chdir(dir)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("RELEASE_PLEASE_TOKEN", "sample-value")
	t.Setenv("HOMEBREW_TAP_TOKEN", "")
	if err := mustRun("git", "init", "-q"); err != nil {
		t.Fatal(err)
	}
	if _, err := scaffold("example/tool", rustCLI, false); err != nil {
		t.Fatal(err)
	}
	const gh = `#!/bin/sh
case "$*" in
  "repo view "*) echo example/tool ;;
  "api -X GET repos/example/tool/commits/main") echo '{"sha":"head","commit":{"tree":{"sha":"tree"}}}' ;;
  "api -X GET repos/example/tool/git/trees/"*) echo '{"tree":[{"path":"Cargo.toml"},{"path":".github/workflows/ci.yml"}]}' ;;
  "api -X GET repos/example/tool/pulls"*) echo '[{"html_url":"existing"}]' ;;
  "secret set RELEASE_PLEASE_TOKEN --repo example/tool") cat > secret ;;
  "api -X GET repos/example/tool") echo '{"default_branch":"main","allow_auto_merge":true,"delete_branch_on_merge":true,"has_wiki":false,"has_projects":false,"allow_update_branch":false}' ;;
  "api -X GET repos/example/tool/rulesets"*) echo '[]' ;;
  "api -X PATCH repos/example/tool --input -") cat > settings ;;
  "api repos/example/tool/contents/"*) cat .github/workflows/ci.yml ;;
  "api -X POST repos/example/tool/rulesets --input -") cat > rules ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile("gh", []byte(gh), 0755); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"apply", "--secrets"}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile("secret"); err != nil || string(b) != "sample-value" {
		t.Fatal("secret missing from stdin")
	}
	b, err := os.ReadFile("settings")
	var settings object
	if err != nil || json.Unmarshal(b, &settings) != nil || !contains(settings, object{
		"allow_update_branch": true, "allow_auto_merge": true, "delete_branch_on_merge": true,
		"allow_merge_commit": true, "allow_squash_merge": false, "allow_rebase_merge": true,
	}) {
		t.Fatal("missing pull request defaults")
	}
}

func TestBootstrap(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("README.md", []byte("custom"), 0644); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := scaffold("example/tool", goCLI, false); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile("README.md"); err != nil || string(b) != "custom" {
		t.Fatal("README overwritten")
	}
	if err := mustRun("go", "build", "-o", "tool", "."); err != nil {
		t.Fatal(err)
	}
	if missing, err := scaffold("example/tool", goCLI, true); err != nil || missing {
		t.Fatal("unexpected drift", err)
	}
}

func TestRequiredChecks(t *testing.T) {
	wanted := defaults().ruleset(goCLI)
	data, err := json.Marshal(wanted)
	if err != nil {
		t.Fatal(err)
	}
	var got object
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !contains(got, wanted) || contains(got, defaults().ruleset(empty)) || contains(got, defaults().ruleset(rustCLI)) {
		t.Fatal("failed to distinguish check policies")
	}
}
