// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package harness

import (
	"slices"
	"strings"
	"testing"

	"github.com/pisati-platform/ci/internal/execx"
)

// frankenphp is the app's binary in the engines' recorded words the tests
// here read.
const frankenphp = "/usr/local/bin/frankenphp"

// probeArgv is how the harness runs one core probe subcommand in
// container abc.
func probeArgv(args ...string) []string {
	return slices.Concat([]string{"docker", "exec", "abc", "/pisati/probe/core"}, args)
}

// probedContainer is container abc on a docker engine running calls,
// started with spec's probe.
func probedContainer(t *testing.T, spec ProbeSpec, calls ...execx.Call) *Container {
	t.Helper()
	return &Container{ID: "abc", engine: newEngine("docker", execx.NewFake(t, calls...)), probe: &spec}
}

func TestProbeRun(t *testing.T) {
	t.Parallel()

	okRecord := "ok\tCapEff, every capability bit clear\t0\t0\n"
	failRecord := "FAIL\tCapBnd, every capability bit clear\t0\t2000\n"
	tests := []struct {
		name     string
		res      execx.Result
		want     int
		wantText string
	}{
		{name: "all-ok", res: execx.Result{Stdout: []byte(okRecord + okRecord)}, want: 2},
		// A FAIL is the caller's to report, not an error.
		{name: "a-fail", res: execx.Result{Code: 1, Stdout: []byte(okRecord + failRecord)}, want: 2},
		{name: "fail-but-exit-0", res: execx.Result{Stdout: []byte(failRecord)}, wantText: "disagrees"},
		{name: "exit-1-but-all-ok", res: execx.Result{Code: 1, Stdout: []byte(okRecord)}, wantText: "disagrees"},
		{name: "usage", res: execx.Result{Code: 2, Stderr: []byte("unknown subcommand 'assert-caps'\n")}, wantText: "unknown subcommand"},
		{name: "no-records", res: execx.Result{Code: 1, Stderr: []byte("Error response from daemon: container abc is not running\n")}, wantText: "not running"},
		{name: "not-records", res: execx.Result{Stdout: []byte(okRecord + "Warning: something\n")}, wantText: "not a record"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p := &Probe{c: probedContainer(t, ProbeSpec{}, execx.Call{Argv: probeArgv("assert-caps"), Result: tt.res})}
			got, err := p.Run(t.Context(), "assert-caps")
			if tt.wantText != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantText) {
					t.Errorf("Run() = %+v, %v; want an error containing %q", got, err, tt.wantText)
				}
				return
			}
			if err != nil || len(got) != tt.want {
				t.Errorf("Run() = %+v, %v; want %d records", got, err, tt.want)
			}
		})
	}
}

func TestRunAppArgv(t *testing.T) {
	t.Parallel()

	ok := execx.Result{Stdout: []byte("ok\tthe page\ta\ta\n")}
	c := probedContainer(t, ProbeSpec{AppPackage: "./test/probe"},
		execx.Call{Argv: []string{"docker", "exec", "abc", "/pisati/probe/app", "assert-page", "x"}, Result: ok})
	p := &Probe{c: c, spec: *c.probe}
	if got, err := p.RunApp(t.Context(), "assert-page", "x"); err != nil || len(got) != 1 || !got[0].OK {
		t.Errorf("RunApp() = %+v, %v; want one ok record", got, err)
	}
}

// TestProbeWithoutAppProbe asks a probe for an app subcommand when its
// container was started with none: an error that says what to set, and
// nothing run.
func TestProbeWithoutAppProbe(t *testing.T) {
	t.Parallel()

	p := &Probe{c: probedContainer(t, ProbeSpec{})}
	if _, err := p.RunApp(t.Context(), "assert-page"); err == nil || !strings.Contains(err.Error(), "AppPackage") {
		t.Errorf("RunApp() with no app probe = %v; want an error naming AppPackage", err)
	}
}

func TestAttachProbeRefusesUnmounted(t *testing.T) {
	t.Parallel()

	c := &Container{ID: "abc", engine: newEngine("docker", execx.NewFake(t))}
	if p, err := AttachProbe(t.Context(), c); err == nil || !strings.Contains(err.Error(), "RunSpec.Probe") {
		t.Errorf("AttachProbe() = %v, %v; want an error saying to set RunSpec.Probe", p, err)
	}
}

// TestStartMountsTheProbe starts a container that asks for the probe:
// the probe volume for its image's architecture goes on read-only at
// /pisati/probe, after the spec's own mounts, and the container keeps
// the probe it asked for, for AttachProbe.
func TestStartMountsTheProbe(t *testing.T) {
	t.Parallel()

	run := []string{
		"docker", "run", "-d", "--label", ownLabel, "--label", ownRun, "--name", "ctr", "--cap-drop", "ALL",
		"-v", "data:/data", "-v", "probe-vol:/pisati/probe:ro", "img",
	}
	e := newEngine("docker", execx.NewFake(t,
		execx.Call{Argv: run, Result: execx.Result{Stdout: []byte("abc\n")}},
		execx.Call{Argv: []string{"docker", "rm", "-f", "-v", "ctr"}},
	))
	probed(e, "", "probe-vol")
	spec := &RunSpec{
		Image: "img", Name: "ctr", Confine: Confinement{CapDropAll: true},
		Mounts: []Mount{{Source: "data", Target: "/data", Volume: true}},
		Probe:  &ProbeSpec{},
	}
	c, err := e.Start(t.Context(), t, spec)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if c.probe == nil {
		t.Error("Start() kept no probe on the container")
	}
	if len(spec.Mounts) != 1 {
		t.Errorf("Start() changed the caller's spec: Mounts = %+v", spec.Mounts)
	}
}
