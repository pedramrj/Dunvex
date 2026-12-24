// Copyright (C) 2026 Pedram
// SPDX-License-Identifier: AGPL-3.0-only

package core

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The whole project is under version 3 of the AGPL and no other. One file that
// says "or later" would give everybody a second set of terms for it.
func TestOneLicenseEverywhere(t *testing.T) {
	notice, err := os.ReadFile("../NOTICE")
	if err != nil {
		t.Skip("the engines stand alone here, without the project around them")
	}
	// spelled in two parts, or this file would be its own finding
	other := regexp.MustCompile(`(?i)AGPL-3\.0(-or` + `-later|--or` + `--later|\+)|Affero General Public License v3\.0 or` + ` later|\bany\s+later` + `\s+version\b`)
	skip := map[string]bool{"node_modules": true, "dist": true, "build": true}
	seen := 0
	err = filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if skip[name] || strings.HasPrefix(name, ".") && name != ".." && name != ".github" {
				return fs.SkipDir
			}
			return nil
		}
		if name == "LICENSE" || !d.Type().IsRegular() { // the text of the license itself speaks of later versions
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0 {
			return nil // a picture, a font
		}
		seen++
		for i, line := range strings.Split(string(b), "\n") {
			if m := other.FindString(line); m != "" {
				t.Errorf("%s:%d says %q, the license is %s", filepath.ToSlash(path), i+1, m, License)
			}
			if _, id, ok := strings.Cut(line, "SPDX-License-Identifier: "); ok && strings.HasPrefix(id, "AGPL") && strings.TrimSpace(id) != License {
				t.Errorf("%s:%d names %q, the license is %s", filepath.ToSlash(path), i+1, strings.TrimSpace(id), License)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen < 500 {
		t.Fatalf("only %d files read, the project has far more", seen)
	}
	if License != "AGPL-3.0-only" {
		t.Errorf("License is %q", License)
	}
	// what the notice must go on saying: one version, who may allow another, and the terms of section 7
	text := strings.Join(strings.Fields(string(notice)), " ")
	for _, want := range []string{"SPDX: AGPL-3.0-only", "section 14", "Powered by Pedram", "7(b)", "7(c)", "7(d)", "7(e)", "7(f)"} {
		if !strings.Contains(text, want) {
			t.Errorf("NOTICE no longer has %q", want)
		}
	}
}
