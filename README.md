<!-- SPDX-License-Identifier: BSD-2-Clause -->
<!-- SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee> -->

# ci

The reusable workflows, Go tools, acceptance harness, lint configuration
and Renovate presets that every pisati-platform repository shares. A
repository calls ci's workflows at one release, and checks ci out at that
release's commit into a git-ignored `.ci/`. Its local `just` recipes and
its CI then run the same code, and a ci change reaches it only through a
pull request that moves the pin. The [Renovate presets](#renovate-presets)
are the exception: Renovate reads them from ci's main.

- [Using ci from a repository](#using-ci-from-a-repository)
- [Releases](#releases)
- [Workflows](#workflows)
- [Renovate presets](#renovate-presets)
- [Verified inputs](#verified-inputs)
- [Attestations](#attestations)
- [Tools](#tools)
- [Shared configuration](#shared-configuration)
- [Pinned build tools](#pinned-build-tools)
- [Accepted gaps](#accepted-gaps)
- [Working on ci](#working-on-ci)

## Using ci from a repository

### One pin

Every `uses:` line that names ci names the same [release](#releases) of
it: the release's full commit SHA, with its tag as the comment.

```yaml
jobs:
  lint:
    uses: pisati-platform/ci/.github/workflows/lint.yml@<commit> # vX.Y.Z
```

Renovate moves every such line together, commit and comment, in one pull
request. `lint.yml`, `app-check.yml` and `app-publish.yml`, which run the
repository's own recipes and code, check ci out at their own commit into
`.ci` and run `pisati-pin -expect <that commit>`, so a repository whose
workflows name more than one commit, or one other than the commit running,
fails its CI. `pisati-pin` reads ci's name in any case, as GitHub does,
so `Pisati-Platform/CI/...@<other>` counts as a second pin, and it reads a `uses:`
in YAML's flow style, `{uses: ...}`, as well.

### `just setup`

The repository's `setup` recipe checks ci out at the pinned commit, by
object rather than by tarball, and then installs the toolchain. These are
the recipes, as each repository carries them:

```just
# Fetch pisati-platform/ci at the commit the workflows pin, then install the toolchain
setup: ci-checkout
    #!/usr/bin/env bash
    # Not through the mise exec shell: this is what installs what it runs
    set -euo pipefail
    mise install

# Fetch pisati-platform/ci at the commit the workflows pin, into .ci, and nothing else
ci-checkout:
    #!/usr/bin/env bash
    # Not through the mise exec shell, which would first install what is missing
    set -euo pipefail
    # The one commit the workflows call pisati-platform/ci at, spelt in any case
    uses="^[[:space:]]*(-[[:space:]]+)?uses:[[:space:]]*[\"']?pisati-platform/ci/[^@[:space:]\"']+@[^[:space:]\"'#]+"
    sha=$(grep -hoiE "${uses}" .github/workflows/*.y*ml | sed 's/.*@//' | sort -u | paste -sd ' ' - || true)
    if [[ ! "${sha}" =~ ^[0-9a-f]{40}$ ]]; then
        echo "ci-checkout: the workflows must call pisati-platform/ci at one full commit SHA, not at: ${sha:-none}" >&2
        exit 1
    elif [[ "$(git -C .ci rev-parse HEAD 2>/dev/null || true)" == "${sha}" ]]; then
        echo "ci-checkout: .ci is already at ${sha}"
        exit 0
    fi
    changed=$([[ ! -e .ci/.git ]] || git -C .ci status --porcelain)
    if [[ -n "${changed}" ]]; then
        printf 'ci-checkout: moving .ci to %s would carry its own changes across, or stop on them; save or discard them first:\n%s\n' "${sha}" "${changed}" >&2
        exit 1
    fi
    git init -q .ci
    git -C .ci fetch -q --depth 1 https://github.com/pisati-platform/ci "${sha}"
    git -C .ci checkout -q FETCH_HEAD && rm -rf .ci/bin
```

`ci-checkout` refuses workflows that call ci at more than one ref, or at
anything but a full commit, and names every ref it found. It reads ci's
name in any case, as GitHub does, so `Pisati-Platform/CI/...@<other>` beside
`pisati-platform/ci/...@<commit>` is two refs. It reads block-style `uses:` lines
only, the form Renovate writes; `ci-fresh` and CI's pin check read flow
style as well. It does nothing to `.ci` when `.ci` is already at the
pinned commit, which is how it finds a checkout that one of ci's
workflows made, so that CI runs the workflow's own commit of the recipes.
It refuses to move a `.ci` that holds changes of its own, edited or
untracked files, and names each: a checkout would carry them across to
the new commit, or stop halfway on one. The tools `ci-tools` builds into
`.ci/bin` are not changes, since ci's own `.gitignore` leaves them out,
and for that reason a checkout leaves them in place too. So once `.ci`
has moved, `ci-checkout` deletes `.ci/bin`, and each shared recipe that
runs a tool builds it again, from the new commit.

`setup` runs `ci-checkout`, then `mise install`. A repository that needs
more, such as `pnpm install`, adds it after `mise install`.
`ci-checkout` on its own fetches `.ci` and installs nothing.

`.ci/` goes in `.gitignore`, and in `.dockerignore` in a repository that
builds an image.

### The justfile

A repository imports ci's recipes from `.ci` and sets the shell they need:
bash, with the tools from the repository's own `mise.toml`.

```just
set shell := ["mise", "exec", "--", "bash", "-euo", "pipefail", "-c"]

import? '.ci/just/common.just'
# App repositories only, after defining ENGINE, IMAGE, ARCHIVE and PUBLISHED
import? '.ci/just/app.just'

# Every lint gate
lint:
    {{ just_executable() }} ci-fresh actions-check workflow-audit actionlint shell-lint go-lint go-test reuse-lint app-lint
```

That is an app's `lint`. A repository runs `go-lint` and `go-test` only
when it has Go code, and `app-lint` only when it builds an image; one with
neither runs the rest, as in
[A repository that builds no image](#a-repository-that-builds-no-image).
Every repository that checks ci out at `.ci` runs `ci-fresh` first in its
`lint`. ci's own `lint` does not: ci is its own checkout, with no pin to
check.

The imports are optional and the shared recipes are run from a recipe's
body, never named as dependencies (`lint: actions-check`). just resolves
dependencies when it reads the justfile, so until `setup` has fetched
`.ci`, a dependency on a shared recipe would stop every recipe running,
`setup` included.

`ci-fresh` fails when `.ci` does not hold the commit the workflows pin. A
`git pull` that moves the pin leaves `.ci` where it was until `just setup`
moves it, and every shared recipe would go on running the old commit's
recipes, tools and configuration. It runs `pisati-pin -expect` with the
commit `.ci` holds, so a failure names both commits, and builds
`.ci/bin/pisati-pin` first when it is missing. It says that `just setup`
moves `.ci` only when the workflows pin one commit, since `ci-checkout`
refuses workflows that pin several or none. In CI it passes, since each
workflow checks `.ci` out at the commit it checks the pin against. Inside
ci, its own checkout, it checks nothing.

`common.just` holds what every repository runs:

| Recipe | What it does |
|---|---|
| `ci-tools` | Builds ci's tools into `.ci/bin/` |
| `ci-fresh` | Fails unless `.ci` holds the commit the workflows pin |
| `actions-check` | pinact: every action pinned to a full SHA whose version comment is right |
| `actions-pin`, `actions-update` | pinact: pin tag references, or move every action to its latest release |
| `workflow-audit` | zizmor, auditor persona, over `.github/workflows` |
| `actionlint` | actionlint, with its ShellCheck pass over `run:` scripts |
| `shell-lint` | ShellCheck, under ci's `.shellcheckrc`, and shfmt over every tracked `*.sh`; fails first if the repository has a `.shellcheckrc` of its own at its root |
| `go-lint` | `ci-checkout-copy`, then the compiler, `go vet`, `go fix -diff`, `go mod tidy -diff`, `golangci-lint fmt --diff` and `golangci-lint run`, in [each module](#a-test-module) |
| `ci-checkout-copy` | Fails unless the repository's `cmd/pisati-ci-checkout/main.go`, where it has one, is byte for byte `.ci/cmd/pisati-ci-checkout/main.go` |
| `go-test` | `go test -race -count=1 ./...`, in [each module](#a-test-module) |
| `reuse-lint` | `reuse lint` |

App repositories, the ones that build an image, also import `app.just`,
and define what it acts on:

```just
ENGINE := env_var_or_default("ENGINE", "docker")
IMAGE := "localhost/pisati:dev"
ARCHIVE := env_var_or_default("ARCHIVE", "/tmp/pisati-image.tar")
PUBLISHED := env_var_or_default("PUBLISHED", "ghcr.io/pisati-platform/pisati:latest")
```

`ENGINE`, `ARCHIVE` and `PUBLISHED` take a value from the environment, so
`ENGINE=podman just test` works. `IMAGE` here is a plain value, which the
environment cannot change. To run the acceptance suite against another
image, set it on just's command line:

```sh
just IMAGE=ghcr.io/pisati-platform/pisati:latest acceptance
```

`IMAGE=... just acceptance` would quietly test the local image.

| Recipe | What it does |
|---|---|
| `build` | `ENGINE build -t IMAGE -f Containerfile .`, with `--format docker` under Podman, whose default, OCI, drops the HEALTHCHECK |
| `acceptance` | `go test -json ./test/acceptance/...`, or `go -C test test -json ./acceptance/...` where there is a [test module](#a-test-module), against `IMAGE` under `ENGINE`, through `pisati-testcount` |
| `test` | `build`, then `acceptance` |
| `archive` | Writes `IMAGE` to `ARCHIVE` as an OCI archive |
| `scan` | `pisati-scan` over `ARCHIVE`, against `PUBLISHED`, with the Containerfile, for Docker's VEX document of the final stage's base, and `-vex openvex.json` when the app has one ([VEX](#vex)) |
| `app-lint` | hadolint, and BuildKit's own `docker build --check`, over the Containerfile; then `pisati-generated-check`, which fails on a value a Renovate post-upgrade command should have written and did not |

`go test` exits 0 when every test skipped, and prints only `ok`, so an
acceptance suite that never ran reads in a log as one that passed.
`acceptance` therefore pipes go test's events into
[`pisati-testcount`](#tools), which prints each test's output, as
`go test -v` would, then a count:

```
pisati-testcount: 109 passed, 0 skipped, 0 failed in 1 package(s)
```

It fails the recipe unless every package built and passed with at least
one test of its own passing, and no test failed or skipped, and names on
stderr each test and package that broke the rule. A package that passes
having run no test, such as one whose `TestMain` returns before `m.Run`
when `IMAGE` is unset, fails it too.

The tool sees only what go test printed, so a go test killed between
packages leaves a stream that passes. The recipe therefore sets `pipefail`
itself, whatever the caller's shell sets, and go test's own exit status
still fails it. It runs `ci-tools` first, every time, so the tool is the
one the pinned ci builds, never one an older checkout left in `.ci/bin`;
go's build cache makes that cheap. `go-test` stays a plain `go test`, so an
acceptance suite that skips when `IMAGE` is unset still passes in a `lint`
that runs it.

The tools these recipes call come from the repository's `mise.toml`:
pinact, zizmor, actionlint, ShellCheck, shfmt, Go, golangci-lint, reuse and
just, and for an app hadolint, trivy, grype and cosign as well. `ci/mise.toml` holds the
versions ci itself is tested with.

### A test module

Code that imports ci, such as an app's acceptance suite, can be a module of
its own, `test/go.mod`, with `replace github.com/pisati-platform/ci => ../.ci`. A
root module that imports nothing from ci then needs nothing from `.ci`, so
it builds, and Renovate updates it, where there is no checkout of ci.

Where `test/go.mod` exists, `go-lint` runs its gates and `go-test` its
tests in `test/` as well as at the root, and `acceptance` runs
`./acceptance/...` from `test/`. An acceptance suite there skips when
`IMAGE` is unset, as any does.

The recipes add no gate that keeps the two modules' requirements in step: a
repository that needs one runs it in its own `lint`.

### A repository that builds no image

A repository that builds no image calls `lint.yml` for its lint, and
`stall.yml` and `renovate.yml`. This is the least it carries.

Its `mise.toml` lists, at the versions in `ci/mise.toml`:

- Go, as `"core:go"`, with `GOTOOLCHAIN = "local"` under `[env]`. It needs
  Go even with no Go code of its own: `lint.yml`'s pin check builds ci's
  tools with the repository's Go, and so does `ci-fresh` locally.
  `GOTOOLCHAIN=local` keeps that the pinned Go, rather than one that ci's
  `go.mod` would have Go download.
- just, pinact, zizmor, actionlint and reuse, which `lint` runs.
- ShellCheck and shfmt. `shell-lint` does nothing while the repository
  tracks no `*.sh`, and checks any added later; ShellCheck also gives
  actionlint its pass over `run:` scripts.

Its `.gitignore` holds `.ci/`. Its justfile is the shell, the import of
`common.just`, `setup` and `ci-checkout` as above, and:

```just
# Every lint gate
lint:
    {{ just_executable() }} ci-fresh actions-check workflow-audit actionlint shell-lint reuse-lint

# Every gate. Run before committing
ci: lint
```

Never `go-lint` or `go-test` without Go code: both fail in a repository
that has no Go package. A gate of the repository's own, such as a config
validator, is a recipe and a job of its own beside these, and `required`
needs that job too.

`lint` must leave the repository as it found it: `lint.yml` fails when a
gate changed a file or left a new one that git does not ignore.

Its CI workflow calls `lint.yml`, and its `required` job needs the call:

```yaml
jobs:
  lint:
    name: lint
    uses: pisati-platform/ci/.github/workflows/lint.yml@<commit> # vX.Y.Z
    permissions:
      contents: read

  required:
    name: required
    needs: [lint]
    if: always()
    # ... fails unless every needed job succeeded
```

Its stall workflow, on a daily schedule, leaves out `slots`, since the
repository publishes nothing. Its calling job still grants everything
`stall.yml`'s job asks for: a called job that asks for more than its
caller grants fails, even for a check the caller leaves out.

```yaml
jobs:
  stall:
    name: stall
    uses: pisati-platform/ci/.github/workflows/stall.yml@<commit> # vX.Y.Z
    with:
      checks: '["open","stuck","renovate","lookups","flaky"]'
    permissions:
      contents: read
      pull-requests: read
      actions: read
      checks: read
      statuses: read
      packages: read
      issues: read
```

`renovate.yml` is called as [below](#renovateyml).

### Local GitHub token

The shared recipes in `common.just` that call GitHub, pinact's
`actions-check`, `actions-pin` and `actions-update` and zizmor's
`workflow-audit`, read `GITHUB_TOKEN`, and take only a fine-grained
personal access token (`github_pat_`) or the job token CI passes
(`ghs_`). Without a token, or with any other kind, gh's own (`gho_`) or a
classic one (`ghp_`) among them, they refuse with one line that names the
kind, never the token. An app built through `app.just` needs no token at
all.

The recipes can tell a token's kind, not what it may reach, so that is
yours to choose: a fine-grained personal access token with Repository
access set to Public repositories, and no permissions beyond the default
metadata read. It reads only what anyone can read anonymously, so a leak
costs at most your API rate limit, and an expiry of up to a year is
reasonable. GitHub allows up to 366 days or none, emails before the token
expires, and its "Regenerate token" keeps the token's settings.

Keep it in a password manager or the OS keychain, and pass it per command:

```sh
GITHUB_TOKEN="$(<your password manager's get command>)" just lint
```

Do not export it from a shell profile or a `mise.toml`'s `[env]`: gh
prefers `GITHUB_TOKEN` over its own stored login (`gh help environment`),
so your own gh commands would start using the read-only token.

CI passes the job's own token.

### Go

A repository with Go code reaches ci's packages, the `harness` and the
`contract` suite, through the checkout in `.ci`, so the workflows' pin is
still the only one:

```
require github.com/pisati-platform/ci v0.0.0-00010101000000-000000000000

replace github.com/pisati-platform/ci => ./.ci
```

The shared Renovate preset tells Renovate's gomod manager to leave
`github.com/pisati-platform/ci` alone.

The probe the contract's checks run inside a container is a static Go
binary, `harness/probe/core`, so it needs nothing in the image: no
shell, no tool of any kind. A container started with `RunSpec.Probe`
set has it mounted read-only at `/pisati/probe`, and `AttachProbe`
returns the `Probe` that runs it. The harness builds it once per test
process, from the `github.com/pisati-platform/ci` module the caller's `go.mod`
replaces with `./.ci`, for the image's architecture, so it is always the
pinned commit's and nothing is fetched. It puts it in an image holding
nothing else, fills a named volume from that image, by the engine's copy
of an image's files into an empty volume on first mount, and mounts the
volume. The volume lives with the engine, so the probe works the same on
CI, Docker Desktop, podman machine or a remote engine.

An app adds subcommands of its own beside the core ones with a Go probe of
its own, named as `AppPackage` on the `ProbeSpec` that asks for the probe:
a main package of the app's own module, such as `./test/probe`, built and
mounted beside the core probe at `/pisati/probe/app`. `harness/probekit`
writes its records and sends its requests, so no app reimplements the
format. `Probe.RunApp` runs it.

The probe volume carries the harness's label and outlives the test that
made it, since every later test of the process mounts it. A suite's
`TestMain` removes it with `Engine.RemoveProbeVolumes` once `m.Run` has
returned, or else the next run's `Engine.Sweep` does.

A contract check that fails says what it found, and the harness prints
the log of the container under the contract, in the test's log, which on
CI is the job's log. A suite whose container may print a secret, such as
a password the suite gave it or one the app made, sets
`contract.Config.Redact`: a function every message passes through before
the test's log has it, what the harness prints for the contract, the
container's log among it, included. Nil leaves every message as it is.
The container's log is printed once, when the test ends failed, and each
check that needed the container says only why it did not come up.

Over UDP, `listeners` fails a process in the container that holds an
unconnected socket, which anyone can send to. One that holds a socket
connected to one peer passes, since that is no service: a name lookup by
glibc or Go holds one to its resolver for a moment. musl and dnspython do
not connect theirs, so an app that looks names up with them can still fail
now and then.

An app that speaks no HTTP, such as a database, sets
`contract.Config.NoHTTP` and leaves `HealthPort`, `HealthPath` and
`HealthOnly404` empty; a Config that sets any of them beside it is
refused. The contract then sends the app no HTTP request: it starts the
checks once `HealthCmd` exits 0 in the container, within the minute a
port has to answer in, and stops waiting at once if the container stops.
`HealthCmd` must pass only once the app listens on its TCP ports, since
the checks begin as soon as it does: one that asks over a Unix socket
the app opens first would make `listeners` fail now and then. It leaves
out `health-port-only` and `health-on-app-port`, which ask for an HTTP
route, and runs every other check, so the app's health is what
`health-probe` and `engine-healthy` show.

An app that needs another container beside it, such as its database, names
it in `contract.Config.Helpers`:

```go
Helpers: []contract.Helper{{
	Name:      "db",
	Image:     "dhi.io/postgres:<version>@sha256:<digest>",
	Env:       map[string]string{"POSTGRES_PASSWORD": password},
	Mounts:    func(tb testing.TB) []harness.Mount { … },
	TmpfsSize: "16m",
	Ready:     func(ctx context.Context, c *harness.Container) error { … },
}},
```

The contract starts the helpers before the app, in the order given, each
once the `Ready` of the one before it, which has a minute, has returned. A
helper runs on the app's own network, which has no route out, under the
same confinement as the app, and the app reaches it by its `Name`, at
whatever port it listens on. Every check is still of the app's container
alone: `listeners`, for one, counts none of a helper's ports. A helper
that stops before the checks end is seen within about half a second, and
fails every check from then on. Its log is printed with the app's, once,
through `Redact`. A helper with no `Name`, `Image` or `Ready`, or two of
one name, is refused.

An image that cannot run under the engine's default seccomp filter, such
as one whose browser starts a namespace sandbox with no capability, ships
a profile of its own and sets `contract.Config.SeccompProfile` to its
path, relative to the test's package unless absolute. Before anything
runs, the contract checks the profile with `contract.CheckSeccompProfile`:
it must be Docker's default profile with rules added that only allow
syscalls in `contract.AllowedSeccompAdditions`, `clone`, `clone3`,
`unshare`, `setns` and `chroot`. Every field and every rule of the
default stays as it is; whitespace and the order of an object's fields
do not count. A profile it refuses fails every check, naming each
difference. The containers the checks run are run with
`--security-opt seccomp=<path>`, and `host-config` accepts that one
seccomp option, as Docker records it, the profile's JSON, or as Podman
does, its path, and no other seccomp or AppArmor option. With the field
empty, every check is as before. Under some engines `clone3` may still
fail with `ENOSYS` even when the profile allows it, because the
default's rule that returns that error stays beside the added allow;
glibc then falls back to `clone`.

The default the profile is checked against is
`contract/seccomp/docker-default.json`, Docker's `seccomp/default.json`
from moby/profiles, byte for byte, at the tag and commit
`contract.DockerDefaultSeccompTag` and `contract.DockerDefaultSeccompCommit`
pin. The file is fetched by the commit. `contract.DockerDefaultSeccompSHA256`
holds the copy's sha256, and a test fails when the copy is not that sum's,
so the copy is never edited by hand. An image builds its profile from
that file in `.ci`, so the two match at every pin. Renovate moves the tag
and commit together and runs [`pisati-seccomp-default`](#tools) in the
same pull request, which rewrites the copy from the new commit and the
sum beside the pin.

The contract's `no-file-capability-xattr` check, `Engine.FileCapabilities`,
reads each layer of the image as the engine saves it: a gzip layer in Go,
and a zstd layer, as every layer of a Docker Hardened Image is, through
the `zstd` command, since Go's standard library has no zstd reader yet.
So a host that runs such an image's suite under Docker needs `zstd` on its
`PATH`, and without it the check fails naming the layer and the command.
GitHub's Ubuntu runners carry it; a Mac gets it with `brew install zstd`.
Podman saves every layer uncompressed, and an image with no zstd layer
never runs it.

The harness labels every container, image, network and volume it makes
`pisati.harness=<module>`, the path of the main module of the test
binary running it. A repository's acceptance suite is a test of its own
module, so `Engine.Sweep` in one repository's suite removes what a dead
run of that suite left behind, and nothing another repository's suite
on the same host made. A second label, `pisati.harness.run`, names the
run that made it, as `<host>/<pid>/<value>`, and `Engine.Sweep` leaves
alone what a run of the same suite whose process on this host is still
there made: two runs of one suite on one engine, each sweeping as it
starts, no longer remove each other's containers. What carries no run
label, as what an older pin made, still goes; what a run on another host
made goes once a sweep on that host finds its process gone.
Two sweeps of one engine take turns, through a `flock` of
`pisati-harness-<engine>-sweep-<uid>.lock` in the directory the store's
lock below is in, so the two never set out to remove the same thing.
Only runs that share that directory take turns: two with different ones,
as two with different `TMPDIR`s, can sweep at once, and then one may fail
to remove what the other is removing already, though neither removes
what a run still going made.

`Engine.Network` makes a network for one test, labelled as above, and
removes it when the test ends. `Engine.MakeNetwork` takes a
`NetworkSpec` with the same fields and one more: `IPv6` gives the
network an IPv6 subnet beside its IPv4 one, with `--ipv6` and a second
`--subnet`, so each container on it has an address of each family.
`Inspect` returns the IPv6 address as `IPv6`. With `IPv6` set, `Subnet`
must be an IPv4 subnet and `IPv6Subnet` an IPv6 one, and an
`IPv6Subnet` without `IPv6` is refused, since Docker 29 drops it and
says nothing. An empty `IPv6Subnet` leaves the engine to choose a
random /64 inside `fd00::/8`, as Docker 29 and Podman 5.7 both do. A
fixed one should be inside `fd00::/8` too, and must be one no other
test asks for: the engine refuses a subnet already in use.
`MakeNetwork` reads back that the engine turned IPv6 on and gave the
network a subnet of each family, including any it was asked for. A
Docker with no IPv6 subnet left is waited for, as one with no IPv4
subnet left is. Podman never runs out of IPv6 subnets: its "failed to
get random ipv6 subnet" means every /64 it drew lay in a subnet the
host uses, which no test ending will change, so it fails at once. The
labels, the sweep and `Internal`
work as they do for `Network`. Rootless Podman 5.7, with netavark and
pasta, needs nothing more: two containers on such a network, internal
or not, reach each other at both addresses. The host's kernel needs
IPv6 turned on (`net.ipv6.conf.all.disable_ipv6=0`).

On Podman, the harness never removes an image while a build is running.
`podman image rm -f` also removes each parent image it leaves dangling
and, being forced, every container still using one, Buildah's build
containers among them, so a build that took a step from the removed
image's cache would lose its container and fail. `Engine.Build` holds
the image store shared, as other builds may, and the removal of an image,
by a `Build`'s cleanup or by `Engine.Sweep`, holds it alone. Across the
test binaries running at once, such as two packages', the hold is a
`flock` of `pisati-harness-podman-store-<uid>.lock`, which every process
of the user's shares, as rootless Podman keeps one store for each user.
It is in `$XDG_RUNTIME_DIR` when that is set, the user's own directory,
and otherwise in the temporary directory. Docker is never held: its
builder keeps what a build uses out of `image rm`'s reach.

`Engine.BuildOutput` builds as `Build` does, with the same labels, tag,
cleanup and hold on the store, but shows each step's output, Docker's as
plain text, and returns all the engine printed, stdout and stderr as
one, in the order it printed them, beside the tag. A build that fails
returns its output beside the error, so a suite that checks a recipe
refuses what it should can read why, under the same hold, rather than
run the engine and lock the store itself. A step taken from the
builder's cache prints nothing of its own. `Engine.ImageLabels` returns
the labels an image carries, as its configuration holds them, on either
engine.

`Container.Exec` runs an exec again when the engine, not the command,
failed it, which it tells by exit status alone: 125 to 128, or Podman's
255 with stderr opening `Error: OCI runtime error:`. It makes three
attempts in all, a second apart, and feeds each the same stdin, so
the probe's subcommands, the contract's health exec and a suite's own
execs ride out an engine that refuses an exec into a
container still starting. A command that itself exits 125 to 128 is
taken for the engine's, and so run again, so a command run through
`Exec` should not exit that way. Any other exit status is the command's
own, and is never retried. A third failure in the engine is an error
naming that attempt, except for 126 and 127, a command the runtime could
not execute or find, which stay a `Result`, as a check that an image has
no `/bin/sh` needs.

`Container.Restart` restarts a container in place, as `<engine> restart`
does, and returns once the engine reports it running again. The
container keeps its ID and what its volumes hold, and the probe volume
stays mounted. `/tmp` comes back a new, empty tmpfs on both engines. A
host port the engine picked moves on Docker and stays on Podman, so read
`Inspect` again for it.

`Container.EngineHealthy` waits for the engine's own verdict, reached on
the engine's own schedule, as a user's engine would reach it, and never
runs a check itself. Docker runs the image's `HEALTHCHECK`. Podman runs
the `--health-cmd` that a `RunSpec`'s `HealthCmd` gives it, from a
transient systemd timer, which needs a systemd user session, such as the
one `app-check.yml`'s Podman legs set up: without one, Podman fails to
start the container, or runs no check, and the wait ends in an error
saying none has run. It waits for the start period it is given, the
image's own, from when the container started or last restarted, then
for three of the intervals the engine runs the check at, or 30 s each
when the engine reports none. Docker counts a failed check only once the
start period is past; Podman, which is not told the start period, counts
each from its first check, one interval in. Either way, a check that
keeps failing has failed as often as the engine retries by default by
the end of the wait, and the engine calls the container unhealthy.
`EngineHealthy` returns that as soon as the engine reports it, as it does
a container that stopped. A last failure that lands just as the wait
ends, as Podman's third does with a start period of 0, can end it as
still starting instead, which fails too.

The harness also carries the helpers an app's suite needs to serve its
image and check what it answers, so no suite carries its own copy:

- `Engine.Serve` starts a container from a `ServeSpec` and waits until
  it serves. The caller sets the `RunSpec`'s image, confinement,
  environment, mounts, network and health command; `Serve` publishes
  `AppPort`, and `HealthPort` unless it is 0, each on `127.0.0.1` at a
  host port the engine picks, and reads it back from `Inspect`, so no
  two suites on one host collide. Rootless Podman binds the port it
  picked a moment later, so a container starting beside it can take the
  port first; a start that fails only for that is tried again, up to
  three times in all, and logged. A spec with no network gets one of
  its own. `Serve` then asks for `ReadyPath`, `/` by default, from the
  host until any status comes back, for up to `ServeWithin`, a minute,
  and attaches the probe: the core probe always, and the app's own
  beside it, as `ServeSpec.Probe` asks. A
  container that stops first, or never answers, is an error carrying
  its log. `Engine.StartServing` starts one without waiting.
- `Serving` is the container, its `Probe`, and `Base` and `HealthBase`,
  where its ports are from the host. `Serving.Wait` waits for a path of
  its own, as `Serve` does. `Serving.Restart` restarts the container in
  place, reads its ports again, waits, and attaches the probe again.
- `Serving.Get` and `Serving.Do` send a request from the host to `Base`
  exactly as it is written, as `curl --path-as-is` sends it, with each
  header name in the case it was given, and return a `Response`.
  `Serving.Health` returns a copy whose requests, `StatusIs`'s among
  them, go to the health port, wherever the `Serving` it was taken from
  has it when each is sent, so the copy follows a restart. It never
  sends to the app port instead: with the health port unpublished, its
  every request is an error saying so.
- Each assertion is a named check, through `Checks`: `StatusIs` and
  `Answers` for an exact status, `Contains` and `Lacks` for text,
  `LogContains` and `LogLacks` for a container's log (`LogContains`
  reads it again for up to 5 s, since the engine logs a line a moment
  after it is written), `IsFile` for a path present or absent, which the
  core probe looks up, following any link, and which fails when the
  probe cannot tell, `RunRecords` and `RunAppRecords` for the records of a
  core or an app subcommand, and `Refuses` for a container that must exit
  with exactly the status given within `ServeWithin`, and say why in its
  log.
- `WithLog` adds a container's log to an error, `Pause` waits, or stops
  when the context ends, `Poll` calls a check at once and then at an
  interval until it passes, its budget runs out or the context ends, and
  `NotYet` marks the failures that `Poll` should try again after. `Clip`
  quotes a text for a check's detail, cut short past 600 bytes.

### ci's tools in `.ci/bin`

`just ci-tools` builds every command under `cmd/` into `.ci/bin/`. A
repository runs them from its own root, as `.ci/bin/<tool>`, so the paths
they are given are its own. Go builds them as ci's own module: it maps no
`./.ci/...` path into the calling repository's module, so `go run
./.ci/cmd/<tool>` does not work. In CI, `lint.yml`, `app-check.yml` and
`app-publish.yml` build them in their pin check, before any step that
needs one. `stall.yml` builds them with ci's own Go and checks no pin,
since it reads nothing of the calling repository's but GitHub's API and
the registry. `renovate.yml`, on a scheduled run, runs
`pisati-renovate-retry` the same way, with `go -C .ci run`.

## Releases

ci is released by [release-please](https://github.com/googleapis/release-please),
at most once a day, when something a caller notices has changed since the
last release.

- **The release pull request.** On every merge, `self-release.yml` brings
  one pull request up to date, named `chore(main): release X.Y.Z`. It
  changes `CHANGELOG.md` and `.release-please-manifest.json`, which holds
  the version. Its text is the notes of the next release.
- **The release.** Once a day `self-release-queue.yml` puts that pull
  request in the merge queue, if its checks are green. When it has merged,
  `self-release.yml` tags the commit and publishes a GitHub Release, which
  cannot be changed once it is published.

No merge makes a release by itself, since a release opens a pull request in
every repository that calls ci. For an urgent fix, start the daily job by
hand:

```sh
gh workflow run self-release-queue.yml --repo pisati-platform/ci --ref main
```

Its log says in one line what it did, or what it waits for. Never make,
move or delete a tag by hand.

The title of each pull request decides the next version, since it becomes
the first line of the commit on main:

- `fix`, `perf` and `revert` raise the last number: v1.4.1 follows v1.4.0.
- `feat` raises the second: v1.5.0 follows v1.4.1.
- A `!` before the colon, as in `feat(lint)!: …`, marks a change that
  breaks callers and raises the first: v2.0.0 follows v1.5.0. A
  `BREAKING CHANGE: <what breaks>` line at the end of the commit's body
  says what breaks, and the notes show it.
  [What breaks a caller](#what-breaks-a-caller) says which changes those
  are.
- `docs`, `test`, `refactor`, `build`, `ci` and `chore` make no release.
  The next release has them, but its notes do not list them. So a change
  that a caller notices must not have one of these types.

A repository pins ci at a release, the release's commit with its tag as the
comment, and zizmor and pinact check that pair as they do any other
action's:

```yaml
uses: pisati-platform/ci/.github/workflows/lint.yml@<commit> # vX.Y.Z
```

Renovate moves every ci ref in a repository together, commit and comment,
in one pull request. A minor or a patch release goes into that repository's
merge queue once its checks pass, and the queue merges it; a major one waits for
approval on the Dependency Dashboard.

Both workflows act as the organisation's `pisati-platform-renovate` GitHub
App, whose key is in ci's `renovate` environment, which only main can deploy
to, so they run from main alone. They call
[`release-please.yml`](#release-pleaseyml) and
[`release-queue.yml`](#release-queueyml), which every repository here
releases with.

### What breaks a caller

A ci change reaches a caller through the pull request that moves its pin,
where a minor or a patch release enters the caller's merge queue once its
checks pass, and the queue merges it. A change breaks callers when one that has changed
nothing would stop working with it, or fail those checks. Each of these
does, and its pull request's title has a `!` before the colon, which makes
the next release major:

- **Reusable workflows:** an input, output or secret changed or taken
  away, or a new one required; a permission added to what the calling job
  must grant; or more asked of the calling repository: a recipe the
  workflow runs (`setup`, `lint`, `acceptance`, `scan`), a variable it
  evaluates (`IMAGE`), a tool it installs by name from the caller's
  `mise.toml`, a file it reads, or the `required` check that `stall.yml`
  waits for.
- **Tools:** a flag or exit code a caller relies on: a flag taken away or
  changed, or another exit code for a command line a caller runs.
  Refusing a command line that no caller runs, such as an empty
  `pisati-pin -expect`, breaks no one.
- **Recipes:** a recipe in `common.just` or `app.just` renamed or taken
  away, or one that needs more of the caller than before: a tool its
  `mise.toml` lacks, or a variable an app must define beyond the `ENGINE`,
  `IMAGE`, `ARCHIVE` and `PUBLISHED` that `app.just` needs today.
- **Names:** a recipe or variable added to `common.just` or `app.just`
  under a name a caller's justfile already uses. just refuses a recipe or
  a variable defined twice unless the justfile sets
  `allow-duplicate-recipes` or `allow-duplicate-variables`. So a caller
  defines none of the recipes in the tables above, nor `common.just`'s
  private `_github-token`, and none of the variables `ci_dir`, `LAYOUT`,
  `REPORT`, `SARIF` and `BASELINE`. In turn, neither file ever defines
  what callers define themselves: the recipes `default`, `setup`,
  `ci-checkout`, `lint` and `ci`, and an app's `ENGINE`, `IMAGE`,
  `ARCHIVE` and `PUBLISHED`. Any other new name is checked against every
  caller's justfile first.
- **Go:** the exported API of `harness`, `harness/probekit` and
  `contract`, the packages callers import through `.ci`, or what they do
  wherever an unchanged caller would see it: a new contract check that an
  image which passed before now fails, say, or a harness default a
  caller's suite relies on.
- **The probe:** more asked of an image, or of the engine, than the
  probe asks today. The core probe is a static Go binary on a read-only
  volume, so it asks nothing of the image, and of the engine only that it
  copies an image's files into an empty named volume on first mount, as
  Docker and Podman both do.
- **Shared configuration:** `go/golangci.yml`, `.shellcheckrc`,
  `.github/actionlint.yaml` or `.github/pinact.yaml` changed so that a
  caller's unchanged code or workflows fail.

When unsure whether a change breaks callers, mark it: a major release only
waits for approval on each caller's Dependency Dashboard.

## Workflows

The caller grants each called job its permissions. A called job gets no
more than its caller grants, so each workflow below lists what the calling
job must grant, and each sets `permissions: {}` at its top.

### `lint.yml`

The lint job for repositories that build no image. It checks ci out at its
own commit, checks the pin, then runs the caller's `just setup` and
`just lint`, and fails if `just lint` changed a file or left a new one,
since a gate only reads and one that mends what it finds would pass. What
git ignores does not count. What the calling repository carries for it is in
[A repository that builds no image](#a-repository-that-builds-no-image).

| Input | Type | Default | What |
|---|---|---|---|
| `dhi-username` | string | `''` | The Docker Hardened Images (`dhi.io`) username that `DHI_TOKEN` belongs to. When set, the job logs in to `dhi.io` with it before `just setup`, for a lint that reads a base image, as `docker build --check` does |

| Secret | Required | What |
|---|---|---|
| `DHI_TOKEN` | no | The access token for `dhi-username` on `dhi.io`, which answers nothing without a login |

Both are optional, and go together. A
caller passes them as `app-check.yml`'s are passed, below. A pull request
from a fork gets no secrets, so it cannot lint a Containerfile that builds
from `dhi.io`.

The calling job grants `contents: read`.

### `app-check.yml`

Lint, build, test and scan for an app repository, on every event its build
workflow runs on:

- `lint` repeats `lint.yml`'s steps. Its pin check's skip names
  pisati-platform/ci, which never calls `app-check.yml`, so an app's pin is
  always checked. Before `just setup`, it verifies the images of each
  Containerfile `verify-containerfiles` lists, as `build` verifies the
  root one's. Like `build`'s layers, its Go cache (Go's build cache,
  golangci-lint's cache and the module cache) is restored by a pull
  request and the merge queue and saved only by the daily slot and a
  manual run on main, which restore nothing, so a pull request's lint
  need not compile the whole module from scratch. The key names the runner, the
  Go release and the `go.sum` files. No check is weaker for it: the
  recipes run `go test -count=1`, so no test result comes from the
  cache, and Go and golangci-lint miss on any changed input.
- `build` verifies every image the Containerfile builds from
  ([below](#verified-inputs)), then builds the image for amd64 and
  arm64 with BuildKit's provenance and SBOM, as an OCI archive. A pull
  request and the merge queue restore the build cache and save nothing;
  a queue ref reads the default branch's caches. The daily slot and a
  manual run on main, the two that publish, never restore it, build on the
  builder that `docker/setup-buildx-action` has just made for the job, so
  every stage builds from scratch, and then save their layers as the
  cache the others restore. Each image is uploaded as the artifact
  `image-<arch>`. Each also carries the label
  `org.opencontainers.image.revision`, set to the commit the job checked
  out and built, which overrides a `LABEL` of that name in the
  Containerfile ([Revision label](#revision-label), below).
- `test` loads each image into Docker, with `docker load` on Docker's
  containerd image store, which the job checks Docker is on, and into
  rootless Podman, with skopeo, and runs `just acceptance` against it, on
  both architectures. Each layer stays as the build wrote it: skopeo's
  `docker-daemon:` transport refuses a zstd layer, and every layer of a
  Docker Hardened Image is one, which the harness reads through the
  `zstd` command ([Go](#go)).
- `scan` runs `just scan` over each image, and on main uploads its
  findings to code scanning: [Scan](#scan), below.

| Input | Type | Default | What |
|---|---|---|---|
| `dhi-username` | string | `''` | The Docker Hardened Images (`dhi.io`) username that `DHI_TOKEN` belongs to. When set, `lint`, `build` and `test` log in to `dhi.io` with it before they read a base image, `test` under the engine each job runs |
| `verify-containerfiles` | string | `''` | Containerfiles besides the root one, one path per line from the caller's root, whose images `lint` verifies with `pisati-verify-images` ([Verified inputs](#verified-inputs)) before `just lint` runs, as `build` verifies the root one's. A caller lists each Containerfile whose images its lint runs |
| `full-history` | boolean | `false` | Check the caller out with its whole git history in `lint`, for a lint that scans every commit, such as a secret scan. Off, the checkout holds the one commit |

| Secret | Required | What |
|---|---|---|
| `DHI_TOKEN` | no | The access token for `dhi-username` on `dhi.io`, which answers nothing without a login. `build`, and `lint` for `verify-containerfiles`, also hand both to `pisati-verify-images` |

`dhi-username` and `DHI_TOKEN` are optional, and go together. A caller
passes them as `with: dhi-username: ${{ vars.DHI_USERNAME }}` and
`secrets: DHI_TOKEN: ${{ secrets.DHI_TOKEN }}`. A pull request from a fork
gets no secrets, so it cannot lint, build or test an image that builds from
`dhi.io`.

The calling job grants `contents: read`, `packages: read` and
`security-events: write`. `lint` and `build`
install the caller's whole `mise.toml`, which declares cosign as
`"aqua:sigstore/cosign"` for `pisati-verify-images`.

`scan`, which can change code scanning alerts, installs only Go, just,
Trivy, Grype and cosign from the caller's `mise.toml`, and turns mise's
auto-install off. The caller declares each at one version: Go as
`"core:go"` (mise reads the short `go` the same way), and just, Trivy,
Grype and cosign as exactly `"aqua:casey/just"`,
`"aqua:aquasecurity/trivy"`, `"aqua:anchore/grype"` and
`"aqua:sigstore/cosign"`, the cosign `build` already needs. mise would
install a name that `mise.toml` does not declare at its latest version,
so `scan` fails unless all five are there. Grype runs only for an image
that says `ID=dhi` ([Scan](#scan)), but every caller pins it, so a base
that switches needs no change in the caller.

#### Revision label

The label `org.opencontainers.image.revision` holds the full commit SHA
of the caller's repository that the image was built from. On the daily
slot and a manual run, the two that publish, that is main's commit, the
same one `app-publish.yml` writes on the index's
`org.opencontainers.image.revision` annotation. On a pull request it is
the test merge GitHub made of the pull request into main, since that is
the tree the job checks out and builds; those images are never
published. To read it from a pulled image:

```sh
docker image inspect --format '{{ index .Config.Labels "org.opencontainers.image.revision" }}' ghcr.io/pisati-platform/<app>:latest
podman image inspect --format '{{ index .Labels "org.opencontainers.image.revision" }}' ghcr.io/pisati-platform/<app>:latest
```

A file from the repository at that commit is at
`https://raw.githubusercontent.com/pisati-platform/<repo>/<revision>/<path>`.
A local `just build` sets no such label: its tree may hold changes no
commit has.

#### Scan

`pisati-scan` fails only on a HIGH or CRITICAL finding that the published
image, `PUBLISHED`, lacks for the same architecture. A finding is already
shipped when `PUBLISHED` has the same vulnerability in the same package,
at any version, matched by any of its IDs where the scanner records
aliases (Trivy records none: its `VendorIDs` are vendor bulletins, each
fixing many vulnerabilities), or when `PUBLISHED` ships that package at
that very version, whatever the advisory. With one scanner and one
vulnerability database on both sides, the second rule decides nothing the
first does not; it matters only when the advisories' model changes
between the two images, as at DHI's cutover, below, where every ID
changes. A package new to the image, or at a new version, is still judged
by its IDs. A new advisory against something already shipped is
reported, not blocked. Whether anything is
published is the registry's to say, never a scanner's: the tool first reads
`PUBLISHED` as an anonymous client, as users pull it, and when ghcr.io
refuses, asks the GitHub API why, through gh and the job's token, which
is what `packages: read` is for. It reads `PUBLISHED` with `skopeo`, from
`PATH`, which no `mise.toml` lists: CI's runners carry it, and a local
`just scan` needs it installed on the host.

| `PUBLISHED` is | The scan |
|---|---|
| readable | Compares with what the same scanner finds in it, from the same vulnerability database. Any failure of that scan fails, whatever the scanner says about why |
| not published yet: no such package, or no such tag in a public one | Advisory, with a warning: nothing is shipped to compare with |
| private | Advisory, with a warning that it stays advisory until the package is public |
| public, but refused for any other reason | Fails: a registry failing to serve the image is not nothing published |
| unreadable, or GitHub does not answer | Fails |

Each warning is a GitHub Actions warning and a callout on the run's
summary. Only gh gets the token: Trivy, Grype and skopeo run without it.

It also refuses a report, of the build or of `PUBLISHED`, in which the
scanner recognised no operating system (Trivy's family empty, or `none`)
or saw no OS package. An image whose OS a scanner does not know still has its language
packages, which would pass the check for a scan that saw no packages, yet
the scan could then not see the OS packages, and nothing would show they
are clean.

A scanner can also be wrong without being blind. Before either scan,
the tool reads the image's architecture and its own os-release,
`/etc/os-release` or else `/usr/lib/os-release`, from the build's OCI
layout, layer by layer, and the os-release picks the scanner. Docker is
moving its Hardened Images to their own model: an image that says
`ID=dhi`, judged by Docker's own advisories rather than Debian's. Trivy
takes Debian from `/etc/debian_version`, which those images keep, so it
would read a switched image as plain Debian and scan it against the wrong
advisories, with a report that looks like any other. So an image that
says `ID=dhi` is scanned by [Grype](https://github.com/anchore/grype),
which reads that model, and any other image by Trivy. `PUBLISHED` is
scanned by the candidate's scanner, so both sides share one model and
one database: a published image from before its base switched reads as
Debian, and the version rule above carries the comparison across. For
Grype, the tool:

- writes Grype's configuration itself, into the directory `-cache` names,
  by default `pisati-scan/grype` in the user's cache directory so that a
  local scan keeps the database between runs, and names it on every
  call, so a `.grype.yaml` in the caller's repository is never read; and
  it runs Grype with no `GRYPE_` variable in its environment, since one
  would beat even that, and Grype reads an empty one as a value;
- updates the vulnerability database once, with `grype db update`, about
  200 MB, and lets neither scan update it again. Grype's own checks of
  the database's age and checksum stay on; the database carries no
  signature;
- asks the database about a package a record in DHI's own namespace is
  known to match, kept in a table in `cmd/pisati-scan` by the image's
  `ID_LIKE` and `VERSION_ID`, and refuses to scan unless the match comes
  from there, since a database without DHI's advisories would read every
  DHI image as clean. A release with no entry, or a record that is gone,
  fails, naming `grype db search --provider dhi --distro dhi-<VERSION_ID>`
  to find another;
- refuses a report not of the image's own model, naming what it found:
  a distro other than `dhi` at the image's `VERSION_ID`, an OS package
  keyed outside `dhi`, or a match from Debian's or Alpine's advisories.
  The model covers the image's own package database alone: a package a
  binary names in its own ELF package note, the one that built it, such
  as a Debian package behind a binary an app ships, is judged by the
  advisories of the distribution it names, its findings count as any
  other's, and stdout and the summary list it as
  `<path>: <purl>, from the binary's own package note`;
- refuses two reports from different databases, or without the `dhi`
  provider.

Grype reports some of DHI's findings with no severity: a new one is
listed, on stdout and the summary, and never blocks, as Trivy's
`HIGH,CRITICAL` filter leaves such findings out altogether. The SARIF
holds the HIGH and CRITICAL findings alone, whichever scanner wrote it,
and `app-check.yml` uploads it under the code scanning category
`scan-<arch>`. A report the tool refuses leaves no SARIF behind, since
`app-check.yml` uploads one from main even when the scan fails.

Grype does not check that an `ID=dhi` image's packages are DHI's own: a
Debian package installed on a DHI base is judged by DHI's advisories,
which do not cover it, and reads clean. No pisati-platform image adds OS
packages to a DHI base.

Trivy reads `.trivyignore` and `trivy.yaml` from its working directory,
which is the caller's repository, and a `TRIVY_` variable for each of its
flags from the environment, which the scan job's steps inherit from the
caller's `mise.toml` `[env]`. Any of them could hide a finding from the
verdict and from code scanning. The scan turns both files off on every
Trivy call and runs Trivy with no `TRIVY_` variable in its environment: a finding
an app argues is not reachable goes in its `openvex.json`
([VEX](#vex)), which the verdict and the summary both show.

Neither scanner sees a binary an image builds from source or copies in
whole, since no package database lists it. An image names such binaries
in a [CycloneDX](https://cyclonedx.org) SBOM it ships, and declares the
file in a label, as it declares the lockfiles of the packages that built
it:

```dockerfile
LABEL io.github.pisati-platform.scan.sboms="/usr/local/share/pisati/sbom.cdx.json"
```

- The label holds absolute paths in the image, separated by commas. Each
  names a file, not a symlink, whose name ends in `.cdx.json`, of 16 MiB
  at most.
- Each component the SBOM names has a name, a version, and a package URL
  (`purl`) or a CPE (`cpe`).
- Grype scans each SBOM, whichever scanner reads the image, as an
  `sbom:` source: it matches a component by its CPE, which Trivy does
  not, or by its package URL. A Docker Hardened Images package is named
  by its own package URL, such as
  `pkg:deb/dhi/brotli@1.1.0-1?arch=arm64&distro=dhi-13`.
- The tool refuses an SBOM unless Grype's own record of the scan names
  every component in it, so a file Grype read only in part cannot pass
  for clean.
- Its findings are judged as every finding is, against the SBOMs
  `PUBLISHED` declares, and are listed, not blocking, while `PUBLISHED`
  declares none. In code scanning each sits at the SBOM's path in the
  image.

An image that ships a payload it cannot patch, such as a signed bundle
from upstream that carries its own copies of libraries, marks the SBOM of
that payload advisory in a second label:

```dockerfile
LABEL io.github.pisati-platform.scan.sboms.advisory="/opt/bundle/sbom.cdx.json"
```

- The label names paths as the first label does, and each path must also
  be in the first label. The tool refuses an image whose second label
  names any other path, and says which.
- A new finding in an advisory SBOM is listed, on stdout, the summary and
  the SARIF, and never blocks, whether or not `PUBLISHED` declares an
  SBOM. The verdict line counts it as "in advisory SBOMs listed, not
  blocking".
- The image scan may find one of the payload's libraries in its binaries
  too. Such a finding is held the same way when an advisory SBOM has the
  same finding, by any of its IDs, in the same package at the same
  version: the payload's SBOM vouches for it. Any other finding the image
  scan makes is judged as before.
- Use it only for what the repository cannot patch. An SBOM the repository
  builds from its own sources stays unmarked, so that a new finding in it
  blocks.
- An image without the label is judged as before.

Outside GitHub Actions the tool never asks GitHub, since the token a
person gives the recipes, a fine-grained one, cannot read packages: the
API answers it HTTP 403. A local `just scan`
whose `PUBLISHED` the registry refuses is therefore advisory too, with a
warning that only CI can tell what the refusal means; one the registry
shows compares as CI does.

#### VEX

An app that argues a finding unreachable does it in an
[OpenVEX](https://openvex.dev) document named `openvex.json` at its root,
with an `openvex.json.license` sidecar for REUSE. `scan` passes it to both
of Trivy's scans when it is there, and passes no `-vex` when it is not.
Each statement names one advisory and the product, with its version, that
it was argued against, so that a bump that moves the product brings the
finding back, to be argued again. Grype, which scans an image that says
`ID=dhi`, matches a statement on its own IDs, and keys a language
package's finding by its GitHub advisory, `GHSA-…`: a statement naming
the CVE lists the GHSA under its vulnerability's `aliases` too, or Grype
applies none of it.

Trivy reads a Docker Hardened Image's Debian packages, Docker's own
builds versioned `…+dhiN`, as Debian's, and reports every vulnerability
Debian has not fixed in them. Docker states which of those its builds
are not affected by in a signed OpenVEX document per image, keyed by
package URL, so the statements hold in an app built on the image.
`scan` gives `pisati-scan` the Containerfile. When the final stage's
base is a `dhi.io/<name>` image (the last `FROM`'s image, a build
argument resolved to its default, or the base of the earlier stage that
`FROM` names), the tool fetches
`vex/<name>/dhi-<name>.vex.json` and its Sigstore bundle, `.sig`, from
the main branch of
[docker-hardened-images/advisories](https://github.com/docker-hardened-images/advisories),
anonymously, and verifies the one with the other against the
`dhi-2.pub` it embeds ([Verified inputs](#verified-inputs)):

```sh
cosign verify-blob --key dhi-2.pub --bundle dhi-<name>.vex.json.sig dhi-<name>.vex.json
```

Docker signs every image's document with the same key, so each of the
verified document's statements must also name `dhi.io/<name>`, and no
other image, among its products, as every statement of Docker's does.
Both of Trivy's scans then apply the verified document, after the app's
own. A document that cannot be fetched, that cosign does not verify, or
that is another image's, fails the scan, naming the image. A build stage's document is never
applied, though its image is `dhi.io`'s too: a build stage's packages
never ship, a document is Docker's assessment of its own image, and some
of its statements name a package with no version, so applied to the
runtime it would answer for packages Docker never assessed there. A
final stage on any other base, or on `scratch`, fetches nothing. The
document comes from main rather than a pinned commit, since the
signature is the trust, and a pin would need a person or a Renovate rule
to move it. Docker has at times changed a document on main without
signing it again, so when main's document does not verify, the tool
asks the GitHub API for the last 20 commits that changed it (through gh
and the job's token in CI, anonymously in a local run), and tries each,
newest first, the document with the bundle of the same commit. The
first pair that verifies is used, and the scan's output says so:

```text
VEX vex/static/dhi-static.vex.json: main's document does not verify; using 82d532a from 2026-12-02T12:37:00Z (8 days old)
```

When none verifies, the scan fails as above, naming the path, how many
commits it tried, how many of them lacked the document or its bundle,
and cosign's last refusal: a document is never applied unverified. A local `just scan` does the same, with cosign from
`mise.toml`.

`raw.githubusercontent.com`, which serves these files, is at times down
for longer than a fetch's three tries, 10 and 30 seconds apart. In CI,
once a file's third try has got no answer, a 429 or a 5xx, the tool asks
the GitHub API for the same file at the same ref, through gh and the
job's token, and goes straight to the API for the later ones. A 404 stays
final, and what the API gives is verified the same. When both fail, the
error names both.

### `app-publish.yml`

Publishes what `app-check.yml` built. The caller calls it from the daily
slot and the manual run on main, once its `required` job has passed, and
it fails on any other event or ref, so a merge never publishes. It decides
with `pisati-published-revision` and `pisati-publish-decision`: it
publishes when main has moved since the commit `:latest` was built from,
or when run by hand, and never replaces `:latest` with an image of an
older commit. When it publishes, it:

1. pushes each architecture as `<image>:<version>-<arch>`;
2. merges them into one index, annotated with the version, the commit, the
   commit's time and the description, and tags it
   `<image>:<version>-staging` alone, trying three times, ten seconds apart;
3. attests the index, and pushes the attestation to the registry;
4. verifies that attestation as a user would, with `gh attestation verify`
   for the calling repository, this workflow and `refs/heads/main`, against
   the index's bytes, fetched by digest and checked against it, trying three
   times, ten seconds apart;
5. only then tags the index `<image>:<version>` and `<image>:latest`, and
   `<image>:<extra>` when `extra-tag-arg` or `extra-tag-command` gives an
   extra tag, once a dry run of that `imagetools create` shows it would
   push the index attested, byte for byte;
6. checks that each of those tags, as an anonymous client pulls it, is
   that index, and fails if one is not: a private package fails here. A
   rehearsal, below, checks with the job's login instead.

The staging tag is where the index waits while it is attested and
verified. Like each architecture's tag, it sits in the package as any tag
does, but it is not for pulling, and the next publish overwrites it.
Neither `<image>:<version>` nor `<image>:latest`, nor the extra tag, ever
names an index whose attestation has not verified. When a step after the
decision fails before they move, the job says so in an error: the public
tags `:<version>` and `:latest` did not move. Re-running the failed job
then publishes, since the decision still reads the last index published,
but only within a day of the build: it downloads the images
`app-check.yml` built, whose artifacts are kept for a day. A newer image
published in the meantime keeps `:latest`, and once the artifacts are gone
the next daily slot or a manual run publishes.

Publishes queue one at a time in the calling repository's `publish`
concurrency group, so the calling job needs no group of its own.

| Input | Type | What |
|---|---|---|
| `image` | string, required | The image, without a tag, such as `ghcr.io/pisati-platform/pisati` |
| `version-arg` | string, default `''` | The Containerfile `ARG` whose value is the app's version, which tags the image: a tag that is not `latest`. Set this or `version-command`, not both: the job fails, on every run, when both or neither are set |
| `version-command` | string, default `''` | A JSON array of strings, a command and its arguments, such as `'["/pisati","version"]'`, for an app whose version only its image can tell. The job loads the amd64 image `app-check.yml` built and runs the command in it, before any push, with no network, no capabilities, a read-only root and user `65532`. Its output must be one line, which is the version, checked as `version-arg`'s value is. Set this or `version-arg`, not both |
| `extra-tag-arg` | string, default `''` | A Containerfile `ARG` whose value tags the image too, beside `<version>` and `latest`, such as the build's own version, whichever input gives the version. Read and checked as `version-arg`'s is; the job fails, before any push, when its value is the version or `latest`. Set this or `extra-tag-command`, not both: the job fails, on every run, when both are set. Empty tags nothing more |
| `extra-tag-command` | string, default `''` | A JSON array of strings, a command and its arguments, whose one line of output tags the image too, beside `<version>` and `latest`, for a value only the image can tell. Run in the image and checked as `version-command` is; the job fails, before any push, when its output is the version or `latest`. Set this or `extra-tag-arg`, not both. Empty tags nothing more |
| `description` | string, required | The index's description annotation, which GHCR shows on the package page |
| `rehearse` | boolean, default `false` | Decide against `image` as ever, then publish into a registry started inside the job instead: [Rehearsal](#rehearsal) |

The calling job grants `contents: read`, `packages: write`,
`id-token: write` and `attestations: write`.

Of the caller's `mise.toml` it installs Go alone, declared there as
`"core:go"` (mise reads the short `go` the same way), and turns mise's
auto-install off: the job can push the image and sign its attestation, so
it runs no other tool's install code. The steps' own shells get none of
the `mise.toml`'s `[env]`, the `PATH` mise makes, or mise's shims, where a
`BASH_ENV` or a `PATH` would change what the publish scripts run; only a
command run through `mise exec --` gets the `[env]`. mise itself stays on
`PATH`, and the one step that needs Go, the build of ci's tools, runs it
through `mise exec`, which needs no shim and gives Go the caller's
toolchain and its `[env]`, such as `GOTOOLCHAIN` and `GOFLAGS`, for that
command alone.

An app's build workflow puts the two together, and keeps its own triggers
and its `required` job, the one check its ruleset requires:

```yaml
jobs:
  check:
    name: check
    uses: pisati-platform/ci/.github/workflows/app-check.yml@<commit> # vX.Y.Z
    permissions:
      contents: read
      packages: read # the scan asks GitHub whether the published image is absent or private
      security-events: write # code scanning, from main

  required:
    name: required
    needs: [check]
    if: always()
    # ... fails unless every needed job succeeded

  publish:
    name: publish
    needs: [required]
    if: >-
      github.ref == 'refs/heads/main'
      && (github.event_name == 'schedule' || github.event_name == 'workflow_dispatch')
    uses: pisati-platform/ci/.github/workflows/app-publish.yml@<commit> # vX.Y.Z
    with:
      image: ghcr.io/pisati-platform/pisati
      version-arg: VERSION
      description: A fast, self-hosted blogging platform
    permissions:
      contents: read
      packages: write # push the image and its attestation
      id-token: write # Sigstore signs against the runner's OIDC identity
      attestations: write # write the attestation
```

The checks are then named `check / lint`, `check / build (amd64, ...)`
and so on.

#### Rehearsal

With `rehearse: true`, the job still runs only from the daily slot or the
manual run on main, and still decides against `image` on ghcr.io. When it
publishes, it starts the `registry` image inside the job, on
`127.0.0.1:5000`, pinned by version and digest, which
[the Renovate preset](#renovate-presets) moves. The registry asks for a throwaway login, which the job
writes and gives Docker: actions/attest pushes only to a registry whose
first answer is a 200 or a challenge for one, and one that asks no login
answers 202. The job runs every step after the decision there, under
`localhost:5000/<path of image>`: it pushes, stages, attests, verifies,
promotes and checks both tags. The attestation is real: signed for the
calling repository like any other, and pushed to that registry. The
registry takes no anonymous pulls, so the last check reads the tags with
the job's login. Nothing reaches ghcr.io, and no package is made. Each
rehearsal says so in a warning and on the run's summary:
`rehearsal: nothing was published to ghcr.io`. A rehearsal that fails
before its promotion names the rehearsal registry's tags in its error,
not the public ones, and says that re-running the failed job rehearses
again while the images' artifacts last.

Only `pisati-platform/rehearsal` rehearses: a repository made to prove this
workflow, which has no package and is deleted afterwards. In any other
repository a job with `rehearse: true` fails before it logs in anywhere or
pushes, and says in an error and on the run's summary to set `image` to the
app's own and remove `rehearse`. Without that, an app's publish could look
real and reach nobody. A job that drops `rehearse` but keeps the
rehearsal's image fails as early, and says to set image to the app's own
name.

### `renovate.yml`

Self-hosted Renovate for the calling repository alone, as the organisation's
`pisati-platform-renovate` GitHub App. Once every check on one of its pull requests
has passed, and only while `automerge` is true, Renovate adds the pull
request to main's merge queue; the queue tests it on top of main and merges
it as main's ruleset says, and [`merge-queue.yml`](#merge-queueyml) marks a
pull request red that failed there. Renovate rebases a pull request only when it
conflicts with main. Where main has no merge queue, Renovate merges the pull
request itself, with a squash.

| Input | Type | What |
|---|---|---|
| `automerge` | boolean, required | The kill switch: true only while the caller's automerge variable is `enabled` |
| `dhi-username` | string, default `''` | The Docker Hardened Images (`dhi.io`) username that `DHI_TOKEN` belongs to. When it and `DHI_TOKEN` are both set, Renovate gets a docker host rule for `dhi.io`, which answers nothing without a login |

The calling job grants nothing (`permissions: {}`): Renovate works through
the App's token. The App's client ID and private key are the caller's
`renovate` environment's `RENOVATE_APP_CLIENT_ID` variable and
`RENOVATE_APP_PRIVATE_KEY` secret, which pisati-platform/infra manages.

| Secret | Required | What |
|---|---|---|
| `RENOVATE_APP_PRIVATE_KEY` | yes | The App's private key |
| `DHI_TOKEN` | no | The access token for `dhi-username` on `dhi.io`. A repo secret, which reaches the job although it runs in the `renovate` environment |

The called job reads the caller's `renovate` environment, but an
environment secret is not handed to a called workflow on its own: the
caller must pass it explicitly, or it arrives as an empty string. A caller
passes it by name:

```yaml
jobs:
  renovate:
    uses: pisati-platform/ci/.github/workflows/renovate.yml@<commit> # vX.Y.Z
    with:
      automerge: ${{ vars.AUTOMERGE == 'enabled' }}
    secrets:
      RENOVATE_APP_PRIVATE_KEY: ${{ secrets.RENOVATE_APP_PRIVATE_KEY }}
    permissions: {}
```

A caller whose repository builds from `dhi.io` also passes
`with: dhi-username: ${{ vars.DHI_USERNAME }}` and
`secrets: DHI_TOKEN: ${{ secrets.DHI_TOKEN }}`, the same as for
`app-check.yml`. Both are optional, but go together: with one alone,
Renovate runs as with neither, with no host rule.

A repository's `postUpgradeTasks` may run the commands
`RENOVATE_ALLOWED_COMMANDS` lists in `renovate.yml`, each matched whole, and
no others. They run inside Renovate's container, which has no Docker socket,
so none of them is root on the runner. They do run as Renovate's own user,
so a command, or a dependency it runs, could read what Renovate holds: the
App's token, which lasts an hour and reaches the calling repository alone,
and the `dhi.io` login. The App's private key never enters the container.
Renovate's debug log keeps each command's output, so a command must never
print a secret.

On a scheduled run, before Renovate, `pisati-renovate-retry` rebuilds
each of Renovate's pull requests that failed, which Renovate itself leaves
as it is until its branch must change anyway. One has failed when, on its
head commit:

- a postUpgradeTask's command failed: Renovate then commits what it has,
  comments "Artifact update problem" and sets a failed
  `renovate/artifacts` status;
- a check run ended in failure, the newest of its name, whether main's
  ruleset requires it or not, since Renovate merges only once every check
  is green; or
- the `merge-queue` status, which `merge-queue.yml` sets, is a failure.

The last two wait until no check run on the commit is unfinished. The
retry ticks the pull request's rebase checkbox, for this run's Renovate to
act on, after a comment that says what failed, links the run and counts
the attempt, such as "Rebasing because the check `required` failed
(attempt N of 3).". Renovate then makes the branch anew, which would lose
a commit someone else pushed to it, so a pull request whose head commit a
person made, or amended or rebased, is left alone, and the log says so.
`stuck` still reports it once it has been red too long. One that cannot be
read fails the step, but does not stop the others.
Only Renovate's own comments count, the App's, since anyone can comment
on a public repository's pull request. It asks GitHub again, after 10 s
and then 30 s, when GitHub answers a request with a server error or not
at all. A failed retry never holds Renovate back: Renovate runs all the
same, and a step after it fails the job, naming the retry.
After 3 in 7 days, by when each comment was made, it leaves the pull
request to `stall.yml`'s `stuck`, until the oldest is 7 days old. Runs that
a push, a finished check or a dashboard edit start retry nothing, so the
attempts come one per scheduled Renovate run (every 6 hours, often later). A
pull request a person holds red on purpose is rebuilt too, within the same
limit. It runs as the App, with the token Renovate
uses, and builds from ci at the workflow's commit, fetched into `.ci`
with git and no token, since pisati-platform/ci is public: the calling job still grants nothing.

Do not use `secrets: inherit`: it hands the called workflow every secret
the caller can see, where one is all it needs.

### `stall.yml`

The daily stall check: fails, so GitHub emails someone, when updates have
stopped flowing without anything failing loudly. One job per check, run
by `pisati-stall`.

The App that runs Renovate also makes the release pull request, so `open`
and `stuck` name that one as well when it stays open or red for too long.

| Input | Type | Default | What |
|---|---|---|---|
| `checks` | string | `'["open","stuck","renovate","slots","lookups","flaky"]'` | The checks to run, as a JSON array |
| `published` | string | `''` | The image the daily slot publishes, such as `ghcr.io/pisati-platform/pisati:latest`; `slots` needs it |
| `slot-workflow` | string | `build.yml` | The workflow whose scheduled runs on main are the daily slots |
| `renovate-workflow` | string | `renovate.yml` | The workflow that runs Renovate |
| `stall-workflow` | string | `stall.yml` | The caller's workflow that calls `stall.yml` on a schedule, whose previous run starts `flaky`'s window |
| `open-days` | number | `3` | Days a Renovate pull request may stay open |
| `stuck-hours` | number | `24` | Hours one may stay red since it opened, or pending since its last push |
| `run-hours` | number | `48` | Hours Renovate may go without a successful run |
| `lost-slots` | number | `2` | Lost daily slots that make a stall |
| `content-gated` | boolean | `false` | The slot workflow publishes only when the image's content moved, so once the image is published a slot run that succeeded is never lost |
| `slot-job` | string | `''` | With `content-gated`, the job in each slot run that publishes the image, as GitHub names it in the run, whose conclusion counts rather than the whole run's |

`lookups` reads the open issues `pisati-platform-renovate` made, keeps the one
titled exactly `Dependency Dashboard`, and fails once the Dependency
Dashboard has listed the same failed lookup after each of the last 3
scheduled runs of `renovate-workflow` that succeeded: a datasource that
answered nothing, or a digest Renovate could not resolve, leaves that
dependency where it is, and only the dashboard says so. Runs a push or a
dashboard edit started do not count, since they can come minutes apart,
inside one registry's outage. It reads the dashboard's edit history to
see what each of those runs left on it, the body as it stood when the
run finished, and names each lookup and the files it is in now; a lookup
listed after fewer of them, or before there have been 3, is named with
how many when the check passes. GitHub keeps only the newest 99 edits of
an issue, so on a dashboard edited more often than that since the oldest
of the 3 runs, the check cannot see what that run left and stays quiet
until it can. It anchors on the sentence Renovate lists them under, which
its other warnings never use, and a sentence it cannot read fails the
check at once, even when the runs or the history cannot be read. With no
open dashboard it fails once Renovate has succeeded, since Renovate
remakes the dashboard on every run; before that, the `renovate` check
owns the case. If Renovate ever rewords the sentence, the check goes
quietly green.

`stuck` also fails, however young the pull request, once
`renovate.yml`'s `pisati-renovate-retry` has made its 3 retries in 7 days
and the pull request failed again, by that command's own rule: its
post-upgrade step, a check run or its run in the merge queue. It says
which, and links the run: no rebase is coming to rebuild it. Only
comments by `pisati-platform-renovate` count.

`flaky` fails when a job both failed and passed on one commit, in runs
of the same workflow that the same kind of event started. A test that
fails at random fails a pull request, someone re-runs it, and nothing
else records that it happened. Jobs are the same job when they ran on
the same commit, in the same workflow, for the same event, such as
`push` or `schedule`, under the same name up to its matrix cell, such
as `check / test` for `check / test (amd64, docker)`. Runs for different
events are never compared: a push run that passed and the daily slot
that failed on the same commit are not a flake, since the slot's own red
run already reports what changed upstream. Two daily slots of an unmoved
main are the same event, though, and are compared: a slot that fails
one day and passes the next on the same commit reads as a flake. Only a
job that failed or passed counts: a cancelled or skipped job does not,
and neither does `required`, which fails whenever a job it needs does.
A job that a re-run of the failed jobs lists again, unchanged, counts
once, in the attempt that ran it.

A failure and a pass make a flake in two ways:

- **In one attempt of a run,** a cell that failed and a cell that passed
  make a flake, unless the failing cells all share one matrix value that
  no passing cell has. The values are the comma-separated parts inside the
  parentheses, such as `amd64` and `docker`. Both podman cells failing
  while both docker cells pass, or arm64 failing while amd64 passes, is
  a fault of that engine or that architecture, not a flake. One odd cell
  still counts: `(arm64, podman)` failing while `(arm64, docker)` and
  `(amd64, podman)` pass is a flake, since each of its values passed
  somewhere.
- **Between two runs, or two attempts of one run,** the same job, or the
  same cell, failing in one and passing in the other makes a flake. A
  podman failure that passes when re-run is a flake.

Each flake is reported once, on the day it happens. The check's window
runs from when the previous run of `stall-workflow` was created, or 24
hours earlier when there is none, to when this run was created. A flake
is reported when one of its failures finished inside the window, or
when its first pass did: the moment the job first both failed and
passed. A new failure on the same commit on a later day is a new flake,
and is reported again. Each job is timed by when it finished, or by
when its attempt finished, if that is later: for the latest attempt of
its run, when the whole run finished, and for an earlier one, when the
last job of that attempt finished, whatever its conclusion. A run still
going when a stall run lists the runs is then reported by the next one,
even when it was re-run in between. A job that finished after this run
was created, in the moments before it listed the runs, is left to the
next run, so a flake whose last job finished then is reported once, by
the next one. The check reads the runs created from a day before the
window, so that a failure then still pairs with a pass inside it. A run
created earlier than that, and re-run inside the window, is not read.
The window starts at the previous stall run whether or not that run's
`flaky` job ran or succeeded, so a window it missed is not read again.

Runs of `stall-workflow` and `renovate-workflow` do not count, since
both run on an unmoved main every day, and a file that holds no
workflow fails the check. A repository with another workflow that can
fail one day and pass the next on an unchanged main, such as infra's
daily drift check, leaves `flaky` out of its own `checks`, or it sees
false reds. Jobs are read only for a run that failed, a run re-run, and
the other runs of the same commit, workflow and event. A job can fail
in a run that is then cancelled, which leaves the run cancelled rather
than failed: that failure is read only when another run of the same
commit, workflow and event is. GitHub lists at most 1,000 runs for one
search, so when 1,000 come back, the check fails rather than read part
of them.

`content-gated` is for a repository whose daily slot runs
`pisati-publish-decision -content-gated`, and so can succeed while it
leaves an older commit published, because nothing in the image moved. Set,
it runs `pisati-stall slots -content-gated`, under which a successful slot
is never lost once the image is published. One that failed, was cancelled
or ended any other way still is, as is a day with none, and with nothing
published yet every slot run publishes, so one that succeeded and left
nothing published is lost too. Unset, every check runs as it always has.

`slot-job` is for a slot workflow that publishes more than one image, one
job each. A run in which one image's build failed ends red as a whole,
though the other image's publish job succeeded; read as a whole, that run
would count as a lost slot for both. With `slot-job` naming the image's
own job as the run lists it, such as `publish (server)` for a matrix job
named `publish (${{ matrix.app }})`, only that job's conclusion counts.
GitHub decides a job's `if:` before it expands the job's matrix, so a run
in which it skipped or cancelled the matrix, its lint red say, lists the
job once, by its unexpanded name, which stands for every name it expands
to: that job did not succeed. So give a matrix publish job a `name:`
that holds its matrix expression, as that one does: a matrix job with
no `name:` is listed by its bare id when skipped that way, as `publish`
alone, which stands for no other name. A run that never started, and so
has no jobs, counts as the run ended. Only a run of a commit ahead of
the published one has its jobs read, and one whose jobs include neither
the name nor an unexpanded name standing for it fails the check, as does
`slot-job` without `content-gated`, the one slot check that reads a
conclusion.

The calling job grants `contents: read`, `pull-requests: read`,
`actions: read`, `checks: read`, `statuses: read`, `packages: read` and
`issues: read`.

### `merge-queue.yml`

Marks a pull request with a failing commit status when it fails in the
merge queue. GitHub drops such a pull request and keeps no record of it
that Renovate can read, so Renovate would queue it again unchanged. The
status, context `merge-queue` and description `Failed in the merge queue`,
links to the failed run and makes the pull request red to Renovate, which
leaves it alone until its head commit changes. A new head commit clears
the mark, as any new commit does. When main itself was broken, tick
"rebase all open PRs" on the Dependency Dashboard, which gives every open
pull request a new head.

It takes no inputs and no secrets. It reads the pull request number from
the merge group's head ref, `gh-readonly-queue/<base>/pr-<N>-<sha>`, and
sets the status on that pull request's head commit. It fails, marking
nothing, when run on any event but `merge_group` or when the ref has no
pull request number.

Copy this job into the caller's CI workflow, which has `merge_group:` among
its triggers and a `required` job. It marks only when `required` failed. A
cancelled run usually ends that way too, since `required` runs always and
fails on a cancelled job, so cancelling a merge queue run by hand marks its
pull request:

```yaml
  merge-queue:
    needs: [required]
    if: always() && github.event_name == 'merge_group' && needs.required.result == 'failure'
    uses: pisati-platform/ci/.github/workflows/merge-queue.yml@<commit> # vX.Y.Z
    permissions:
      statuses: write
      pull-requests: read
```

### `pr-title.yml`

Checks that a pull request's title is a
[Conventional Commit](https://www.conventionalcommits.org/en/v1.0.0/), such
as `fix(scan): read an empty report`, with
[action-semantic-pull-request](https://github.com/amannn/action-semantic-pull-request).
The area in brackets is optional. The type is one of `feat`, `fix`, `perf`,
`revert`, `docs`, `test`, `refactor`, `build`, `ci` and `chore`.

A merge is a squash, and the title becomes the first line of the commit on
main, so the title is what has to be right.

It takes no inputs and no secrets. Call it from a workflow of its own: a
title can be edited after every check has passed, and then only this check
has to run again. GitHub starts a workflow on an edit only when `edited` is
in the list of types, so the list below is needed as it stands. On
`merge_group` the job passes without a check, because a merge group has no
title, and a required check must still report there:

```yaml
on:
  pull_request:
    types: [opened, reopened, edited, synchronize]
  merge_group:

permissions: {}

jobs:
  pr-title:
    uses: pisati-platform/ci/.github/workflows/pr-title.yml@<commit> # vX.Y.Z
    permissions:
      pull-requests: read
```

### `release-please.yml`

Releases the calling repository with release-please, as
[Releases](#releases) describes for ci itself. It keeps the release pull
request up to date, and makes the tag and the GitHub Release when that pull
request has merged.

| Input | Type | What |
|---|---|---|
| `notes-file` | string, default `''` | A file of the calling repository whose text is added under the notes of each release. `{{version}}` in it becomes the version |

| Output | What |
|---|---|
| `tag` | The release tag that points at this run's commit, such as `v1.4.0`, or empty |
| `version` | The same without its `v`, or empty |

`tag` can be empty in a run that made a release: when two merges land close
together, the run of the second commit can release the first. So a job that
publishes runs only when `tag` is not empty, and publishes the commit of its
own run.

The repository needs `release-please-config.json` and
`.release-please-manifest.json`, which
[release-please's manual](https://github.com/googleapis/release-please/blob/main/docs/manifest-releaser.md)
describes, an entry in pisati-platform/infra with `tag_creator_app_ids`, and
the `renovate` environment that infra makes. It takes the App's key as a
secret, by name:

```yaml
on:
  push:
    branches: [main]

permissions: {}

jobs:
  release-please:
    uses: pisati-platform/ci/.github/workflows/release-please.yml@<commit> # vX.Y.Z
    secrets:
      RENOVATE_APP_PRIVATE_KEY: ${{ secrets.RENOVATE_APP_PRIVATE_KEY }}
    permissions:
      contents: read
```

### `release-queue.yml`

Once a day, puts the release pull request in the merge queue, so that the
repository is released with no person. It queues the pull request only when
its checks are green, when release-please has finished for main's newest
commit, and when nothing else is in the queue. Otherwise it says what it
waits for, and the next day's run tries again. It fails when a person must
look: two release pull requests are open, another author made one, or the
release workflow failed.

GitHub accepts no push to a pull request that is in the queue, so the notes
of a queued release pull request cannot change. If another pull request
gets into the queue just before it, the job takes it out again, and the next
day's run queues it with new notes.

| Input | Type | What |
|---|---|---|
| `automerge` | boolean, required | True only while the repository's automerge variable is `enabled` |
| `release-workflow` | string, default `release.yml` | The file name of the workflow that calls `release-please.yml` |

```yaml
on:
  schedule:
    - cron: '23 10 * * *'
  workflow_dispatch:

permissions: {}

jobs:
  queue:
    uses: pisati-platform/ci/.github/workflows/release-queue.yml@<commit> # vX.Y.Z
    with:
      automerge: ${{ vars.APP_AUTOMERGE == 'enabled' }}
    secrets:
      RENOVATE_APP_PRIVATE_KEY: ${{ secrets.RENOVATE_APP_PRIVATE_KEY }}
    permissions: {}
```

### `codeql.yml`

[CodeQL](https://codeql.github.com) over the calling repository's source,
one job for each language it names. Its findings are the repository's code
scanning alerts, and hold back no pull request, so a repository calls it
on main and once a week rather than from its CI workflow.

| Input | Type | What |
|---|---|---|
| `languages` | string, required | A JSON list from `go`, `javascript-typescript` and `actions` |

Go is read as CodeQL builds it, with the Go the repository's `mise.toml`
declares as `"core:go"`; the others are read as they are. The calling job
grants `contents: read` and `security-events: write`:

```yaml
on:
  push:
    branches: [main]
  schedule:
    - cron: '17 3 * * 1'

jobs:
  codeql:
    uses: pisati-platform/ci/.github/workflows/codeql.yml@<commit> # vX.Y.Z
    with:
      languages: '["go","actions"]'
    permissions:
      contents: read
      security-events: write
```

### OpenSSF Scorecard

[Scorecard](https://scorecard.dev) publishes a repository's result only from
a workflow of a fixed shape in that repository: no `env` or `defaults` at
the top or on the job, write permissions on the job alone, and no step but
the actions Scorecard lists. So it is not a shared workflow: each public
repository carries its own copy of ci's `scorecard.yml`, and Renovate moves
the actions in it.

## Renovate presets

`renovate/default.json` is the preset every repository here extends:

```json
{
  "extends": ["github>pisati-platform/ci//renovate/default"]
}
```

Renovate reads it from ci's main on each run, not from the release a
repository pins, so a merged change to it takes effect everywhere with the
next run. The next release lists it too, as it does any change a repository
can see. Each rule in it carries a `description` that says why it is
there.

Renovate writes its commits and titles as Conventional Commits. Every
update is a `chore(deps)`, which makes no release. A repository names what
it ships in its own `renovate.json`, in a `packageRules` entry that sets
`"semanticCommitType": "fix"`. A group with one such update in it is a
`fix(deps)` as a whole.

A repository's own `ignorePaths` replaces the preset's instead of
adding to it, so to keep one folder from updates, prefer a `packageRules`
entry with `matchFileNames` and `enabled: false`.

`just presets` checks the preset and ci's own `renovate.json` with
Renovate's own validator, in the image `renovate.yml` runs, and then that
every `matchManagers` value names a manager, which the validator does not:
a misspelt one matches nothing, and the rule never applies.

pisati-platform/infra keeps a test with a copy of the preset's pattern for
`MISE_VERSION`. Change the pattern here and change it there too.

## Verified inputs

Every image a Containerfile builds from is pinned, and every one whose
publisher signs it is verified as theirs, before `app-check.yml` builds
anything. Its lint job also verifies each Containerfile a caller lists
in `verify-containerfiles`, before the lint runs any of their images.
`pisati-verify-images` reads each image a `FROM`, a `COPY --from=` or a
`RUN --mount from=` takes, a `FROM`'s build argument resolved to its
default, and the frontend a `# syntax=` directive names, which BuildKit
runs as the build itself:

```dockerfile
ARG RUNTIME_IMAGE=dhi.io/static:<tag>@sha256:<digest>
FROM dhi.io/golang:<tag>@sha256:<digest> AS build
FROM ${RUNTIME_IMAGE}
```

Each must be `<name>:<tag>@sha256:<digest>`, written out in full, so that
Renovate can follow the tag and move the digest. A tag with no digest, a
`COPY --from=` built from a variable, or a `FROM` built from a build
argument with no default before the first `FROM`, or from one whose
default names another, fails the build. A registry host is read as the
registry serves it, so `DHI.IO:443/static` is verified as `dhi.io/static`.
Then each image in its table is verified:

| Image | Verified by |
|---|---|
| `dhi.io/*` | Its signature, by Docker's key: `cosign verify --key dhi-2.pub --experimental-oci11 dhi.io/<image>:<tag>@sha256:<digest>`. `dhi-2.pub` is the copy of Docker's key that ci commits and embeds, never fetched, and dhi.io answers nothing without a login: `DHI_USERNAME` and `DHI_TOKEN`, a Docker ID and its personal access token with "Public Repo Read-only", written for dhi.io alone to the command's temporary Docker configuration, and only when a `dhi.io` image is named |

A registry now and then fails for a moment, so a `cosign verify` that
exits other than 0, for any reason, is run again, up to 3 times in all, 5
seconds apart, with a line in the log for each failed try. An image passes only when
cosign itself exits 0.

An image in the table may stand only in a `FROM`, a `COPY --from=` or the
default of a build argument a `FROM` uses: named anywhere else, a `LABEL` or
a `RUN` among them, it is a way in no verification sees. An image of
pisati-platform's own is refused, since nothing is built from one. Any other
image passes once it is pinned: its publisher signs it against no fixed
identity, so the digest Renovate moves is what holds it.

A local `just build` verifies nothing. It builds from whatever digests
the Containerfile names. To check a Containerfile by hand, with cosign from
`mise.toml`, and, for a `dhi.io` image, `DHI_USERNAME` and `DHI_TOKEN` in
the environment:

```sh
just ci-tools && .ci/bin/pisati-verify-images
```

## Attestations

### Published images

`app-publish.yml` signs each image's attestation itself, for the app's
repository and its main branch, and moves the image's version tag and
`:latest` only once that attestation verifies. To verify an image:

```sh
gh attestation verify oci://ghcr.io/pisati-platform/<app>:latest \
    --repo pisati-platform/<app> \
    --signer-workflow pisati-platform/ci/.github/workflows/app-publish.yml \
    --source-ref refs/heads/main
```

`--repo` and `--source-ref` say the image was built from the app's main
branch, and `--signer-workflow` that ci's publish workflow signed it. It
names no `@ref`, because each app calls that workflow at whichever ci
commit it pins, and gh then accepts it at any ref.

Use gh 2.102.0 or newer. Older versions compare `--signer-workflow` with
only the start of the signer's identity, and `--source-ref` without regard
to case. When gh reports that the token was denied for a public image, it
is sending a stale registry login from Docker's configuration: run it with
`DOCKER_CONFIG` pointing at an empty directory.

## Tools

Each command is a thin `main` over an `internal/` package, prints plain
text, and documents its usage and exit codes in its package comment
(`go doc ./cmd/<tool>`). Exit code 0 is success, 1 a refusal or a
failure, and 2 a wrong command line. Four tools also exit 2 when they
could not get far enough to answer at all: `pisati-stall` when its
environment is wrong or GitHub or the registry could not say,
`pisati-renovate-retry` when its environment is not set,
`pisati-token-leak` when the archive cannot be read, holds no files, or
`GITHUB_TOKEN` is wrong, and `pisati-testcount` when stdin cannot be
read, is not go test -json's, or is empty. `pisati-token-leak` exits 2,
too, when it cannot write that the archive is clean, since its 1 means
the token was found.

| Command | What | 0 | 1 |
|---|---|---|---|
| `pisati-pin [-dir DIR] [-expect SHA]` | Prints the one commit the workflows pin ci at | One commit, and it is `SHA` when given | None, more than one, not `SHA`, or unreadable |
| `pisati-published-revision IMAGE` | Prints the commit a published image was built from | Printed, or nothing published yet | Private, or unreadable |
| `pisati-publish-decision -event E -built SHA -published SHA [-content-change TEXT] [-content-gated]` | Decides whether a run publishes | Decided, publish or skip | Refused: an event that does not publish, a `-built` or `-published` that is not a full commit SHA, a published commit not on main, a built commit that diverged, or git failed |
| `pisati-scan -layout DIR -report F -published IMAGE -baseline F -sarif F [-containerfile F] [-vex F]... [-cache DIR]` | Fails on a HIGH or CRITICAL finding the published `IMAGE`, on ghcr.io, lacks, scanning with Grype an image that says `ID=dhi` and with Trivy any other, applying Docker's verified VEX document for the Containerfile's final stage's base when it is a `dhi.io` image | Nothing new; or advisory because `IMAGE` is not published yet, with no such package or no such tag in a public one, or is private, or, outside GitHub Actions, the registry refused it | A new finding; a Containerfile unreadable or naming an image unpinned; the final stage's `dhi.io` base's VEX document not fetched, not verified at main nor at any of the last 20 commits that changed it, or not that image's; a report, of the build or of `IMAGE`, that recognised no operating system or saw no OS package; a layout that is not one linux image, or whose os-release cannot be read; for an `ID=dhi` image, Grype's database not updated, no probe for its release or the probe unanswered from DHI's namespace, a report under another model, or the two reports from different databases; `IMAGE` unreadable, or refused though public for any reason but a missing tag; GitHub not answering or refusing the token; or the scan failed |
| `pisati-token-leak ARCHIVE` | Fails when an image archive holds `GITHUB_TOKEN` | Clean | Found (2: unreadable or empty archive, no token, or the verdict not written) |
| `go test -json ... \| pisati-testcount` | Fails a go test run in which no test ran, or one skipped; prints each test's output and a count | Every package built and passed with a test of its own passing, and no test failed or skipped | A test failed or skipped; a package failed, did not build, never finished, or ran no test that passed; or a write failed (2: stdin unreadable, not go test -json's, or empty) |
| `pisati-stall open\|stuck\|renovate\|slots\|lookups\|flaky`, `pisati-stall slots [-content-gated]` | Fails when updates have stopped flowing | Nothing stalled | Stalled (2: GitHub or the registry could not say) |
| `pisati-verify-images [-containerfile FILE]` | Refuses a Containerfile that builds from an image not pinned by digest, or from a `dhi.io` image Docker did not sign | Every image pinned, and each `dhi.io` one verified | An image unpinned, or named where it may not be; an image of pisati-platform's own; a `dhi.io` image with no `DHI_USERNAME` and `DHI_TOKEN`; or a verification failed |
| `pisati-generated-check [-C DIR]` | Reads `renovate.json` in `DIR`, and refuses an `ARG NAME=` that a customManager's `autoReplaceStringTemplate` writes empty and that is still empty in a file the manager rewrites, such as `ARG APP_SHA256 is empty: the post-upgrade command "go run ./cmd/genicons" did not finish; read Renovate's artifact comment on the PR`, naming the commands of the packageRules whose `postUpgradeTasks` `fileFilters` cover the file; and a file those `fileFilters` cover whose comment lines say `Generated by` and that holds nothing else. Without a `renovate.json` there is nothing to check | Every such value filled in | A value empty, or a file or `renovate.json` unreadable, or a pattern in it not one |
| `pisati-renovate-retry` | On a scheduled run (`GITHUB_EVENT_NAME=schedule`), for each open pull request by `pisati-platform-renovate[bot]` in `GH_REPO` whose head commit failed, by Renovate's "Artifact update problem" comment made or edited at or after the commit, or the comment beside a failed `renovate/artifacts` status; or, with no check run unfinished, by a check run, the newest of its name, or its `merge-queue` status; no person having made or changed that commit; and with fewer than 3 of its own comments made in the last 7 days (hidden marker `<!-- pisati-renovate-retry -->`), counting only comments by `pisati-platform-renovate[bot]`: comments what failed and the attempt, then ticks the rebase checkbox; with `GH_TOKEN`, and `GITHUB_API_URL` if set. A server error or no answer is asked again after 10 s and 30 s. Any other event does nothing | Done, or nothing to do | GitHub failed a request 3 times, or refused one; or another bot has an open pull request from a `renovate/` branch, so the App has another name than the one looked for (2: a wrong command line, or the environment unset) |
| `pisati-seccomp-default [-C DIR] [-check]` | Writes ci's copy of Docker's default seccomp profile, `contract/seccomp/docker-default.json`, from the moby/profiles commit `contract.DockerDefaultSeccompCommit` pins, byte for byte, and its sha256 into `contract.DockerDefaultSeccompSHA256`; Renovate runs it when it moves the pin | Written, or with `-check` the copy and the sum already the pinned file's | Not fetched; the copy or the sum not written or read, or the sum not in `contract/seccomp.go` once; or with `-check` the copy or the sum not the pinned file's |
| `pisati-ci-checkout [-C DIR]` | Checks ci out into `.ci` at the one commit the workflows pin, for Renovate's postUpgradeTasks, where just is not installed. It imports nothing from ci, so it builds before `.ci` exists, and is the one command that is not a thin `main` over `internal/`: a repository that runs it keeps a byte-for-byte copy, which `ci-checkout-copy` checks | `.ci` at the pinned commit | The workflows do not pin one full commit SHA; `.ci` not a directory, not a git repository of its own, or holding changes of its own; git failed or did not finish in 5 minutes; or `.ci` not at the pinned commit after the checkout |
| `pisati-release-tag -repo OWNER/NAME -sha SHA [-want TAG]` | Prints the release tag that points at a commit of a public repository, such as `v1.4.0` or `v1.0.0-rc.1` | Printed, or nothing when the commit is no release | `TAG` is not the commit's release tag; two release tags point at it; or git could not read the tags |
| `pisati-release-queue -repo OWNER/NAME -workflow FILE -author LOGIN -automerge=BOOL [-dry-run]` | Puts the open release pull request, labelled `autorelease: pending`, in the merge queue when it is ready; with `GH_TOKEN`, a GitHub App's | One line says what was done: `enqueue: …`, `wait: …` or `nothing: …` | Two release pull requests are open; one is not by `LOGIN`; the workflow `FILE` failed for main's newest commit; or GitHub did not answer, or refused |

## Shared configuration

Each lives here once and reaches a repository through `.ci`, so it moves
with the pin:

- `go/golangci.yml`: the one golangci-lint configuration, which `go-lint`
  passes with `-c`.
- `.shellcheckrc`: the one ShellCheck configuration, which `shell-lint`
  passes with `--rcfile`. ShellCheck would read a `.shellcheckrc` at a
  repository's root instead, so `shell-lint` refuses a repository that
  has one, rather than lint under two configurations.
- `.github/actionlint.yaml`: the ubuntu-26.04 runner labels, and an
  ignore for each name GitHub documents that actionlint 1.7.12 does not
  know yet, scoped to that name.
- `.github/pinact.yaml`: pinact's, with no rule that leaves an action
  unchecked, which the actions recipes pass as both the project's and the
  global configuration, so that neither a repository's own `.pinact.yaml`
  nor a user's is read.

A tool's configuration lives here when its findings should be the same
in every repository: ShellCheck's, actionlint's, pinact's and
golangci-lint's, each passed explicitly, so that a repository's own copy
is never read. It stays with the repository when the tools really differ
between them.

## Pinned build tools

Four tools the workflows run are not actions, so nothing pins them by
default. Each is fixed, and Renovate moves it, the first three through
[the preset's](#renovate-presets) managers, which read these exact shapes:

- BuildKit: `driver-opts: image=moby/buildkit:vX.Y.Z@sha256:<digest>` on
  every `docker/setup-buildx-action` step, not the `buildx-stable-1` tag.
- The SBOM scanner: `--attest 'type=sbom,generator=docker/buildkit-syft-scanner:X.Y.Z@sha256:<digest>'`
  in `app-check.yml`, not the scanner buildx picks.
- mise: `MISE_VERSION` in each workflow's `env:`, under a
  `# renovate: datasource=github-releases depName=jdx/mise` line, and
  `version: ${{ env.MISE_VERSION }}` on every `jdx/mise-action` step.
- Renovate: `renovate-image: ghcr.io/renovatebot/renovate:X.Y.Z@sha256:<digest>`
  in `renovate.yml`. The input is `renovate-image` and not
  `renovate-version`, because the github-actions manager reads a digest
  from the first and takes the whole of the second, digest included, as the
  version. The action ignores `renovate-version` once the image has a tag.
  The `presets` recipe names the same image, and a manager in ci's own
  `renovate.json` moves that copy in the same pull request.

`go test ./internal/workflows` fails when any of them floats.

## Accepted gaps

What these gates do not catch, each known and accepted:

- **The presets have no pin.** A merged change to `renovate/default.json`
  reaches every repository with its next Renovate run, with no pull request
  there.
- **A Renovate command could read Renovate's own token.** The commands run
  as Renovate's user, in its container. The token lasts an hour and reaches
  one repository.
- **Only `dhi.io` images have their signature checked.** Any other image is
  held by its digest alone, and a local `just build` checks nothing.
- **A Debian package added to a Docker Hardened Image scans clean.** Grype
  judges it by DHI's advisories, which do not cover it.
- **The scan blocks nothing until the image is published and public.** It
  lists what it finds, with a warning.
- **CodeQL's and Scorecard's findings block no pull request.** They are
  code scanning alerts for a person to read.
- **`lookups` goes quietly green if Renovate rewords its dashboard.** It
  looks for the sentence Renovate lists failed lookups under.
- **A pull request from a fork cannot pass `app-check.yml`** where the
  Containerfile builds from `dhi.io`: a fork's run gets no login for it. A
  maintainer opens the commits again from a branch in the repository.
- **The publish rehearsal is tied to one repository name,**
  `pisati-platform/rehearsal`, which has to be made again to rehearse.
- **`pisati-token-leak` and `pisati-ci-checkout` are not called by any
  workflow here.** Their tests run here; a repository that wants them calls
  them itself.

## Working on ci

`just setup` installs the toolchain from `mise.toml`. `just ci` runs every
gate: the lint recipes above, hadolint over the test fixtures'
Containerfiles, `presets` and the tests. `presets` runs Renovate's image
with Docker. `just ci` needs `GITHUB_TOKEN` set (see
[Local GitHub token](#local-github-token)). The tests that build and run
containers run only when `ENGINE` is `docker` or `podman`, so
`ENGINE=docker just ci` runs them all. `self-ci.yml` runs them on amd64 and
arm64 under Docker and Podman, and calls `lint.yml` from the commit under
test. `self-codeql.yml` and `scorecard.yml` run on main and weekly.

The contract suite runs against the Go fixture in
`contract/testdata/minimal-go`, a static server on the distroless
project's static-debian13 with no shell, and a probe of its own,
`contract/internal/minimalgoprobe`. The mutants under
`contract/testdata/mutants` each break one thing in it, and exactly the
records for that one thing must fail. Other mutants are configurations: an
extra listener the configuration names, and the same one unnamed; and with
the fixture serving its health route on the app port alone
(`MINIMAL_ONE_PORT`), the route that fixture does not serve, and a health
port opened anyway. Renovate's dockerfile manager moves the digests every
one of those Containerfiles pins. The contract package's documentation says
exactly what each check asserts.

The shell `app-publish.yml`'s publish job runs, from its gate and its
decision on, is pinned word for word in
`internal/workflows/testdata/app-publish-shell.golden.txt`, so a change to
it fails the tests with a diff until the file is rewritten on purpose:

```sh
go test ./internal/workflows -run TestPublishShellPinned -update
```

The open release pull request shows what the next release would be.

## Licence

BSD-2-Clause.

This repository began as a copy of divbast/ci at commit c5f1045 (v9.54.0).
