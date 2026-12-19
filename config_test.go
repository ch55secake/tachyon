package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeConfig(t *testing.T, text string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	if err := os.Mkdir(filepath.Join(root, "tachyon"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tachyon", "config.toml"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPersonalConfig(t *testing.T) {
	writeConfig(t, `owner = "example"
visibility = "private"
profile = "rust"
[github]
allow_auto_merge = false
allow_merge_commit = false
allow_squash_merge = true
allow_rebase_merge = false
[protection]
approvals = 2
require_up_to_date = false
[secrets]
automatic = true
release_please = "env"`)
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.Profile != rustCLI || c.Visibility != "private" || c.GitHub.Merge || !c.GitHub.Update ||
		c.Protection.Approvals != 2 || c.Protection.Strict || !c.Protection.Resolve {
		t.Fatalf("unexpected config: %+v", c)
	}
	if !c.automatic("Example/tool", rustCLI) || c.automatic("example-other/tool", rustCLI) || c.automatic("example/tool", empty) {
		t.Fatal("incorrect provisioning scope")
	}
	if !contains(c.settings(), object{"allow_merge_commit": false, "allow_squash_merge": true, "allow_rebase_merge": false}) {
		t.Fatal("merge method overrides ignored")
	}
	t.Setenv("RELEASE_PLEASE_TOKEN", "sample")
	t.Setenv("HOMEBREW_TAP_TOKEN", "unselected")
	values, err := c.tokens(false, false)
	if err != nil || len(values) != 1 || values["CONFLUX_TOKEN"] != "sample" {
		t.Fatal("expected only the configured token", err)
	}
}

func TestNewPreview(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	writeConfig(t, `owner = "example"
profile = "rust"
[secrets]
automatic = true
conflux = "keychain"`)
	if err := run([]string{"new", "example.tool", "--dry-run"}); err == nil {
		t.Fatal("expected Rust name validation")
	}
	if err := run([]string{"new", "example.tool", "--go", "--dry-run"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("example.tool"); !os.IsNotExist(err) {
		t.Fatal("preview created a directory")
	}
}

func TestInvalidConfig(t *testing.T) {
	for _, text := range []string{
		`visiblity = "private"`, `visibility = "internal"`, `owner = "a/b"`,
		`profile = "unknown"`, `protection.approvals = 11`, `secrets.automatic = true`,
		`secrets.release_please = "literal"`,
		`secrets.conflux = "literal"`,
		"secrets.release_please = \"env\"\nsecrets.conflux = \"keychain\"",
		"github.allow_merge_commit = false\ngithub.allow_rebase_merge = false",
	} {
		writeConfig(t, text)
		if _, err := loadConfig(); err == nil {
			t.Errorf("accepted %s", text)
		}
	}
}
