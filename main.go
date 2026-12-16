package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed templates/*
var templates embed.FS

const usage = `tachyon new [owner/]name [--go | --rust | --empty] [--cli] [--public | --private] [--secrets | --no-secrets] [--dry-run]
tachyon init [--go | --rust | --empty] [--cli] [--dry-run]
tachyon audit
tachyon apply [--secrets] [--dry-run]
tachyon secrets <set|status|remove> [RELEASE_PLEASE_TOKEN|HOMEBREW_TAP_TOKEN]

Run init, audit and apply from the repository root. Requires git and gh.`

var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func command(input []byte, name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Stdin = bytes.NewReader(input)
	c.Stderr = os.Stderr
	out, err := c.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func mustRun(name string, args ...string) error {
	out, err := command(nil, name, args...)
	if out != "" {
		fmt.Println(out)
	}
	return err
}

var validRepo = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9][A-Za-z0-9_.-]*$`)
var rustName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

type profile string

const (
	goCLI   profile = "go"
	rustCLI profile = "rust"
	empty   profile = "empty"
)

func detectProfile() profile {
	if _, err := os.Stat("go.mod"); err == nil {
		return goCLI
	}
	if _, err := os.Stat("Cargo.toml"); err == nil {
		return rustCLI
	}
	return empty
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Println(usage)
		return nil
	}
	if args[0] == "--version" {
		fmt.Println("tachyon", version)
		return nil
	}
	action := args[0]
	if action == "secrets" {
		return manageSecrets(args[1:], securityPath, os.Stdin, os.Stdout)
	}
	if action != "new" && action != "init" && action != "audit" && action != "apply" {
		return fmt.Errorf("unknown command\n%s", usage)
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	repo, visibility := "", ""
	var project profile
	var cli, secrets, skipSecrets, preview bool
	for _, a := range args[1:] {
		switch a {
		case "--go", "--rust", "--empty":
			if project != "" || action == "audit" || action == "apply" {
				return fmt.Errorf("invalid options\n%s", usage)
			}
			project = profile(a[2:])
		case "--cli":
			cli = true
		case "--secrets":
			secrets = true
		case "--no-secrets":
			skipSecrets = true
		case "--dry-run":
			preview = true
		case "--private", "--public":
			if visibility != "" {
				return fmt.Errorf("specify visibility once")
			}
			visibility = a
		default:
			if action != "new" || repo != "" || strings.HasPrefix(a, "-") {
				return fmt.Errorf("unexpected argument %q", a)
			}
			repo = a
		}
	}
	if cli && (project == empty || action == "apply" || action == "audit") ||
		action != "new" && (visibility != "" || skipSecrets) ||
		skipSecrets && secrets || preview && action == "audit" ||
		secrets && (project == empty || action != "new" && action != "apply") {
		return fmt.Errorf("invalid options\n%s", usage)
	}
	if action == "new" {
		if !strings.Contains(repo, "/") {
			repo = cfg.Owner + "/" + repo
		}
		if !validRepo.MatchString(repo) {
			return fmt.Errorf("expected [owner/]name")
		}
		dir := filepath.Base(repo)
		if project == "" {
			project = cfg.Profile
		}
		if visibility == "" {
			visibility = "--" + cfg.Visibility
		}
		secrets = secrets || !skipSecrets && cfg.automatic(repo, project)
		if project == rustCLI && !rustName.MatchString(dir) {
			return fmt.Errorf("invalid Rust package name: %s", dir)
		}
		if _, err := os.Lstat(dir); !os.IsNotExist(err) {
			return fmt.Errorf("%s already exists or is inaccessible", dir)
		}
	} else {
		repo, err = command(nil, "gh", "repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner")
		if err != nil {
			return err
		}
		if !validRepo.MatchString(repo) {
			return fmt.Errorf("invalid repository %q", repo)
		}
		root, err := command(nil, "git", "rev-parse", "--show-prefix")
		if err != nil || root != "" {
			return fmt.Errorf("run from the repository root")
		}
		if project == "" {
			project = detectProfile()
			if cli && project == empty {
				project = goCLI
			}
		}
	}
	if project == empty && (cli || secrets) {
		return fmt.Errorf("--cli and --secrets require a Go or Rust project")
	}
	var tokens map[string]string
	if secrets {
		tokens, err = cfg.tokens(preview)
		if err != nil {
			return err
		}
	}
	if action == "new" {
		if preview {
			fmt.Println("would create", repo, visibility, project)
			for key, value := range cfg.settings() {
				fmt.Println("set", key, value)
			}
			fmt.Printf("approvals: %d, resolve conversations: %t, up to date: %t, checks: %v\n", cfg.Protection.Approvals, cfg.Protection.Resolve, cfg.Protection.Strict, checkNames[project])
			return nil
		}
		if err := mustRun("gh", "repo", "create", repo, visibility, "--clone"); err != nil {
			return err
		}
		if err := os.Chdir(filepath.Base(repo)); err != nil {
			return err
		}
		if err := mustRun("git", "symbolic-ref", "HEAD", "refs/heads/main"); err != nil {
			return err
		}
	}
	missing, err := scaffold(repo, project, preview || action == "audit" || action == "apply")
	if err != nil {
		return err
	}
	if action == "init" {
		return nil
	}
	for name, value := range tokens {
		if _, err := command([]byte(value), "gh", "secret", "set", name, "--repo", repo); err != nil {
			return err
		}
	}
	if action == "new" {
		for _, cmd := range [][]string{{"add", "--", "."}, {"commit", "-m", "chore: initialise repository"}, {"push", "-u", "origin", "main"}} {
			if err := mustRun("git", cmd...); err != nil {
				return err
			}
		}
	}
	if err := cfg.configure(repo, project, action == "audit", preview); err != nil {
		return err
	}
	if missing && action == "audit" {
		return fmt.Errorf("missing files")
	}
	return nil
}

func (p profile) workflow(name string) string {
	if p == rustCLI {
		return "templates/rust-" + name
	}
	return "templates/" + name
}

func scaffold(repo string, project profile, readOnly bool) (bool, error) {
	files := map[string]string{
		"README.md":                        "# " + filepath.Base(repo) + "\n",
		"AGENTS.md":                        "Use Conventional Commits. Follow the PR template without adding validation details. Keep the README focused on installation and usage.\n",
		".github/pull_request_template.md": "## Description\n\n## Changes in this pull request\n",
		".github/dependabot.yml":           "version: 2\nupdates:\n",
		".gitignore":                       ".DS_Store\n.env\n/bin/\n",
	}
	ecosystems := []string{"github-actions"}
	switch project {
	case rustCLI:
		name := filepath.Base(repo)
		ecosystems = append(ecosystems, "cargo")
		files[".gitignore"] += "/target/\n"
		files["Cargo.toml"] = fmt.Sprintf("[package]\nname = %q\nversion = \"0.1.0\"\nedition = \"2024\"\n", name)
		if _, err := os.Stat("Cargo.toml"); os.IsNotExist(err) {
			if !rustName.MatchString(name) {
				return false, fmt.Errorf("invalid Rust package name: %s", name)
			}
			files["src/main.rs"] = "fn main() {\n    println!(\"{}\", env!(\"CARGO_PKG_NAME\"));\n}\n"
		}
	case goCLI:
		ecosystems = append(ecosystems, "gomod")
		files["go.mod"] = "module github.com/" + repo + "\n\ngo 1.26\n"
		if _, err := os.Stat("go.mod"); os.IsNotExist(err) {
			files["main.go"] = "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"" + filepath.Base(repo) + "\") }\n"
		}
	}
	if project != empty {
		for _, name := range []string{"ci.yml", "release.yml"} {
			data, err := templates.ReadFile(project.workflow(name))
			if err != nil {
				return false, err
			}
			files[".github/workflows/"+name] = strings.ReplaceAll(string(data), "__BINARY__", filepath.Base(repo))
		}
	}
	for _, e := range ecosystems {
		files[".github/dependabot.yml"] += "  - package-ecosystem: " + e + "\n    directory: /\n    schedule:\n      interval: weekly\n"
	}
	missing := false
	for path, text := range files {
		if _, err := os.Lstat(path); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return false, err
		}
		if readOnly {
			fmt.Println("missing", path)
			missing = true
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return false, err
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			return false, err
		}
		fmt.Println("created", path)
	}
	return missing, nil
}

func api(method, path string, body, result any) error {
	args := []string{"api", "-X", method, path}
	var input []byte
	if body != nil {
		var err error
		input, err = json.Marshal(body)
		if err != nil {
			return err
		}
		args = append(args, "--input", "-")
	}
	out, err := command(input, "gh", args...)
	if err != nil {
		return err
	}
	if result != nil {
		return json.Unmarshal([]byte(out), result)
	}
	return nil
}
