package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type profileSpec struct {
	manifest, ecosystem, ignore string
	build, output, usage        string
}

var profiles = map[profile]profileSpec{
	goCLI:      {manifest: "go.mod", build: "go build -o bin/__NAME__ .", output: "bin/__NAME__", usage: "./bin/__NAME__"},
	rustCLI:    {manifest: "Cargo.toml", build: "cargo build --release", output: "target/release/__NAME__", usage: "./target/release/__NAME__"},
	python:     {"pyproject.toml", "pip", "__pycache__/\n.venv/\n/dist/\n*.egg-info/\n/build/\n", "python3 -m pip wheel . --no-deps -w dist", "dist", "__NAME__"},
	typescript: {"package.json", "npm", "/node_modules/\n/dist/\n", "npm run build", "dist", "node dist/main.js"},
	swift:      {"Package.swift", "swift", "/.build/\n", "swift build -c release", ".build/release/__NAME__", "swift run __NAME__"},
	nix:        {manifest: "flake.nix", ignore: "/result\n", build: "nix build", output: "result", usage: "nix run ."},
}

func (p profile) valid() bool  { _, ok := profiles[p]; return ok || p == empty }
func (p profile) binary() bool { return p == goCLI || p == rustCLI }

func localFile(path string) bool {
	_, err := os.Lstat(path)
	return !os.IsNotExist(err)
}

func identify(has func(string) bool) profile {
	for _, p := range []profile{goCLI, rustCLI, swift, python, typescript, nix} {
		if has(profiles[p].manifest) {
			return p
		}
	}
	return empty
}

func (c config) prompt(in io.Reader, out io.Writer) ([]string, error) {
	reader := bufio.NewScanner(in)
	answers := []string{"", string(c.Profile), c.Visibility, "", "n"}
	for i, label := range []string{"Repository [owner/]name", "Profile (go/rust/python/swift/typescript/nix/empty)", "Visibility (public/private)", "Description", "Create repository?"} {
		if _, err := fmt.Fprintf(out, "%s [%s]: ", label, answers[i]); err != nil {
			return nil, err
		}
		if !reader.Scan() {
			return nil, fmt.Errorf("creation cancelled")
		}
		if s := strings.TrimSpace(reader.Text()); s != "" {
			answers[i] = s
		}
	}
	if !strings.EqualFold(answers[4], "y") && !strings.EqualFold(answers[4], "yes") {
		return nil, fmt.Errorf("creation cancelled")
	}
	if !profile(answers[1]).valid() || answers[2] != "public" && answers[2] != "private" || strings.HasPrefix(answers[0], "-") || answers[0] == "" {
		return nil, fmt.Errorf("invalid repository, profile or visibility")
	}
	return []string{answers[0], "--" + answers[1], "--" + answers[2], "--description", answers[3]}, nil
}

func (c config) readme(repo string, p profile, description string, brew bool) string {
	name := filepath.Base(repo)
	s := "# " + name + "\n"
	if description != "" {
		s += "\n" + description + "\n"
	}
	if p == empty {
		return s
	}
	spec := profiles[p]
	install, run := spec.build, spec.usage
	switch p {
	case python:
		install = "python3 -m pip install ."
	case typescript:
		install = "npm install\nnpm run build"
	}
	if brew {
		install = "brew install " + c.tapName() + "/" + name
		run = name
	}
	return s + strings.ReplaceAll("\n## Installation\n\n```sh\n"+install+"\n```\n\n## Usage\n\n```sh\n"+run+"\n```\n", "__NAME__", name)
}

func (p profile) nova(name string) string {
	spec := profiles[p]
	args := strings.Fields(strings.ReplaceAll(spec.build, "__NAME__", name))
	requirements := fmt.Sprintf("[requirements]\ntools = [%q]\n", args[0])
	// Nova rejects symlink components such as result and .build/release.
	if p == nix || p == swift {
		return requirements
	}
	return requirements + fmt.Sprintf("\n[[artifacts]]\ncommand = [\"%s\"]\npaths = [%q]\n", strings.Join(args, `", "`), strings.ReplaceAll(spec.output, "__NAME__", name))
}

func addStarter(files map[string]string, p profile, name string) {
	switch p {
	case python:
		files["pyproject.toml"] = fmt.Sprintf(`[build-system]
requires = ["setuptools>=68"]
build-backend = "setuptools.build_meta"

[project]
name = %q
version = "0.1.0"
requires-python = ">=3.11"

[project.scripts]
%q = "cli:main"

[tool.setuptools]
py-modules = ["cli"]
`, name, name)
		files["cli.py"] = fmt.Sprintf("def main():\n    print(%q)\n\n\nif __name__ == \"__main__\":\n    main()\n", name)
	case typescript:
		files["package.json"] = fmt.Sprintf(`{
  "name": %q,
  "version": "0.1.0",
  "private": true,
  "bin": "./dist/main.js",
  "scripts": {
    "build": "tsc",
    "typecheck": "tsc --noEmit",
    "test": "npm run build && node dist/main.js"
  },
  "devDependencies": {"typescript": "^5.9.3"}
}
`, strings.ToLower(name))
		files["tsconfig.json"] = `{"compilerOptions":{"outDir":"dist","target":"ES2022","strict":true},"include":["src"]}
`
		files["src/main.ts"] = fmt.Sprintf("#!/usr/bin/env node\nconsole.log(%q);\n", name)
	case swift:
		files["Package.swift"] = fmt.Sprintf(`// swift-tools-version: 6.0
import PackageDescription

let package = Package(
    name: %q,
    targets: [.executableTarget(name: %q)]
)
`, name, name)
		files["Sources/"+name+"/main.swift"] = fmt.Sprintf("print(%q)\n", name)
	case nix:
		files["flake.nix"] = strings.ReplaceAll(`{
  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
  outputs = { nixpkgs, ... }: {
    packages = nixpkgs.lib.genAttrs [
      "aarch64-darwin" "x86_64-darwin" "aarch64-linux" "x86_64-linux"
    ] (system: {
      default = nixpkgs.legacyPackages.${system}.writeShellScriptBin "__NAME__" "echo __NAME__";
    });
  };
}
`, "__NAME__", name)
	}
}

const izanamiWorkflow = `name: Izanami
on:
  pull_request:
  push:
    branches: [main]
permissions:
  contents: read
jobs:
  inspect:
    uses: ch55secake/cheesecake-factory/.github/workflows/izanami.yml@8792a9604331f9ebb844c4f31473c0e6d5862c25
`

func (p profile) ci() string {
	runner := "ubuntu-latest"
	steps := ""
	switch p {
	case python:
		steps = `      - uses: actions/setup-python@ece7cb06caefa5fff74198d8649806c4678c61a1
        with:
          python-version: "3.12"
      - run: python -m pip install .
      - run: python -m unittest discover
`
	case typescript:
		steps = `      - uses: actions/setup-node@249970729cb0ef3589644e2896645e5dc5ba9c38
        with:
          node-version: "24"
      - run: npm install
      - run: npm run typecheck
      - run: npm run build
      - run: npm test
`
	case swift:
		runner = "macos-15"
		steps = `      - run: swift build -c release
      - if: hashFiles('Tests/**/*.swift') != ''
        run: swift test
`
	case nix:
		steps = `      - uses: cachix/install-nix-action@3dc140bfc76c49fbd4dd958429132e3746bcb086
      - run: nix flake check
      - run: nix build
`
	}
	return fmt.Sprintf(`name: CI
on:
  pull_request:
  push:
    branches: [main]
permissions:
  contents: read
jobs:
  %s:
    runs-on: %s
    steps:
      - uses: actions/checkout@d23441a48e516b6c34aea4fa41551a30e30af803
%s`, p, runner, steps)
}
