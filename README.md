# tachyon

Bootstrap GitHub repositories with your preferred defaults.

Install with Go 1.26 and authenticate the [GitHub CLI](https://cli.github.com/):

```sh
go install github.com/ch55secake/tachyon@latest
gh auth login
```

```sh
tachyon new my-tool --go --cli
tachyon new my-org/example --empty --private
```

`new` defaults to a public Go CLI under `ch55secake`. It clones into a new directory, pushes the initial commit to `main`, then configures GitHub. Private repository rules require a supporting GitHub plan.

From an existing checkout:

```sh
tachyon init   # add missing files, preserving existing ones
tachyon audit  # check local files and GitHub settings
tachyon apply  # update GitHub settings and the Tachyon ruleset
```

`init` detects `go.mod`. Go releases expect a single executable at the module root. Publish the generated workflows before applying required checks. `--empty` skips Go files and workflows.

Set `RELEASE_PLEASE_TOKEN` with repository contents and pull request write access to enable release PRs. Merging one publishes macOS and Linux archives for arm64 and amd64. Set `HOMEBREW_TAP_TOKEN` with Actions write access after installing `update-<binary>.yml` in `ch55secake/homebrew-tap`.
