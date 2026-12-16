package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Read and propose changes against the same snapshot, independent of the local checkout.
type snapshot struct {
	repo, head, tree string
	paths            map[string]bool
}

func mainSnapshot(repo string) (snapshot, error) {
	s := snapshot{repo: repo, paths: map[string]bool{}}
	var head struct {
		SHA    string
		Commit struct{ Tree struct{ SHA string } }
	}
	if err := api("GET", "repos/"+repo+"/commits/main", nil, &head); err != nil {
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
		return s, fmt.Errorf("incomplete main tree for %s", repo)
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
	if err := api("GET", base+"/pulls?state=open&base=main&head="+owner+":"+branch, nil, &pulls); err != nil {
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
	return mustRun("gh", "pr", "create", "--repo", s.repo, "--head", branch, "--base", "main", "--title", title, "--body", body)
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
