// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package harness

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ProbeMount is where the probe volume is mounted, read-only, in every
// container started with a [RunSpec.Probe]: CoreProbePath is the core
// probe, and AppProbePath the app's own Go probe, when it has one.
const (
	ProbeMount    = "/pisati/probe"
	CoreProbePath = ProbeMount + "/core"
	AppProbePath  = ProbeMount + "/app"
)

// ProbeSpec asks for the probe in a container: the core probe always,
// and the app's own subcommands, when it has any.
type ProbeSpec struct {
	// AppPackage is a Go main package of the module under test, as go build
	// takes it from the module's root, such as "./test/probe": the app's
	// own probe, built and mounted beside the core one. Empty for none.
	AppPackage string
}

// Probe is the probe in one container.
type Probe struct {
	c    *Container
	spec ProbeSpec
}

// AttachProbe returns the probe in c, which must have been started with
// a [RunSpec.Probe]: the core probe, and any app probe, are on its
// read-only mount already, and stay there across a restart.
func AttachProbe(_ context.Context, c *Container) (*Probe, error) {
	if c.probe == nil {
		return nil, fmt.Errorf("container %s was started without the probe: set RunSpec.Probe to mount it", c)
	}
	return &Probe{c: c, spec: *c.probe}, nil
}

// Output runs one core probe subcommand and returns what it printed, for
// the subcommands that print what they read rather than records.
func (p *Probe) Output(ctx context.Context, sub string, args ...string) (Result, error) {
	return p.c.Exec(ctx, nil, slices.Concat([]string{CoreProbePath, sub}, args)...)
}

// Run runs one core probe subcommand and returns its records. A FAIL
// among them is no error: [Checks.Records] reports it. The error is for
// a subcommand that could not be run, printed something other than
// records, printed none, or exited with a status its records do not bear
// out.
func (p *Probe) Run(ctx context.Context, sub string, args ...string) ([]Record, error) {
	return p.records(ctx, sub, p.Output, args)
}

// errNoAppProbe means a probe was asked for app subcommands its container
// was not started with.
var errNoAppProbe = errors.New("no such app probe")

// OutputApp runs one subcommand of the app's Go probe and returns what it
// printed. It is an error unless the container's probe has an AppPackage.
func (p *Probe) OutputApp(ctx context.Context, sub string, args ...string) (Result, error) {
	if p.spec.AppPackage == "" {
		return Result{}, fmt.Errorf("container %s: %w: its probe has no Go app probe, so set ProbeSpec.AppPackage", p.c, errNoAppProbe)
	}
	return p.c.Exec(ctx, nil, slices.Concat([]string{AppProbePath, sub}, args)...)
}

// RunApp runs one subcommand of the app's Go probe and returns its
// records, as [Probe.Run] does.
func (p *Probe) RunApp(ctx context.Context, sub string, args ...string) ([]Record, error) {
	return p.records(ctx, sub, p.OutputApp, args)
}

// records runs sub through output and reads its records.
func (p *Probe) records(ctx context.Context, sub string, output func(context.Context, string, ...string) (Result, error), args []string) ([]Record, error) {
	res, err := output(ctx, sub, args...)
	if err != nil {
		return nil, err
	}
	what := fmt.Sprintf("probe %s in container %s", sub, p.c)
	records, err := parseRecords(res.Stdout)
	switch {
	case err != nil:
		return nil, fmt.Errorf("%s: %w; stderr: %s", what, err, bytes.TrimSpace(res.Stderr))
	case res.Code != 0 && res.Code != 1:
		return nil, fmt.Errorf("%s: exit status %d: %s", what, res.Code, combined(res))
	case len(records) == 0:
		return nil, fmt.Errorf("%s printed no records, exit status %d: %s", what, res.Code, combined(res))
	}
	if failed := slices.ContainsFunc(records, func(r Record) bool { return !r.OK }); failed != (res.Code == 1) {
		return nil, fmt.Errorf("%s exited %d, which disagrees with its records:\n%s", what, res.Code, res.Stdout)
	}
	return records, nil
}

// Record is one assertion the probe made.
type Record struct {
	OK                    bool
	What, Expected, Found string
}

// parseRecords reads the probe's records, one per line: ok or FAIL, what,
// expected and found, separated by tabs.
func parseRecords(out []byte) ([]Record, error) {
	var records []Record
	n := 0
	for line := range strings.Lines(string(out)) {
		n++
		line = strings.TrimSuffix(line, "\n")
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 || (f[0] != "ok" && f[0] != "FAIL") {
			return nil, fmt.Errorf("line %d is not a record: %q", n, line)
		}
		records = append(records, Record{OK: f[0] == "ok", What: f[1], Expected: f[2], Found: f[3]})
	}
	return records, nil
}

// combined returns a command's stdout then its stderr, trimmed, for an
// error.
func combined(res Result) string {
	return strings.TrimSpace(string(res.Stdout) + string(res.Stderr))
}
