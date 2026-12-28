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
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pingcap/errors"
	"github.com/pingcap/failpoint/code"
	"golang.org/x/mod/modfile"
)

var logger = log.New(os.Stderr, "[failpoint-toolexec]", log.LstdFlags)

func main() {
	if len(os.Args) < 2 {
		return
	}
	goCmd, buildArgs := os.Args[1], os.Args[2:]
	goCmdBase := filepath.Base(goCmd)
	if runtime.GOOS == "windows" {
		goCmdBase = strings.TrimSuffix(goCmdBase, ".exe")
	}

	if strings.ToLower(goCmdBase) == "compile" {
		tmpDir, err := injectFailpoint(&buildArgs)
		if tmpDir != "" {
			// The compiler reads these files after injectFailpoint returns.
			defer os.RemoveAll(tmpDir)
		}
		if err != nil {
			logger.Println("failed to inject failpoint", err)
		}
	}

	cmd := exec.Command(goCmd, buildArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		logger.Println("failed to run command", err)
	}
}

func injectFailpoint(argsP *[]string) (string, error) {
	callersModule, err := findCallersModule()
	if err != nil {
		return "", err
	}

	// ref https://pkg.go.dev/cmd/compile#hdr-Command_Line
	var module string
	args := *argsP
	for i, arg := range args {
		if arg == "-p" {
			if i+1 < len(args) {
				module = args[i+1]
			}
			break
		}
	}
	if !strings.HasPrefix(module, callersModule) && module != "main" {
		return "", nil
	}

	fileIndices := make([]int, 0, len(args))
	for i, arg := range args {
		// find the golang source files of the caller's package
		if strings.HasSuffix(arg, ".go") && !inSDKOrMod(arg) {
			fileIndices = append(fileIndices, i)
		}
	}
	if len(fileIndices) == 0 {
		return "", nil
	}

	// A private directory for this compiler invocation keeps other build users
	// from replacing staged sources before the compiler opens them. It also
	// prevents concurrent invocations from overwriting one another's files.
	tmpDir, err := os.MkdirTemp("", "failpoint-toolexec-")
	if err != nil {
		return "", err
	}

	needExtraFile := false
	writer := &code.Rewriter{}
	writer.SetAllowNotChecked(true)
	for _, idx := range fileIndices {
		needExtraFile = injectFailpointForFile(writer, &args[idx], tmpDir) || needExtraFile
	}
	if needExtraFile {
		newFile, err := writeExtraFile(tmpDir, writer.GetCurrentFile().Name.Name, module)
		if err != nil {
			return tmpDir, err
		}
		*argsP = append(args, newFile)
	}
	return tmpDir, nil
}

// ref https://github.com/golang/go/blob/bdd27c4debfb51fe42df0c0532c1c747777b7a32/src/cmd/go/internal/modload/init.go#L1511
func findCallersModule() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := filepath.Clean(cwd)

	// Look for enclosing go.mod.
	for {
		goModPath := filepath.Join(dir, "go.mod")
		if fi, err := os.Stat(goModPath); err == nil && !fi.IsDir() {
			data, err := os.ReadFile(goModPath)
			if err != nil {
				return "", err
			}
			f, err := modfile.ParseLax(goModPath, data, nil)
			if err != nil {
				return "", err
			}
			return f.Module.Mod.Path, err
		}
		d := filepath.Dir(dir)
		if d == dir {
			break
		}
		dir = d
	}
	return "", errors.New("go.mod file not found")
}

var goModCache = os.Getenv("GOMODCACHE")
var goRoot = runtime.GOROOT()

func inSDKOrMod(path string) bool {
	absPath, err := filepath.Abs(path)
	if err != nil {
		logger.Println("failed to get absolute path", err)
		return false
	}

	if goModCache != "" && strings.HasPrefix(absPath, goModCache) {
		return true
	}
	if strings.HasPrefix(absPath, goRoot) {
		return true
	}
	return false
}

func injectFailpointForFile(w *code.Rewriter, file *string, tmpDir string) bool {
	f, err := os.CreateTemp(tmpDir, "rewrite-*.go")
	if err != nil {
		logger.Println("failed to create temp file", err)
		return false
	}
	newFile := f.Name()
	w.SetOutput(f)

	rewriteErr := w.RewriteFile(*file)
	closeErr := f.Close()
	if rewriteErr != nil {
		os.Remove(newFile)
		logger.Println("failed to rewrite file", rewriteErr)
		return false
	}
	if closeErr != nil {
		os.Remove(newFile)
		logger.Println("failed to close temp file", closeErr)
		return false
	}
	if !w.GetRewritten() {
		os.Remove(newFile)
		return false
	}
	*file = newFile
	return true
}

func writeExtraFile(tmpDir, packageName, module string) (string, error) {
	bindingContent := fmt.Sprintf(`
package %s

func %s(name string) string {
	return "%s/" + name
}
`, packageName, code.ExtendPkgName, module)
	f, err := os.CreateTemp(tmpDir, "failpoint_toolexec_extra-*.go")
	if err != nil {
		return "", err
	}
	filePath := f.Name()
	if _, err := f.WriteString(bindingContent); err != nil {
		f.Close()
		os.Remove(filePath)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(filePath)
		return "", err
	}
	return filePath, nil
}
