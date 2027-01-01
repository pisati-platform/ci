// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package contract

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pisati-platform/ci/harness"
	"github.com/pisati-platform/ci/internal/testfixture"
)

// fixture is the Go fixture's image, which TestMain builds before any test
// runs: empty with ENGINE unset.
var fixture string

// TestMain builds the fixture the tests check before any of them runs, and
// removes it and the probe volumes they made once all are done. ci's own
// suites never sweep: each test removes what it made, and a CI runner
// starts empty. With ENGINE unset it builds nothing, and with no test that
// ran a container it removes no volume.
func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	if os.Getenv("ENGINE") != "" {
		e, err := harness.EngineFromEnv()
		if err != nil {
			fmt.Fprintln(os.Stderr, "contract:", err)
			return 1
		}
		image, remove, err := testfixture.Build(e.Build, filepath.Join("testdata", "minimal-go", "Containerfile"))
		defer remove()
		if err != nil {
			fmt.Fprintln(os.Stderr, "contract: building the fixture:", err)
			return 1
		}
		fixture = image
	}
	code := m.Run()
	if err := removeProbeVolumes(); err != nil {
		fmt.Fprintln(os.Stderr, "contract:", err)
		code = max(code, 1)
	}
	return code
}

func removeProbeVolumes() error {
	e, err := harness.EngineFromEnv()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return e.RemoveProbeVolumes(ctx)
}
