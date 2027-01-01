// SPDX-License-Identifier: BSD-2-Clause
// SPDX-FileCopyrightText: 2026 Aryan Ameri <github@aryan.ameri.coffee>

package main

import (
	"context"
	"fmt"
	"io"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pisati-platform/ci/internal/execx"
	"github.com/pisati-platform/ci/internal/ocilayout"
	"github.com/pisati-platform/ci/internal/pnpmlock"
	"github.com/pisati-platform/ci/internal/scan"
)

// lockfileLabel is the image label that declares the lockfiles an image
// ships, of the packages that built it: absolute paths in the image,
// separated by commas.
const lockfileLabel = "io.github.pisati-platform.scan.lockfiles"

// lockfileName is the one kind of lockfile the scan reads: pnpm's.
const lockfileName = "pnpm-lock.yaml"

// maxLockfile bounds a lockfile the scan reads.
const maxLockfile = 64 << 20

// lockfiles is what an image's label declares: each lockfile's path in
// the image, without its leading slash, as the scan lists where a finding
// is, in the label's order, and its content.
type lockfiles struct {
	paths []string
	files map[string][]byte
}

// declared reads the lockfile label of the image whose labels are labels:
// none when it is not there. Each path must be absolute and clean, name a
// pnpm-lock.yaml, and come once; a label that names none, or one any
// other way, is an error. image names the image in the error.
func declared(labels map[string]string, image string) ([]string, error) {
	return declaredPaths(labels, lockfileLabel, image, func(p string) string {
		if path.Base(p) != lockfileName {
			return "the scan reads only pnpm's lockfiles, named " + lockfileName
		}
		return ""
	})
}

// readLockfiles reads paths, the lockfiles the linux/arch image in the
// OCI layout at layout declares, from its layers. Each must be a file
// there. name is what the errors call the image.
func readLockfiles(ctx context.Context, zstd execx.StreamRunner, layout, arch, name string, paths []string) (lockfiles, error) {
	if len(paths) == 0 {
		return lockfiles{}, nil
	}
	files, err := readDeclared(ctx, zstd, layout, arch, name, lockfileLabel, paths, maxLockfile)
	if err != nil {
		return lockfiles{}, err
	}
	return lockfiles{paths: paths, files: files}, nil
}

// runtime reads each lockfile of l, to tell its runtime packages from its
// build-only ones.
func (l lockfiles) runtime() (map[string]*pnpmlock.Lockfile, error) {
	read := make(map[string]*pnpmlock.Lockfile, len(l.paths))
	for _, p := range l.paths {
		lock, err := pnpmlock.Read(l.files[p])
		if err != nil {
			return nil, fmt.Errorf("cannot tell the runtime packages of /%s from its build-only ones, so none of its findings can be judged: %w", p, err)
		}
		read[p] = lock
	}
	return read, nil
}

// scan writes l's lockfiles under root, each at its path in the image, and
// has g scan them there, writing its report to report, its CycloneDX to
// cdx, and its SARIF to sarif, unless sarif is "". A lockfile in which
// grype finds no package is refused: a scan of it would prove nothing.
func (l lockfiles) scan(ctx context.Context, g scan.Grype, root, report, cdx, sarif string) (scan.Report, error) {
	if err := writeUnder(root, l.paths, l.files); err != nil {
		return scan.Report{}, fmt.Errorf("write the lockfiles %s for grype: %w", l, err)
	}
	if err := g.Dir(ctx, root, report, cdx, sarif); err != nil {
		return scan.Report{}, fmt.Errorf("grype could not scan the lockfiles %s: %w", l, err)
	}
	rep, err := parseGrypeFiles(report, cdx)
	if err != nil {
		return scan.Report{}, err
	}
	for _, p := range l.paths {
		if rep.PackagesIn[p] == 0 {
			return scan.Report{}, fmt.Errorf("grype found no package in /%s, so a clean scan of it would prove nothing", p)
		}
	}
	return rep, nil
}

// String lists l's paths, as the image names them.
func (l lockfiles) String() string {
	return "/" + strings.Join(l.paths, ", /")
}

// held marks each finding of a lockfile in findings that cannot block:
// one in a package read places outside every runtime graph, BuildOnly,
// and, when uncarried, any other, Uncarried.
func held(findings []scan.Finding, read map[string]*pnpmlock.Lockfile, uncarried bool) {
	for i := range findings {
		f := &findings[i]
		lock, ok := read[f.Where]
		switch {
		case !ok:
		case !lock.Runtime(f.Pkg, f.Version):
			f.Hold = scan.BuildOnly
		case uncarried:
			f.Hold = scan.Uncarried
		}
	}
}

// declaredGrype is the grype that scans the files an image declares, its
// lockfiles and its SBOMs: the image's scanner, for an image that says
// ID=dhi, whose database its own scan updated, or else one of its own,
// configured in cache, with its database updated once for both sides.
func declaredGrype(ctx context.Context, sc scanner, cache string, docs []string, r execx.Runner, stderr io.Writer) (scan.Grype, error) {
	if gs, ok := sc.(*grypeScanner); ok {
		return gs.grype, nil
	}
	g := scan.Grype{Run: r, VEX: docs, Log: stderr}
	dir, err := grypeCache(cache)
	if err == nil {
		g.Config, err = g.WriteConfig(dir)
	}
	if err != nil {
		return scan.Grype{}, fmt.Errorf("could not write grype's configuration: %w", err)
	}
	if err = g.UpdateDB(ctx); err != nil {
		return scan.Grype{}, fmt.Errorf("grype could not update its database: %w", err)
	}
	return g, nil
}

// publishedLockfiles reads paths, the lockfiles the published image ref
// declares in its own label, from its copy for linux/arch in the OCI
// layout at layout, naming it ref in every error, never the copy's
// directory. It scans them with g under tmp, writing its report beside
// baseline, and adds their findings to shipped and their packages to
// inventory. It reports whether the image carries none.
func publishedLockfiles(ctx context.Context, zstd execx.StreamRunner, g scan.Grype,
	layout, ref, arch, tmp, baseline string, paths []string, shipped *[]scan.Finding, inventory *[]scan.Pkg,
) (uncarried bool, _ error) {
	if len(paths) == 0 {
		return true, nil
	}
	locks, err := readLockfiles(ctx, zstd, layout, arch, ref, paths)
	if err != nil {
		return false, err
	}
	rep, err := locks.scan(ctx, g, filepath.Join(tmp, "published"), baseline+".lockfiles.json", baseline+".lockfiles.cdx.json", "")
	if err != nil {
		return false, err
	}
	*shipped = append(*shipped, rep.Findings...)
	*inventory = append(*inventory, rep.Inventory...)
	return false, nil
}

// undeclaredLockfile fails on a lockfile that the linux/arch image in the
// OCI layout at layout holds and that declared, the paths its label names,
// leaves out: no scan would read it, and the image would pass as if it
// held none. One in node_modules came with a package, and says nothing of
// what built the image.
func undeclaredLockfile(ctx context.Context, zstd execx.StreamRunner, layout, arch string, declared []string) error {
	im, err := ocilayout.Open(layout, arch)
	if err != nil {
		return err
	}
	defer func() { _ = im.Close() }() // read-only, so nothing to lose
	found, err := im.Files(ctx, zstd, func(p string) (int64, bool) {
		return maxLockfile, path.Base(p) == lockfileName && !slices.Contains(strings.Split(p, "/"), "node_modules")
	})
	if err != nil {
		return err
	}
	for _, p := range slices.Sorted(maps.Keys(found)) {
		if !slices.Contains(declared, p) {
			return fmt.Errorf("%s holds /%s, which its %s label does not name, so its packages would go unread: name it there", layout, p, lockfileLabel)
		}
	}
	return nil
}
