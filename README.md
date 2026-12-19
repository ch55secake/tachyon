# tachyon

Bootstrap GitHub repositories with your preferred defaults.

Install with Go 1.26 and authenticate the [GitHub CLI](https://cli.github.com/):

```sh
go install github.com/ch55secake/tachyon@latest
gh auth login
```

```sh
tachyon new my-tool --go --cli
tachyon new my-rust-tool --rust --cli
tachyon new my-org/example --empty --private
tachyon new
```

Run `tachyon new` without a name for guided setup. Use `--description "..."` with a name to set the GitHub description and README introduction. Generated READMEs include installation and usage examples for the selected profile.

`new` defaults to a public Go CLI under `ch55secake`. It clones into a new directory, pushes the initial commit to `main`, then configures GitHub. Private repository rules require a supporting GitHub plan.

## Existing repositories

Scaffold a GitHub repository without cloning it yourself:

```sh
tachyon init my-tool --rust --dry-run
tachyon init my-tool --rust
tachyon init my-org/existing-tool
```

Use a short name for your configured owner. Tachyon pushes the first commit to `main` for an empty repository. Otherwise it opens a PR against the default branch for missing files only. An explicit profile takes precedence over a detected manifest, then the configured default.

Without a repository name, `init` writes missing files locally for you to review and commit:

```sh
tachyon init   # add missing files, preserving existing ones
tachyon audit  # check local files and GitHub settings
tachyon apply  # propose missing files and update GitHub settings
```

By default, `new` and `apply` enable **Always suggest updating pull request branches**, **Allow auto-merge**, and **Automatically delete head branches**. `audit` checks against your configured preferences.

`init` only scaffolds files. To configure GitHub settings and required checks after the files land on `main`, run `apply`. You can also audit and apply remotely:

```sh
tachyon audit --owner ch55secake
tachyon audit ch55secake/example
tachyon apply ch55secake/example --dry-run
tachyon apply ch55secake/example
```

`audit` exits nonzero for differences or errors. `apply` opens a PR for missing files, preserving existing files and reusing an open proposal. Settings are applied directly. If CI is missing, merge the PR and run `apply` again to require its checks.

## Profiles

| Flag | Detected by | Starter |
| --- | --- | --- |
| `--go` | `go.mod` | Go CLI with Conflux |
| `--rust` | `Cargo.toml` | Cargo CLI with Conflux |
| `--python` | `pyproject.toml` | Python package with a console script |
| `--swift` | `Package.swift` | SwiftPM executable |
| `--typescript` | `package.json` | npm CLI with TypeScript |
| `--nix` | `flake.nix` | Runnable flake |
| `--empty` | No manifest | Repository files only |

Go releases expect a single executable at the module root. Rust releases expect a binary named after the repository. The other language profiles include CI without binary publishing.

## Configuration

Set any of these defaults in `~/.config/tachyon/config.toml` (or `$XDG_CONFIG_HOME/tachyon/config.toml`):

```toml
owner = "ch55secake"
visibility = "public"
profile = "go" # profile flag without the leading --

[github]
allow_update_branch = true
allow_auto_merge = true
allow_merge_commit = true
allow_squash_merge = false
allow_rebase_merge = true
delete_branch_on_merge = true
has_wiki = false
has_projects = false

[protection]
approvals = 0
require_conversation_resolution = true
require_up_to_date = true

[integrations]
nova = true
izanami = true

[homebrew]
enabled = true
tap = "ch55secake/homebrew-tap"
```

Visibility applies to `new` only. Override defaults with `tachyon new other-org/tool --private --rust` or `--public`, `--go` and `--empty`. Add `--dry-run` to `new`, `init` or `apply` to preview changes without writing files, reading Keychain or modifying GitHub.

The integrations and automatic Homebrew registration are opt-in. Nova adds tool requirements in `nova.toml` and artifact retrieval for Go, Rust, Python and TypeScript. Izanami adds inspections for Go and Rust pull requests and pushes to `main`.

## Homebrew

```sh
tachyon new my-tool --rust --homebrew
tachyon homebrew init --dry-run
tachyon homebrew init
```

Automatic registration applies to public Go and Rust CLIs under your configured owner. Use `--no-homebrew` to skip registration. Use lowercase, hyphen-separated repository names. `homebrew init` registers an existing public CLI from its checkout.

Merge the tap PR before publishing. Its `update-<binary>.yml` workflow generates the formula from all four GitHub archive digests and opens a formula update PR. Tachyon's Go and Rust release workflows dispatch it with `HOMEBREW_TAP_TOKEN`. For an existing compatible release, run `gh workflow run update-my-tool.yml -R ch55secake/homebrew-tap` after the tap PR merges.

## Release secrets

Use `tachyon new my-tool --rust --secrets` or `tachyon apply --secrets` to set or replace GitHub Actions secrets. By default Tachyon copies whichever of the two environment variables below are non-empty.

Conflux opens a release PR from Conventional Commits and updates the changelog and any Cargo version files. Merging it publishes macOS and Linux archives for arm64 and amd64. Set `CONFLUX_TOKEN` with repository contents and pull request write access if the built-in Actions token cannot open PRs or you want PR checks to run automatically. Set `HOMEBREW_TAP_TOKEN` with Actions write access after installing `update-<binary>.yml` in `ch55secake/homebrew-tap`.

To provision secrets before the first push, append this section to the config above:

```toml
[secrets]
automatic = true
conflux = "env"
homebrew_tap = "keychain"
```

Each source can be `env` or `keychain`. Once you specify sources, only listed tokens are copied and each is required. Keep token values out of TOML.

On macOS, manage local Keychain entries with:

```sh
tachyon secrets set                       # prompt for both tokens
tachyon secrets set HOMEBREW_TAP_TOKEN    # replace one token
tachyon secrets status                    # check presence without reading values
tachyon secrets remove CONFLUX_TOKEN
```

Omit the token name to target both entries. Removal asks for confirmation and only deletes local copies. To update an existing repository's Actions secrets, run `tachyon apply --secrets` from its root.

Automatic provisioning applies only to new Go and Rust repositories under the explicitly configured owner. Use `--no-secrets` to skip it. Other owners and existing repositories require `--secrets`.
