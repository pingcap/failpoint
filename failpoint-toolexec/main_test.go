// Copyright 2024 PingCAP, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestInjectFailpointUsesPrivatePerInvocationFiles(t *testing.T) {
	source := filepath.Join(t.TempDir(), "source.go")
	input := `package main

import "github.com/pingcap/failpoint"

func probe() {
	failpoint.Inject("probe", func() {})
}
`
	if err := os.WriteFile(source, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}

	var previousDir string
	for i := 0; i < 2; i++ {
		args := []string{"-p", "main", source}
		tmpDir, err := injectFailpoint(&args)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(tmpDir) })
		if tmpDir == previousDir {
			t.Fatal("compiler invocations shared a staging directory")
		}
		previousDir = tmpDir
		if len(args) != 4 {
			t.Fatalf("expected rewritten source and binding file, got %v", args)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(tmpDir)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm()&0077 != 0 {
				t.Fatalf("staging directory is accessible to other users: %v", info.Mode())
			}
		}
		for _, staged := range args[2:] {
			if filepath.Dir(staged) != tmpDir {
				t.Fatalf("staged file escaped private directory: %s", staged)
			}
			info, err := os.Lstat(staged)
			if err != nil {
				t.Fatal(err)
			}
			if !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
				t.Fatalf("staged file has unsafe mode: %v", info.Mode())
			}
		}
		rewritten, err := os.ReadFile(args[2])
		if err != nil {
			t.Fatal(err)
		}
		if want := "//line " + source + ":1\n"; !strings.HasPrefix(string(rewritten), want) {
			t.Fatalf("rewritten source has no stable source location: %q", rewritten)
		}
		binding, err := os.ReadFile(args[3])
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(binding), `return "main/" + name`) {
			t.Fatalf("binding file has unexpected content: %s", binding)
		}
		if want := "//line " + filepath.Join(filepath.Dir(source), "failpoint_toolexec_extra.go") + ":1\n"; !strings.HasPrefix(string(binding), want) {
			t.Fatalf("binding file has no stable source location: %q", binding)
		}
	}
}

func TestInjectFailpointIgnoresPrecreatedLegacyPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires privileges on Windows")
	}
	tmpRoot := t.TempDir()
	t.Setenv("TMPDIR", tmpRoot)
	source := filepath.Join(t.TempDir(), "source.go")
	input := `package main

import "github.com/pingcap/failpoint"

func probe() {
	failpoint.Inject("probe", func() {})
}
`
	if err := os.WriteFile(source, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	legacyDir := filepath.Join(tmpRoot, "failpoint-toolexec", "main")
	if err := os.MkdirAll(legacyDir, 0700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "target.go")
	const original = "do not overwrite"
	if err := os.WriteFile(target, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(legacyDir, filepath.Base(source))); err != nil {
		t.Fatal(err)
	}

	args := []string{"-p", "main", source}
	tmpDir, err := injectFailpoint(&args)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmpDir) })
	if filepath.Dir(tmpDir) != tmpRoot {
		t.Fatalf("staging directory was not created in TMPDIR: %s", tmpDir)
	}
	if len(args) != 4 || filepath.Dir(args[2]) != tmpDir {
		t.Fatalf("rewritten source did not use private directory: %v", args)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Fatalf("precreated symlink target was changed: %q", got)
	}
}
