# SPDX-License-Identifier: BSD-2-Clause
# SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

set shell := ["mise", "exec", "--", "bash", "-euo", "pipefail", "-c"]
set allow-duplicate-variables

# ci is its own checkout. This definition overrides common.just's ".ci"
ci_dir := "."

import 'just/common.just'

# Tool versions live in mise.toml

default:
    @just --list

# Install the pinned toolchain
setup:
    #!/usr/bin/env bash
    # Not through the mise exec shell: this is what installs what it runs
    set -euo pipefail
    mise install

# Dependencies only because common.just is always here. A repository
# importing it from .ci calls these from a recipe's body instead.

# Every lint gate
lint: actions-check workflow-audit actionlint shell-lint go-lint reuse-lint containerfile-lint

# hadolint over every Containerfile here: the contract suite's fixture and
# mutants, which its tests build
containerfile-lint:
    git ls-files -z '*Containerfile' | xargs -0 -r hadolint

test: go-test

# Check the Renovate presets and ci's own config with Renovate's own validator, and that every matchManagers value names a manager
presets:
    #!/usr/bin/env bash
    set -euo pipefail
    # The image renovate.yml runs: Renovate moves both in one pull request
    image=ghcr.io/renovatebot/renovate:45.59.1@sha256:37c3d096c292b6ceae286c3de2b1403cbf759baf3e1e4915ed83fba87286405a
    validate=(docker run --rm --network none -v "$PWD:/w:ro" -w /w)
    "${validate[@]}" "${image}" renovate-config-validator --strict --no-global renovate/default.json renovate.json
    check=("${validate[@]}" --entrypoint node "${image}" renovate/check-managers.js)
    "${check[@]}" renovate/default.json renovate.json
    # The check must also fail, naming the value, on each fixture that misspells one
    for fixture in bad-manager:github-action bad-custom-manager:custom.regx; do
        file=renovate/test/fixtures/${fixture%%:*}.json
        if out=$("${check[@]}" "${file}" 2>&1) || [[ "${out}" != *"names no manager: ${fixture#*:}"* ]]; then
            printf 'presets: check-managers.js did not reject %s:\n%s\n' "${file}" "${out}" >&2
            exit 1
        fi
    done

# Every gate. Run before committing
ci: lint presets test
