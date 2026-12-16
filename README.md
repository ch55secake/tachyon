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
```

`new` defaults to a public Go CLI under `ch55secake`. It clones into a new directory, pushes the initial commit to `main`, then configures GitHub. Private repository rules require a supporting GitHub plan.

From an existing checkout:

```sh
tachyon init   # add missing files, preserving existing ones
tachyon audit  # check local files and GitHub settings
tachyon apply  # update GitHub settings and the Tachyon ruleset
```

`new` and `apply` enable **Always suggest updating pull request branches**, **Allow auto-merge**, and **Automatically delete head branches**. `audit` reports any of these settings that are off.

`init`, `audit` and `apply` detect `go.mod` or `Cargo.toml`. Go releases expect a single executable at the module root. Rust releases expect a binary named after the repository. Publish the generated workflows before applying required checks. `--empty` skips language files and workflows.

To copy release secrets from your environment into GitHub Actions, use `tachyon new my-tool --rust --secrets` or `tachyon apply --secrets`. This sets or replaces only the non-empty variables below, before the first push for new repositories.

Set `RELEASE_PLEASE_TOKEN` with repository contents and pull request write access to enable release PRs. Merging one publishes macOS and Linux archives for arm64 and amd64. Set `HOMEBREW_TAP_TOKEN` with Actions write access after installing `update-<binary>.yml` in `ch55secake/homebrew-tap`.
