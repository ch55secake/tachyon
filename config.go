package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

type config struct {
	Owner      string  `toml:"owner"`
	Visibility string  `toml:"visibility"`
	Profile    profile `toml:"profile"`
	Homebrew   struct {
		Enabled bool   `toml:"enabled"`
		Tap     string `toml:"tap"`
	} `toml:"homebrew"`
	Integrations struct {
		Nova    bool `toml:"nova"`
		Izanami bool `toml:"izanami"`
	} `toml:"integrations"`
	GitHub struct {
		Update      bool `toml:"allow_update_branch"`
		Merge       bool `toml:"allow_auto_merge"`
		MergeCommit bool `toml:"allow_merge_commit"`
		Squash      bool `toml:"allow_squash_merge"`
		Rebase      bool `toml:"allow_rebase_merge"`
		Delete      bool `toml:"delete_branch_on_merge"`
		Wiki        bool `toml:"has_wiki"`
		Projects    bool `toml:"has_projects"`
	} `toml:"github"`
	Protection struct {
		Approvals int  `toml:"approvals"`
		Resolve   bool `toml:"require_conversation_resolution"`
		Strict    bool `toml:"require_up_to_date"`
	} `toml:"protection"`
	Secrets struct {
		Automatic bool   `toml:"automatic"`
		Release   string `toml:"conflux"`
		Legacy    string `toml:"release_please"`
		Tap       string `toml:"homebrew_tap"`
	} `toml:"secrets"`
}

func defaults() config {
	c := config{Owner: "ch55secake", Visibility: "public", Profile: goCLI}
	c.Homebrew.Tap = "ch55secake/homebrew-tap"
	c.GitHub.Update, c.GitHub.Merge, c.GitHub.Delete = true, true, true
	c.GitHub.MergeCommit, c.GitHub.Rebase = true, true
	c.Protection.Resolve, c.Protection.Strict = true, true
	return c
}

func loadConfig() (config, error) {
	c := defaults()
	root := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(root) {
		home, err := os.UserHomeDir()
		if err != nil {
			return c, err
		}
		root = filepath.Join(home, ".config")
	}
	path := filepath.Join(root, "tachyon", "config.toml")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	meta, err := toml.Decode(string(data), &c)
	if err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if keys := meta.Undecoded(); len(keys) > 0 {
		return c, fmt.Errorf("%s: unknown setting %s", path, keys[0])
	}
	switch {
	case !validRepo.MatchString(c.Owner + "/repo"):
		return c, fmt.Errorf("%s: invalid owner", path)
	case c.Visibility != "public" && c.Visibility != "private":
		return c, fmt.Errorf("%s: expected public or private visibility", path)
	case !validRepo.MatchString(c.Homebrew.Tap) || !strings.HasPrefix(filepath.Base(c.Homebrew.Tap), "homebrew-") || filepath.Base(c.Homebrew.Tap) == "homebrew-":
		return c, fmt.Errorf("%s: expected owner/homebrew-name for tap", path)
	case !c.Profile.valid():
		return c, fmt.Errorf("%s: unknown profile", path)
	case !c.GitHub.MergeCommit && !c.GitHub.Squash && !c.GitHub.Rebase:
		return c, fmt.Errorf("%s: enable at least one merge method", path)
	case c.Protection.Approvals < 0 || c.Protection.Approvals > 10:
		return c, fmt.Errorf("%s: approvals must be 0–10", path)
	}
	if c.Secrets.Legacy != "" {
		if c.Secrets.Release != "" {
			return c, fmt.Errorf("%s: configure only secrets.conflux", path)
		}
		c.Secrets.Release = c.Secrets.Legacy
	}
	for _, source := range []string{c.Secrets.Release, c.Secrets.Tap} {
		if source != "" && source != "env" && source != "keychain" {
			return c, fmt.Errorf("%s: secret sources must be env or keychain", path)
		}
	}
	if c.Secrets.Automatic && (c.Secrets.Release == "" && c.Secrets.Tap == "" || !meta.IsDefined("owner")) {
		return c, fmt.Errorf("%s: automatic secrets require an explicit owner and at least one source", path)
	}
	return c, nil
}

func (c config) settings() object {
	g := c.GitHub
	return object{
		"allow_update_branch":    g.Update,
		"allow_auto_merge":       g.Merge,
		"allow_merge_commit":     g.MergeCommit,
		"allow_squash_merge":     g.Squash,
		"allow_rebase_merge":     g.Rebase,
		"delete_branch_on_merge": g.Delete,
		"has_wiki":               g.Wiki,
		"has_projects":           g.Projects,
	}
}

func (c config) automatic(repo string, p profile) bool {
	owner, _, _ := strings.Cut(repo, "/")
	return c.Secrets.Automatic && p != empty && strings.EqualFold(owner, c.Owner)
}

func (c config) tokens(preview, skipTap bool) (map[string]string, error) {
	sources := map[string]string{releaseToken: c.Secrets.Release, tapToken: c.Secrets.Tap}
	explicit := c.Secrets.Release != "" || c.Secrets.Tap != ""
	values := map[string]string{}
	for name, source := range sources {
		if explicit && source == "" || skipTap && name == tapToken {
			continue
		}
		if preview {
			if explicit || os.Getenv(name) != "" {
				fmt.Println("would set", name)
			}
			continue
		}
		account := name
		if name == releaseToken && c.Secrets.Legacy != "" {
			account = "RELEASE_PLEASE_TOKEN"
		}
		value := os.Getenv(account)
		if source == "keychain" {
			var err error
			value, err = command(nil, securityPath, "find-generic-password", "-s", "tachyon", "-a", account, "-w")
			if err != nil {
				return nil, fmt.Errorf("cannot read %s; run `tachyon secrets set %s`: %w", name, name, err)
			}
		}
		if value != "" {
			values[name] = value
		} else if explicit {
			return nil, fmt.Errorf("missing %s in %s", name, source)
		}
	}
	if !preview && len(values) == 0 {
		return nil, fmt.Errorf("--secrets requires CONFLUX_TOKEN or HOMEBREW_TAP_TOKEN")
	}
	return values, nil
}
