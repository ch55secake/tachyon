package main

import (
	"encoding/json"
	"fmt"
	"sort"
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

func (c config) auditRemote(repo string) error {
	fmt.Println(repo)
	s, err := mainSnapshot(repo)
	if err != nil {
		return err
	}
	p := identify(s.has)
	files, err := c.files(repo, p, "", s.has)
	if err != nil {
		return err
	}
	missing := s.missing(files)
	for _, path := range missing {
		fmt.Println("missing", path)
	}
	if err := c.configure(repo, p, true, false); err != nil {
		return err
	}
	if len(missing) > 0 {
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
		if err := c.auditRemote(r.NameWithOwner); err != nil {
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
