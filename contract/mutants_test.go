// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package contract

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pisati-platform/ci/harness"
)

// needsContainer is every check that runs in the container under the
// contract, rather than reading the image or running a container of its
// own.
var needsContainer = map[string]bool{
	checkRuntimeUser: true, checkCaps: true, checkNoNewPrivs: true, checkSeccomp: true, checkReadOnly: true,
	checkNoVolume: true, checkWritableMounts: true, checkPID1: true, checkNoShell: true, checkNoPackageManager: true,
	checkListeners: true, checkNoEgress: true, checkHealthProbe: true, checkEngineHealthy: true, checkHealthPortOnly: true,
	checkHealthOnAppPort: true, checkHostConfig: true, checkRootOwned: true,
}

// failure is a record a mutant must make FAIL: the check that makes it,
// its name, and words its finding must hold, so a check failing for some
// other reason does not count.
type failure struct {
	check, record string
	found         []string
}

// mutant is one way of breaking the contract.
type mutant struct {
	name string
	// dir is the directory under testdata/mutants its image is built from,
	// FROM the fixture, which it takes as the build argument FIXTURE.
	// Empty runs the fixture itself.
	dir string
	// loosen holds raw run flags for the container under the contract.
	loosen []string
	// engine, when set, is the one engine the mutant can be made on.
	engine string
	// config changes the fixture's Config, when set.
	config func(*Config)
	// fails is every record that must FAIL. Every other record, of these
	// checks or any other, must be ok.
	fails []failure
	// unstartable is a mutant whose server cannot start under the
	// contract at all, so every check that needs the container fails
	// with it, for that one reason, asserting nothing.
	unstartable bool
}

// TestContractMutants breaks the contract one way at a time, and exactly
// the records that way breaks must fail: a mutant that fails other checks
// as well proves nothing about any one of them. TestContractMinimalGo has
// the mutants that change which ports the fixture listens on.
func TestContractMutants(t *testing.T) {
	t.Parallel()
	e := integration(t)
	profile, _ := namespaceProfile(t)
	// env runs the fixture with one of the switches its main.go documents
	env := func(key, value string) func(*Config) {
		return func(c *Config) { c.Env = map[string]string{key: value} }
	}

	for _, m := range []mutant{
		{
			name: "root-user", dir: "root-user",
			fails: []failure{{checkDefaultUser, "the image runs as uid/gid 65532 by default", []string{"0:0"}}},
		},
		{
			name: "shell", dir: "shell",
			fails: []failure{{checkNoShell, "/bin/sh is absent from the image", []string{"present"}}},
		},
		{
			// A shell 65532 cannot look up is not proven absent. The
			// directory hides bash and dash alike, which are not there, and
			// every package manager's name in it too.
			name: "shell-unsearchable", dir: "shell-unsearchable",
			fails: []failure{
				{checkNoShell, "/bin/sh is absent from the image", []string{"Permission denied"}},
				{checkNoShell, "/bin/bash is absent from the image", []string{"Permission denied"}},
				{checkNoShell, "/bin/dash is absent from the image", []string{"Permission denied"}},
				{checkNoPackageManager, "no package manager is in the image", []string{"/usr/bin/dpkg", "/usr/bin/apt"}},
			},
		},
		{
			// The kernel refuses to exec a binary carrying a file capability
			// under --cap-drop ALL, so neither the check's own run nor the
			// server starts. The check must fail on that refusal, in the
			// runtime's own words, and not on a pull or a bad flag. The scan
			// of the layers finds the capability without running anything.
			name: "filecap", dir: "filecap",
			fails: []failure{
				{checkFileCapability, fileCapabilityRecord("/usr/local/bin/minimal"), []string{"operation not permitted", "/usr/local/bin/minimal"}},
				{checkNoFileCapabilityXattr, xattrRecord, []string{"/usr/local/bin/minimal"}},
			},
			unstartable: true,
		},
		{
			name: "server-owned", dir: "server-owned",
			fails: []failure{{
				checkRootOwned, "/usr/local/bin/minimal is root's, and no other user can write it",
				[]string{"uid 65532, gid 65532"},
			}},
		},
		{
			name: "healthcheck", dir: "healthcheck",
			fails: []failure{{checkHealthcheckConfig, healthcheckRecordWhat, []string{"interval 31s"}}},
		},
		{
			// Something a package manager would be found as
			name: "dpkg", dir: "dpkg",
			fails: []failure{{checkNoPackageManager, "no package manager is in the image", []string{"/usr/bin/dpkg"}}},
		},
		{
			// Not an image: a flag that loosens the run. The kernel says so
			// inside, and the engine outside.
			name: "seccomp-unconfined", loosen: []string{"--security-opt", "seccomp=unconfined"},
			fails: []failure{
				{checkSeccomp, "PID 1 is confined by a seccomp filter (Seccomp in /proc/1/status)", []string{"0"}},
				{
					checkHostConfig,
					"no security option turns off seccomp, AppArmor or SELinux confinement (HostConfig.SecurityOpt)",
					[]string{"seccomp=unconfined"},
				},
			},
		},
		{
			// The later option wins, on both engines
			name: "new-privs", loosen: []string{"--security-opt", "no-new-privileges=false"},
			fails: []failure{
				{checkNoNewPrivs, "PID 1 has no_new_privs set (NoNewPrivs in /proc/1/status)", []string{"0"}},
				{checkHostConfig, "the engine sets no-new-privileges (HostConfig.SecurityOpt)", nil},
			},
		},
		{
			// A second tmpfs, one 65532 can write, which can execute what
			// is written there. Without its mode it would be the image's
			// /run, root's and 0755, which 65532 cannot write at all.
			name: "exec-run", loosen: []string{"--tmpfs", "/run:exec,mode=1777"},
			fails: []failure{
				{checkWritableMounts, "/run is mounted noexec, nosuid and nodev", []string{"nosuid nodev"}},
				{checkNoVolume, mountsRecordWhat, []string{"tmpfs /run"}},
			},
		},
		{
			// Podman's own tmpfs mounts beside the read-only root, which it
			// does not report: only /var/tmp is one 65532 can write, since
			// /run is root's, 0755.
			name: "podman-tmpfs", engine: "podman", loosen: []string{"--read-only-tmpfs=true"},
			fails: []failure{{checkWritableMounts, "/var/tmp is mounted noexec, nosuid and nodev", []string{"nosuid nodev"}}},
		},
		{
			// Not an image: the fixture run under a declared profile,
			// Docker's default with the namespace syscalls allowed, which
			// every record must hold under, on both engines.
			name:   "seccomp-profile",
			config: func(c *Config) { c.SeccompProfile = profile },
		},
		{
			// Not an image: the declared profile, then a flag that turns
			// seccomp off. The later option wins, and the engine shows
			// both, or the last.
			name: "seccomp-profile-unconfined", loosen: []string{"--security-opt", "seccomp=unconfined"},
			config: func(c *Config) { c.SeccompProfile = profile },
			fails: []failure{
				{checkSeccomp, "PID 1 is confined by a seccomp filter (Seccomp in /proc/1/status)", []string{"0"}},
				{
					checkHostConfig,
					"no security option turns off seccomp, AppArmor or SELinux confinement (HostConfig.SecurityOpt)",
					[]string{"seccomp=unconfined"},
				},
			},
		},
		{
			// Docker and Podman both mount an anonymous volume where the
			// image declares one, writable, whatever the run asked for, and
			// with no noexec.
			name: "volume", dir: "volume",
			fails: []failure{
				{checkNoVolume, volumeRecord, []string{"/data"}},
				{checkNoVolume, mountsRecordWhat, []string{"volume /data"}},
				{checkWritableMounts, "/data is mounted noexec, nosuid and nodev", nil},
			},
		},
		{
			// Not an image: a second tmpfs, writable, that the contract
			// does not grant
			name: "tmpfs", loosen: []string{"--tmpfs", "/run"},
			fails: []failure{{checkNoVolume, mountsRecordWhat, []string{"tmpfs /run"}}},
		},
		{
			// A capability the kernel lets run, which file-capability's
			// exec cannot see
			name: "filecap-permitted", dir: "filecap-permitted",
			fails: []failure{{checkNoFileCapabilityXattr, xattrRecord, []string{"/usr/local/bin/minimal"}}},
		},
		{
			// Not an image: the server run in group root, which only what
			// PID 1 holds once it is up can show. The image still names
			// 65532:65532.
			name: "runtime-user", loosen: []string{"--user", "65532:0"},
			fails: []failure{{checkRuntimeUser, runtimeGIDRecord, []string{"0 0 0 0"}}},
		},
		{
			// The health port serves the page at /, which HealthOnly404 lists
			name: "health-port", config: env("MINIMAL_HEALTH_PAGE", "1"),
			fails: []failure{{checkHealthPortOnly, "GET :8081/", []string{"200"}}},
		},
		{
			// A probe that passes and says so, on every check
			name: "health-probe-prints", config: env("MINIMAL_HEALTH", "prints"),
			fails: []failure{{checkHealthProbe, "health prints nothing", []string{"all is well"}}},
		},
		{
			// A probe that always fails. The engine runs it on its own
			// schedule and, once it has failed as often as the engine
			// retries, counted on Docker past the start period and on
			// Podman from its first check, calls the container unhealthy:
			// on Docker some two minutes after it started, within the
			// start period and three intervals.
			name: "unhealthy", config: env("MINIMAL_HEALTH", "fails"),
			fails: []failure{
				{checkHealthProbe, "health exits 0", []string{"1"}},
				{checkEngineHealthy, engineHealthyRecord, []string{"reports container", "unhealthy"}},
			},
		},
	} {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			if m.engine != "" && m.engine != e.Name() {
				t.Skipf("the %s mutant is made on %s alone", m.name, m.engine)
			}
			runMutant(t, e, fixture, minimalGo, &m)
		})
	}
}

// runMutant builds m from fixture, checks it under the contract config
// returns for it, and fails t unless exactly the records m names fail.
func runMutant(t *testing.T, e harness.Engine, fixture string, config func(image string) Config, m *mutant) {
	t.Helper()
	ctx := t.Context()

	image := fixture
	if m.dir != "" {
		var err error
		image, err = e.Build(ctx, t, filepath.Join("testdata", "mutants", m.dir, "Containerfile"),
			map[string]string{"FIXTURE": fixture})
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg := config(image)
	if m.config != nil {
		m.config(&cfg)
	}
	results := check(ctx, t, &cfg, m.loosen)
	checks := checksFor(&cfg)
	if got := checkNames(results); !slices.Equal(got, checks) {
		t.Fatalf("check() ran %q, want %q", got, checks)
	}

	var shared string // why the container did not come up
	for i := range results {
		r := &results[i]
		for _, rec := range r.Records {
			t.Logf("%s: ok=%t %s (expected %q, found %q)", r.Check, rec.OK, rec.What, rec.Expected, rec.Found)
		}
		if !r.OK {
			t.Logf("%s failed: %s", r.Check, r.Detail)
		}
		if c := crashed(r.Records); len(c) > 0 {
			t.Errorf("%s: a probe crashed rather than checked: %+v", r.Check, c)
		}
		fails := slices.DeleteFunc(slices.Clone(m.fails), func(f failure) bool { return f.check != r.Check })
		switch {
		case len(fails) > 0:
			assertFails(t, r, fails)
		case m.unstartable && needsContainer[r.Check]:
			if shared == "" {
				shared = r.Detail
			}
			assertBlocked(t, r, shared)
		case !r.OK:
			t.Errorf("%s failed as well, so this mutant proves nothing about the records it names alone: %s", r.Check, r.Detail)
		}
	}
	for _, f := range m.fails {
		if !slices.Contains(checks, f.check) {
			t.Errorf("no check %s ran, to fail %q", f.check, f.record)
		}
	}
}

// assertFails fails t unless r failed on each of fails, each finding
// holding the words its failure names, with every other record of r ok.
func assertFails(t *testing.T, r *Result, fails []failure) {
	t.Helper()
	if r.OK {
		t.Errorf("%s passed, want it to fail: %s", r.Check, r.Detail)
	}
	for _, f := range fails {
		i := slices.IndexFunc(r.Records, func(rec harness.Record) bool { return rec.What == f.record })
		if i < 0 {
			t.Errorf("%s made no record %q: %s", r.Check, f.record, r.Detail)
			continue
		}
		rec := r.Records[i]
		if rec.OK {
			t.Errorf("%s: %q is ok, want it to FAIL: found %q", r.Check, f.record, rec.Found)
		}
		for _, word := range f.found {
			if !strings.Contains(strings.ToLower(rec.Found), strings.ToLower(word)) {
				t.Errorf("%s: %q found %q, which does not say %q", r.Check, f.record, rec.Found, word)
			}
		}
	}
	for _, rec := range r.Records {
		named := slices.ContainsFunc(fails, func(f failure) bool { return f.record == rec.What })
		if !named && !rec.OK {
			t.Errorf("%s: %q failed too, want only the records named to: found %q", r.Check, rec.What, rec.Found)
		}
	}
}

// assertBlocked fails t unless r failed only because the container under
// the contract never came up, for the reason shared, asserting nothing
// false of its own.
func assertBlocked(t *testing.T, r *Result, shared string) {
	t.Helper()
	for _, rec := range r.Records {
		if !rec.OK {
			t.Errorf("%s: %q failed on its own, want it blocked by the container alone: found %q", r.Check, rec.What, rec.Found)
		}
	}
	if r.OK || r.Detail != shared || !strings.Contains(r.Detail, "did not come up") {
		t.Errorf("%s: OK = %t, Detail %q; want it blocked by the container that did not come up: %q", r.Check, r.OK, r.Detail, shared)
	}
}
