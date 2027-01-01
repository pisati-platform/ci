// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

// Package testfixture builds the one image ci's own tests run real
// containers of: the Go fixture, contract/testdata/minimal-go, which the
// harness's integration tests and the contract suite's share. Build makes
// it once for a whole test binary, before its tests run, so that a dozen
// tests starting together do not each build it.
package testfixture

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
)

// buildTimeout bounds Build: a test binary's own -test.timeout starts only
// inside m.Run, after it.
const buildTimeout = 10 * time.Minute

// Build builds containerfile with build, an engine's Build method, for a
// suite's TestMain to call before m.Run. It returns the image and what
// removes it, for TestMain to call once m.Run has returned, which is never
// nil.
func Build(build func(context.Context, testing.TB, string, map[string]string) (string, error), containerfile string) (image string, remove func(), err error) {
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()
	tb := &mainTB{}
	image, err = build(ctx, tb, containerfile, nil)
	return image, tb.run, err
}

// mainTB is as much of a testing.TB as a build needs in a TestMain, which
// has none: its cleanups run when run is called, and report on stderr.
type mainTB struct {
	testing.TB
	fns []func()
}

// Helper implements testing.TB.
func (*mainTB) Helper() {}

// Cleanup implements testing.TB.
func (tb *mainTB) Cleanup(f func()) { tb.fns = append(tb.fns, f) }

// Errorf implements testing.TB.
func (*mainTB) Errorf(format string, args ...any) { fmt.Fprintf(os.Stderr, format+"\n", args...) }

// run runs the cleanups, last first.
func (tb *mainTB) run() {
	for _, f := range slices.Backward(tb.fns) {
		f()
	}
}
