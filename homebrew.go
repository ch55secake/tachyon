package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var formulaName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

func (c config) homebrewInit(args []string) error {
	if len(args) < 1 || args[0] != "init" || len(args) > 2 || len(args) == 2 && args[1] != "--dry-run" {
		return fmt.Errorf("expected homebrew init [--dry-run]")
	}
	repo, err := command(nil, "gh", "repo", "view", "--json", "nameWithOwner,isPrivate", "--jq", "select(.isPrivate == false) | .nameWithOwner")
	if err != nil {
		return err
	}
	if !validRepo.MatchString(repo) || !detectProfile().binary() {
		return fmt.Errorf("run from a public Go or Rust CLI root")
	}
	return c.register(repo, len(args) == 2)
}

func (c config) tapFiles(repo string) (map[string]string, error) {
	name := filepath.Base(repo)
	if !validRepo.MatchString(repo) || !formulaName.MatchString(name) {
		return nil, fmt.Errorf("expected a lowercase, hyphen-separated Homebrew name")
	}
	class := ""
	for _, part := range strings.Split(name, "-") {
		class += strings.ToUpper(part[:1]) + part[1:]
	}
	render := strings.NewReplacer("__REPO__", repo, "__BIN__", name, "__CLASS__", class, "__DIR__", name[:1], "__TAP__", c.tapName())
	files := map[string]string{}
	for template, path := range map[string]string{"tap.yml": ".github/workflows/update-" + name + ".yml", "formula.py": "scripts/update_" + name + ".py"} {
		text, err := templates.ReadFile("templates/" + template)
		if err != nil {
			return nil, err
		}
		files[path] = render.Replace(string(text))
	}
	return files, nil
}

func (c config) register(repo string, preview bool) error {
	files, err := c.tapFiles(repo)
	if err != nil {
		return err
	}
	name := filepath.Base(repo)
	fmt.Println("Homebrew:", c.Homebrew.Tap, name)
	s, err := mainSnapshot(c.Homebrew.Tap)
	if err != nil {
		return err
	}
	if s.has(".github/workflows/update-" + name + ".yml") {
		fmt.Println("update workflow already exists")
		return nil
	}
	if s.has("scripts/update_"+name+".py") || s.has("Formula/"+name[:1]+"/"+name+".rb") {
		return fmt.Errorf("existing tap files for %s; review manually", name)
	}
	return s.propose(files, "tachyon/formula-"+name, "feat: register "+name+" release updates", preview)
}

func (c config) tapName() string {
	return strings.Replace(c.Homebrew.Tap, "/homebrew-", "/", 1)
}
