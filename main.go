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

const usage = `tachyon new [[owner/]name] [profile] [--description TEXT] [--public | --private] [--secrets | --no-secrets] [--homebrew | --no-homebrew] [--dry-run]
tachyon init [[owner/]name] [profile] [--dry-run]
tachyon audit [owner/name | --owner OWNER]
tachyon apply [owner/name] [--secrets] [--dry-run]
tachyon homebrew init [--dry-run]
tachyon secrets <set|status|remove> [CONFLUX_TOKEN|HOMEBREW_TAP_TOKEN]

Profiles: --go, --rust, --python, --swift, --typescript, --nix, --empty.
Run local commands from the repository root. Requires git and gh.`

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
	goCLI      profile = "go"
	rustCLI    profile = "rust"
	python     profile = "python"
	swift      profile = "swift"
	typescript profile = "typescript"
	nix        profile = "nix"
	empty      profile = "empty"
)

func detectProfile() profile {
	return identify(localFile)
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
	if action != "new" && action != "init" && action != "audit" && action != "apply" && action != "homebrew" {
		return fmt.Errorf("unknown command\n%s", usage)
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if action == "homebrew" {
		return cfg.homebrewInit(args[1:])
	}
	if action == "audit" && len(args) == 3 && args[1] == "--owner" {
		return cfg.auditOwner(args[2])
	}
	if action == "new" && (len(args) == 1 || len(args) == 2 && args[1] == "--dry-run") {
		options, err := cfg.prompt(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
		args = append(args, options...)
	}
	repo, visibility, description := "", "", ""
	var project profile
	var cli, secrets, skipSecrets, preview, brew, skipBrew bool
	for i := 1; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--description":
			if action != "new" || i+1 >= len(args) {
				return fmt.Errorf("expected --description TEXT with new")
			}
			i++
			description = args[i]
		case "--homebrew":
			brew = true
		case "--no-homebrew":
			skipBrew = true
		case "--go", "--rust", "--python", "--swift", "--typescript", "--nix", "--empty":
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
			if repo != "" || strings.HasPrefix(a, "-") {
				return fmt.Errorf("unexpected argument %q", a)
			}
			repo = a
		}
	}
	if cli && (project == empty || action == "apply" || action == "audit") ||
		action != "new" && (visibility != "" || skipSecrets || brew || skipBrew) || brew && skipBrew ||
		skipSecrets && secrets || preview && action == "audit" ||
		secrets && (project == empty || action != "new" && action != "apply") {
		return fmt.Errorf("invalid options\n%s", usage)
	}
	if (action == "audit" || action == "apply") && repo != "" {
		if !validRepo.MatchString(repo) || secrets {
			return fmt.Errorf("expected owner/name; provision secrets from a local checkout")
		}
		return cfg.reconcile(repo, action == "audit", preview)
	}
	if action == "new" || action == "init" && repo != "" {
		if !strings.Contains(repo, "/") {
			repo = cfg.Owner + "/" + repo
		}
		if !validRepo.MatchString(repo) {
			return fmt.Errorf("expected [owner/]name")
		}
		if action == "init" {
			return cfg.initRemote(repo, project, cli, preview)
		}
		dir := filepath.Base(repo)
		if project == "" {
			project = cfg.Profile
		}
		if visibility == "" {
			visibility = "--" + cfg.Visibility
		}
		owner, _, _ := strings.Cut(repo, "/")
		distribute := project.binary() && visibility == "--public"
		if brew && !distribute {
			return fmt.Errorf("publishing to Homebrew requires a public Go or Rust CLI")
		}
		brew = brew || !skipBrew && distribute && cfg.Homebrew.Enabled && strings.EqualFold(owner, cfg.Owner)
		if brew && !formulaName.MatchString(dir) {
			return fmt.Errorf("invalid Homebrew formula name: %s", dir)
		}
		if (skipBrew || visibility == "--private") && cfg.Secrets.Release == "" {
			cfg.Secrets.Automatic = false
		}
		secrets = secrets || !skipSecrets && project.binary() && cfg.automatic(repo, project)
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
	if (project == empty || project == nix) && cli {
		return fmt.Errorf("--cli requires a CLI profile")
	}
	if !project.binary() && secrets {
		return fmt.Errorf("--secrets requires a Go or Rust project")
	}
	var tokens map[string]string
	if secrets {
		tokens, err = cfg.tokens(preview, skipBrew || visibility == "--private")
		if err != nil {
			return err
		}
	}
	if action == "new" {
		if preview {
			fmt.Println("would create", repo, visibility, project)
			if brew {
				fmt.Println("would register formula in", cfg.Homebrew.Tap)
			}
			files, err := cfg.files(repo, project, description, brew, func(string) bool { return false })
			if err != nil {
				return err
			}
			for path := range files {
				fmt.Println("would create", path)
			}
			for key, value := range cfg.settings() {
				fmt.Println("set", key, value)
			}
			fmt.Printf("approvals: %d, resolve conversations: %t, up to date: %t, checks: %v\n", cfg.Protection.Approvals, cfg.Protection.Resolve, cfg.Protection.Strict, checkNames[project])
			return nil
		}
		create := []string{"repo", "create", repo, visibility, "--clone"}
		if description != "" {
			create = append(create, "--description", description)
		}
		if err := mustRun("gh", create...); err != nil {
			return err
		}
		if err := os.Chdir(filepath.Base(repo)); err != nil {
			return err
		}
		if err := mustRun("git", "symbolic-ref", "HEAD", "refs/heads/main"); err != nil {
			return err
		}
	}
	if action != "apply" {
		files, err := cfg.files(repo, project, description, brew, localFile)
		if err != nil {
			return err
		}
		missing, err := writeFiles(files, preview || action == "audit")
		if err != nil {
			return err
		}
		if action == "audit" {
			if err := cfg.configure(repo, project, true, false); err != nil {
				return err
			}
			if missing {
				return fmt.Errorf("missing files")
			}
			return nil
		}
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
		if err := cfg.configure(repo, project, false, false); err != nil {
			return err
		}
		if brew {
			return cfg.register(repo, false)
		}
		return nil
	}
	return cfg.reconcile(repo, false, preview)
}

func (p profile) workflow(name string) string {
	if p == rustCLI {
		return "templates/rust-" + name
	}
	return "templates/" + name
}

func (c config) files(repo string, project profile, description string, brew bool, has func(string) bool) (map[string]string, error) {
	files := map[string]string{
		"README.md":                        c.readme(repo, project, description, brew),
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
		if !has("Cargo.toml") {
			if !rustName.MatchString(name) {
				return nil, fmt.Errorf("invalid Rust package name: %s", name)
			}
			files["src/main.rs"] = "fn main() {\n    println!(\"{}\", env!(\"CARGO_PKG_NAME\"));\n}\n"
		}
	case goCLI:
		ecosystems = append(ecosystems, "gomod")
		files["go.mod"] = "module github.com/" + repo + "\n\ngo 1.26\n"
		if !has("go.mod") {
			files["main.go"] = "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"" + filepath.Base(repo) + "\") }\n"
		}
	}
	if project.binary() {
		files["conflux.toml"] = fmt.Sprintf(`repository = %q

[artifacts]
archive = "%s_{version}_{os}_{arch}.tar.gz"
checksums = "checksums.txt"
targets = ["darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64"]
`, repo, filepath.Base(repo))
		for _, name := range []string{"ci.yml", "release.yml"} {
			data, err := templates.ReadFile(project.workflow(name))
			if err != nil {
				return nil, err
			}
			files[".github/workflows/"+name] = strings.ReplaceAll(string(data), "__BINARY__", filepath.Base(repo))
			if name == "release.yml" {
				files[".github/workflows/"+name] = strings.ReplaceAll(files[".github/workflows/"+name], "ch55secake/homebrew-tap", c.Homebrew.Tap)
			}
		}
	} else if project != empty {
		spec := profiles[project]
		if spec.ecosystem != "" {
			ecosystems = append(ecosystems, spec.ecosystem)
		}
		files[".gitignore"] += spec.ignore
		if !has(spec.manifest) {
			addStarter(files, project, filepath.Base(repo))
		}
		files[".github/workflows/ci.yml"] = project.ci()
	}
	if project != empty {
		if c.Integrations.Nova {
			files["nova.toml"] = project.nova(filepath.Base(repo))
		}
		if c.Integrations.Izanami && project.binary() {
			files[".github/workflows/izanami.yml"] = izanamiWorkflow
		}
	}
	for _, e := range ecosystems {
		files[".github/dependabot.yml"] += "  - package-ecosystem: " + e + "\n    directory: /\n    schedule:\n      interval: weekly\n"
	}
	return files, nil
}

func writeFiles(files map[string]string, readOnly bool) (bool, error) {
	return writeFilesAt(".", files, readOnly)
}

func writeFilesAt(dir string, files map[string]string, readOnly bool) (bool, error) {
	missing := false
	for path, text := range files {
		path = filepath.Join(dir, path)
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
