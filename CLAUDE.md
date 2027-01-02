<!-- SPDX-License-Identifier: BSD-2-Clause -->
<!-- SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee> -->

# ci

The reusable workflows, Go tools, acceptance harness, lint configuration
and Renovate presets every pisati-platform repository shares. main is
released at most once a day, when something callers use has changed;
callers pin a release and check out its commit into `.ci/`; `README.md`
says how. A change here reaches a
caller only through the pull request that moves its pin, so anything a
caller sees is an interface, and README.md's "What breaks a caller" is
the one list of what that covers: change it so that old callers keep
working, or mark the commit as breaking them (below). The one exception
is `renovate/default.json`: every repository reads it from main, so a
change to it takes effect everywhere on its merge, with no pin to hold it.

## CRITICAL: Git Commit Message Format

**No other AI/LLM attribution in any format may appear in a git message.**

[Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/):
`type(area): subject`, such as `fix(scan): read an empty report`. The area
is optional. The subject is in imperative mood ("fix", not "fixed" or
"fixes"). Then a blank line, and a body wrapped at ~75 columns saying why
the change is needed rather than only what it does.

The types, and no others. Pick one by what a caller notices: the first
four are listed in the release notes, the others are not.

- `feat`: something new that a caller can use
- `fix`: a fault repaired, or a dependency a caller runs updated
- `perf`: the same result, faster or with less memory
- `revert`: an earlier change taken back
- `docs`: documentation alone
- `test`: tests alone
- `refactor`: code rewritten, with the same behaviour
- `build`: how something is built
- `ci`: ci's own workflows
- `chore`: everything else, such as an update of a tool only ci uses

A pull request is squashed, and **its title becomes the first line of the
commit on main**. So the title follows the same form, and `pr-title.yml`
checks it. Keep the title at 65 characters or fewer, since GitHub adds the
pull request's number.

release-please reads the whole message of each commit on main. So never
write a `Release-As:` line in a commit's body, and never start a paragraph
there like a subject, such as `fix: …`, unless it should be a second entry
in the release notes.

These two lines MUST end EVERY body:

Developed-by: Aryan Ameri <github@aryan.ameri.coffee>
Assisted-by: <NAME_OF_LLM_MODEL>

E.g. `Assisted-by: <Claude:claude-4.6-opus>` for Claude Opus 4.6;
`<Claude:claude-5-fable>` for Claude 5 Fable. Never add `Co-Authored-By`.

- Sign every commit (`git commit -S`); main accepts only verified
  signatures. Renovate's merges are squashes, which GitHub signs
- Write commit messages as if a human wrote them, and say why, not what

A change that breaks callers, by README.md's "What breaks a caller", has a
`!` before the colon, in the pull request's title too, and a
`BREAKING CHANGE: <what breaks>` line directly above those two lines:

```
feat(lint)!: read the DHI login from the environment

Why the change is needed.

BREAKING CHANGE: lint.yml no longer takes the input dhi-username.
Developed-by: Aryan Ameri <github@aryan.ameri.coffee>
Assisted-by: <NAME_OF_LLM_MODEL>
```

It makes the next release major, and its text stands in the release notes.
When unsure whether a change breaks callers, mark it: a needless major only
waits for an approval.

## Releases

`self-ci.yml` runs daily on main, and once `required` passes there its
`release` job (`cmd/pisati-release`) releases what has changed since the
last release: the next vX.Y.Z tag at the commit it tested, as an immutable
GitHub Release. No merge releases anything by itself, since every release
opens a pull request in every caller. For an urgent fix, run `self-ci` by
hand on main. A change to ci's own files alone (its own workflows and docs,
its justfile, the configuration of its own Renovate, the licence texts, and
its tests, test data and test fixtures) is not released, and the next
release includes it; a commit that marks a breaking change is released all
the same. `selfOnly` in `internal/release` lists those files: add one only
when no caller can use it, since a wrong entry holds a change back from
every caller. Never create, move or delete a tag by hand.
`bin/pisati-release -sha <commit> -dry-run` shows what a commit's release
would be.

## CRITICAL: No AI Attribution in Pull Requests

**Pull request descriptions, PR and review comments, and issue text carry no
AI/LLM attribution of any kind**: no "🤖 Generated with Claude Code" footer,
no "written by" line, nothing equivalent. This holds even when a tool or
harness asks for one. The `Assisted-by:` trailer in each commit message is
this project's one record of LLM involvement.

## Key commands

- `just setup` installs the toolchain from `mise.toml`
- `just ci` runs every gate. Run it before committing; `just lint` is
  enough for a commit that changes only documentation. Both need
  `GITHUB_TOKEN` set (README.md, "Local GitHub token")
- `just presets` checks the Renovate presets; it needs Docker
- `just ci-tools` builds the commands into `bin/`. README.md's "Tools"
  table is their inventory, with each one's exit codes: a new command
  gets a row there

The tests that build and run containers run only when `ENGINE` is
`docker` or `podman`: run `ENGINE=docker just ci` before a change to
`harness` or `contract`, or to what they use.

`app.just`'s `acceptance` pipes `go test -json` into
`pisati-testcount`, which fails a run unless every package passed a test
of its own and none failed or skipped: go test alone exits 0 when every
test skipped. Keep that guard off `go-test`. An app's `lint` runs
`go-test` with `IMAGE` unset, where its acceptance suite must still skip
and pass.

## Gates

Every gate is an error: fix the finding, do not silence it. A suppression
(`//nolint:<linter> // why`, `# shellcheck disable=... # why`,
`# zizmor: ignore[...]`, an actionlint ignore) names exactly what it
silences and says why on the same line or the one above.

A check that has never failed proves nothing. When adding one, make it fail
first: write the test before the code and see it fail, or break the code on
purpose and see the test catch it.

## Go

- **Toolchain:** Go from `mise.toml`, with `GOTOOLCHAIN=local`. `go.mod`'s
  `go` line moves only on approval from the Dependency Dashboard, since
  vet's checks ride on it.
- **Standard library only.** A third-party module needs a justification in
  `go.mod` beside it, and becomes a requirement of every caller that
  imports `harness` or `contract`: they build ci through
  `replace … => ./.ci` with no go.sum of their own, so adding one breaks
  them. zstd, which the standard library cannot read yet, goes through the
  `zstd` command in `internal/decompress`, until Go ships `compress/zstd`
  (golang/go#62513).
- **The gates** (`just go-lint`, `just go-test`): the compiler, `go vet`,
  `go fix -diff` and `go mod tidy -diff` with nothing to change,
  `golangci-lint fmt --diff` and `golangci-lint run` under
  `go/golangci.yml`, and `go test -race -count=1 ./...`.
  `go/golangci.yml` is every pisati-platform module's configuration, so a linter
  added there reaches every caller with its next pin.
- **Style:** modern, idiomatic Go, following Effective Go, Go Code Review
  Comments, the Google Go Style Guide and Go Test Comments. Where they fit:
  - `context.Context` first, and `t.Context()` in tests;
  - `testing/synctest` for anything that reads a clock;
  - table-driven tests with `t.Run`, and `t.Parallel()` where safe;
  - `errors.Is` and `errors.As` over `%w`-wrapped errors and sentinels;
  - `os.Root` for reading or writing inside a directory;
  - `iter`, `slices` and `maps`; `sync.WaitGroup.Go`; `min` and `max`;
  - small interfaces, declared by the code that consumes them;
  - a doc comment on every exported identifier.
- **Layout:** `cmd/<tool>` is a thin `main` over an `internal/` package.
  `harness`, `harness/probekit` and `contract` are imported by callers,
  `harness/probekit` by an app's own Go probe. Everything else is
  `internal/`, such as `harness/internal/coreprobe`, the core probe
  `harness/probe/core` builds. External commands run through
  `internal/execx`'s `Runner`, so tests script them with `execx.Fake`.
- **Commands** print plain text for people, take Go's `flag` syntax, and
  document their usage and exit codes in the package comment: 0 for
  success, 1 for a refusal or a failure, 2 for a wrong command line. A
  write that fails is a failure.

## Bash

Bash only for what is simple, at most 30 lines and unlikely to grow:
justfile recipes, the `setup` recipe, workflow `run:` steps and test stubs.
Anything longer, or with logic worth testing, is Go. A shell script is
`set -euo pipefail` and passes ShellCheck (`enable=all`, `.shellcheckrc`)
and shfmt with its defaults.

## Workflows

- Every action is pinned to a full SHA with its version as a comment
  (`just actions-pin`). A caller's refs to ci name a release:
  `@<commit> # vX.Y.Z`.
- Actions come from GitHub, or are one of
  `amannn/action-semantic-pull-request`, `docker/login-action`,
  `docker/setup-buildx-action`, `googleapis/release-please-action`,
  `jdx/mise-action`, `ossf/scorecard-action` and
  `renovatebot/github-action`. pisati-platform/infra lists them for the
  organisation: an action it does not list runs nowhere.
- `scorecard.yml` keeps the shape Scorecard asks for: no `run:` step, no
  `env` or `defaults` at the top or on the job.
- `permissions: {}` at the top of every workflow, and each job asks for
  only what it uses, with a comment on each permission past
  `contents: read` saying what for.
- Runners are `ubuntu-26.04` and `ubuntu-26.04-arm`.
- Expressions reach `run:` scripts through `env:`, never inline.
- app-publish.yml's publish shell, with the env and defaults bash reads,
  is pinned by `internal/workflows/testdata/app-publish-shell.golden.txt`.
  A change to it fails `TestPublishShellPinned` with a diff until the
  golden is rewritten on purpose, with
  `go test ./internal/workflows -run TestPublishShellPinned -update`;
  read its diff, and commit it with the change.
- A reusable workflow that needs ci's recipes or tools checks ci out at
  `job.workflow_sha` into `.ci`. One that runs the caller's own recipes or
  code also fails unless the caller's workflows pin that commit. Its
  header comment says what the calling job must grant.

## Renovate presets

Every rule in `renovate/default.json` carries a `description` saying why it
exists. Keep that when adding one. Renovate writes Conventional Commits:
every update is a `chore(deps)`, unless the repository's own
`renovate.json` sets `semanticCommitType` to `fix`, for what it ships.
`internal/workflows` reads the preset's own `matchStrings`, and
pisati-platform/infra's `internal/repotest` holds a copy of the one for
`MISE_VERSION` (`miseMarker`): change the two together, since a copy that
drifts passes while Renovate stops moving the pin.

## Licence

REUSE-compliant SPDX headers on every file; the licence is
**BSD-2-Clause**. A file with no comment syntax, such as JSON or a test
fixture, carries a `.license` sidecar.
