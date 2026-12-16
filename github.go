package main

import (
	"fmt"
	"reflect"
	"strings"
)

type object = map[string]any

var checkNames = map[profile][]string{
	goCLI:   {"build-and-test / build", "build-and-test / test", "lint / lint"},
	rustCLI: {"build", "test", "clippy", "format", "docs"},
	python:  {"python"}, swift: {"swift"}, typescript: {"typescript"}, nix: {"nix"},
}

func (c config) ruleset(project profile) object {
	rules := []object{
		{"type": "deletion"}, {"type": "non_fast_forward"},
		{"type": "pull_request", "parameters": object{"required_approving_review_count": c.Protection.Approvals, "dismiss_stale_reviews_on_push": true, "require_code_owner_review": false, "require_last_push_approval": false, "required_review_thread_resolution": c.Protection.Resolve}},
	}
	if project != empty {
		checks := []object{}
		for _, name := range checkNames[project] {
			checks = append(checks, object{"context": name, "integration_id": 15368})
		}
		rules = append(rules, object{"type": "required_status_checks", "parameters": object{"strict_required_status_checks_policy": c.Protection.Strict, "required_status_checks": checks}})
	}
	return object{"name": "Tachyon", "target": "branch", "enforcement": "active", "conditions": object{"ref_name": object{"include": []string{"~DEFAULT_BRANCH"}, "exclude": []string{}}}, "rules": rules}
}

func (c config) configure(repo string, project profile, audit, preview bool) error {
	return c.configureWithCI(repo, project, audit, preview, true)
}

func (c config) configureWithCI(repo string, project profile, audit, preview, ciReady bool) error {
	path := "repos/" + repo
	var current object
	if err := api("GET", path, nil, &current); err != nil {
		return err
	}
	if current["default_branch"] != "main" {
		return fmt.Errorf("expected main as default branch")
	}
	settings := c.settings()
	drift := false
	for k, v := range settings {
		if current[k] != v {
			fmt.Println("set", k, v)
			drift = true
		}
	}
	if drift && !audit && !preview {
		if err := api("PATCH", path, settings, nil); err != nil {
			return err
		}
	}
	var sets []struct {
		ID   int
		Name string
	}
	if err := api("GET", path+"/rulesets?includes_parents=false&per_page=100", nil, &sets); err != nil {
		return err
	}
	method, url := "POST", path+"/rulesets"
	for _, s := range sets {
		if s.Name == "Tachyon" {
			method = "PUT"
			url += fmt.Sprintf("/%d", s.ID)
			break
		}
	}
	desired := c.ruleset(project)
	rulesDrift := method == "POST"
	if rulesDrift {
		fmt.Println("missing Tachyon ruleset")
	} else {
		var got object
		if err := api("GET", url, nil, &got); err != nil {
			return err
		}
		for _, key := range []string{"target", "enforcement", "conditions", "rules"} {
			if !contains(got[key], desired[key]) {
				rulesDrift = true
				fmt.Println("ruleset differs:", key)
			}
		}
	}
	if audit || preview || !rulesDrift {
		if audit && (drift || rulesDrift) {
			return fmt.Errorf("repository settings differ")
		}
		if !drift && !rulesDrift {
			fmt.Println("GitHub settings match")
		}
		return nil
	}
	if !ciReady {
		fmt.Println("merge the CI workflow and run apply again to require its checks")
		return nil
	}
	if project != empty {
		expected := project.ci()
		if project.binary() {
			data, err := templates.ReadFile(project.workflow("ci.yml"))
			if err != nil {
				return err
			}
			expected = string(data)
		}
		remote, err := command(nil, "gh", "api", path+"/contents/.github/workflows/ci.yml?ref=main", "-H", "Accept: application/vnd.github.raw+json")
		if err != nil || remote != strings.TrimSpace(expected) {
			var runs struct {
				Checks []struct {
					Name, Conclusion string
					App              struct{ ID int }
				} `json:"check_runs"`
			}
			if e := api("GET", path+"/commits/main/check-runs", nil, &runs); e != nil {
				return e
			}
			passed := map[string]bool{}
			for _, c := range runs.Checks {
				if c.App.ID == 15368 && c.Conclusion == "success" {
					passed[c.Name] = true
				}
			}
			for _, name := range checkNames[project] {
				if !passed[name] {
					return fmt.Errorf("missing successful check: %s", name)
				}
			}
		}
	}
	if err := api(method, url, desired, nil); err != nil {
		return err
	}
	fmt.Println("configured", repo)
	return nil
}

// GitHub returns additional defaults and can reorder rules.
func contains(got, want any) bool {
	switch w := want.(type) {
	case object:
		g, ok := got.(object)
		if !ok {
			return false
		}
		for k, v := range w {
			if !contains(g[k], v) {
				return false
			}
		}
	case []object:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return false
		}
		for _, v := range w {
			found := false
			for _, item := range g {
				if contains(item, v) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
	case []string:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return false
		}
		for i, v := range w {
			if g[i] != v {
				return false
			}
		}
	case int:
		return got == float64(w)
	default:
		return reflect.DeepEqual(got, want)
	}
	return true
}
