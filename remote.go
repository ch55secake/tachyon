package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
)

// Read and propose changes against the same snapshot, independent of the local checkout.
type snapshot struct {
	repo, base, head, tree string
	paths                  map[string]bool
}

func mainSnapshot(repo string) (snapshot, error) {
	return branchSnapshot(repo, "main")
}

func branchSnapshot(repo, branch string) (snapshot, error) {
	s := snapshot{repo: repo, base: branch, paths: map[string]bool{}}
	var head struct {
		SHA    string
		Commit struct{ Tree struct{ SHA string } }
	}
	if err := api("GET", "repos/"+repo+"/commits/"+url.PathEscape(branch), nil, &head); err != nil {
		return s, err
	}
	s.head, s.tree = head.SHA, head.Commit.Tree.SHA
	var listing struct {
		Truncated bool
		Tree      []struct{ Path string }
	}
	if err := api("GET", "repos/"+repo+"/git/trees/"+s.tree+"?recursive=1", nil, &listing); err != nil {
		return s, err
	}
	if listing.Truncated || s.head == "" || s.tree == "" {
		return s, fmt.Errorf("incomplete %s tree for %s", branch, repo)
	}
	for _, entry := range listing.Tree {
		s.paths[entry.Path] = true
	}
	return s, nil
}

func (s snapshot) has(path string) bool { return s.paths[path] }

func (s snapshot) missing(files map[string]string) []string {
	var paths []string
	for path := range files {
		if !s.has(path) {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths
}

func (s snapshot) propose(files map[string]string, branch, title string, preview bool) error {
	paths := s.missing(files)
	if len(paths) == 0 {
		return nil
	}
	var entries []object
	for _, path := range paths {
		fmt.Println("missing", path)
		entries = append(entries, object{"path": path, "type": "blob", "mode": "100644", "content": files[path]})
	}
	if preview {
		return nil
	}
	base := "repos/" + s.repo
	owner, _, _ := strings.Cut(s.repo, "/")
	var pulls []struct {
		URL string `json:"html_url"`
	}
	if err := api("GET", base+"/pulls?state=open&base="+url.QueryEscape(s.base)+"&head="+owner+":"+branch, nil, &pulls); err != nil {
		return err
	}
	if len(pulls) > 0 {
		fmt.Println("already proposed", pulls[0].URL)
		return nil
	}
	var tree, commit struct{ SHA string }
	if err := api("POST", base+"/git/trees", object{"base_tree": s.tree, "tree": entries}, &tree); err != nil {
		return err
	}
	if err := api("POST", base+"/git/commits", object{"message": title, "parents": []string{s.head}, "tree": tree.SHA}, &commit); err != nil {
		return err
	}
	if err := api("POST", base+"/git/refs", object{"ref": "refs/heads/" + branch, "sha": commit.SHA}, nil); err != nil {
		return err
	}
	body := "## Description\n\n" + title + "\n\n## Changes in this pull request\n\n- Add `" + strings.Join(paths, "`\n- Add `") + "`"
	return mustRun("gh", "pr", "create", "--repo", s.repo, "--head", branch, "--base", s.base, "--title", title, "--body", body)
}

func (c config) initRemote(repo string, p profile, cli, preview bool) error {
	out, err := command(nil, "gh", "repo", "view", repo, "--json", "isEmpty,defaultBranchRef,description")
	if err != nil {
		return err
	}
	var info struct {
		IsEmpty          bool
		Description      string
		DefaultBranchRef struct{ Name string }
	}
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		return err
	}
	s := snapshot{repo: repo, base: info.DefaultBranchRef.Name}
	if !info.IsEmpty {
		if s.base == "" {
			return fmt.Errorf("no default branch for %s", repo)
		}
		s, err = branchSnapshot(repo, s.base)
		if err != nil {
			return err
		}
	}
	if p == "" {
		p = identify(s.has)
		if p == empty {
			p = c.Profile
		}
	}
	if cli && (p == empty || p == nix) {
		return fmt.Errorf("--cli requires a CLI profile")
	}
	files, err := c.files(repo, p, info.Description, false, s.has)
	if err != nil {
		return err
	}
	if !info.IsEmpty {
		fmt.Println("scaffolding", repo, "against", s.base)
		return s.propose(files, "tachyon/repository-defaults", "chore: add missing repository defaults", preview)
	}
	if preview {
		fmt.Println("would create first commit on", repo, "main")
		for _, path := range s.missing(files) {
			fmt.Println("would create", path)
		}
		return nil
	}
	// GitHub's Git Data API cannot create the first ref in an empty repository.
	dir, err := os.MkdirTemp("", "tachyon-init-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := mustRun("gh", "repo", "clone", repo, dir, "--", "--no-checkout"); err != nil {
		return err
	}
	refs, err := command(nil, "git", "-C", dir, "for-each-ref", "--count=1")
	if err != nil {
		return err
	}
	if refs != "" {
		return fmt.Errorf("%s is no longer empty; rerun init to propose a pull request", repo)
	}
	if err := mustRun("git", "-C", dir, "symbolic-ref", "HEAD", "refs/heads/main"); err != nil {
		return err
	}
	if _, err := writeFilesAt(dir, files, false); err != nil {
		return err
	}
	for _, args := range [][]string{{"add", "--", "."}, {"commit", "-m", "chore: initialise repository"}, {"push", "origin", "main"}} {
		if err := mustRun("git", append([]string{"-C", dir}, args...)...); err != nil {
			return err
		}
	}
	return nil
}

func (c config) reconcile(repo string, audit, preview bool) error {
	fmt.Println(repo)
	s, err := mainSnapshot(repo)
	if err != nil {
		return err
	}
	p := identify(s.has)
	files, err := c.files(repo, p, "", false, s.has)
	if err != nil {
		return err
	}
	missing := s.missing(files)
	if len(missing) > 0 {
		if err := s.propose(files, "tachyon/repository-defaults", "chore: add missing repository defaults", audit || preview); err != nil {
			return err
		}
	}
	ciReady := p == empty || s.has(".github/workflows/ci.yml")
	if err := c.configureWithCI(repo, p, audit, preview, ciReady); err != nil {
		return err
	}
	if audit && len(missing) > 0 {
		return fmt.Errorf("missing files")
	}
	return nil
}

func (c config) auditOwner(owner string) error {
	if !validRepo.MatchString(owner + "/repo") {
		return fmt.Errorf("invalid owner")
	}
	out, err := command(nil, "gh", "repo", "list", owner, "--limit", "100000", "--json", "nameWithOwner")
	if err != nil {
		return err
	}
	var repos []struct{ NameWithOwner string }
	if err := json.Unmarshal([]byte(out), &repos); err != nil {
		return err
	}
	failed := 0
	for _, r := range repos {
		if err := c.reconcile(r.NameWithOwner, true, false); err != nil {
			fmt.Println(r.NameWithOwner, err)
			failed++
		}
	}
	fmt.Printf("%d repositories, %d need attention\n", len(repos), failed)
	if failed != 0 {
		return fmt.Errorf("audit found differences or errors")
	}
	return nil
}
