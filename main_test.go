package main

import (
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/t-l3/sh-gen/internal/generator"
)

func runWithArgs(t *testing.T, args []string) error {
	t.Helper()
	oldArgs := os.Args
	oldCommandLine := flag.CommandLine

	os.Args = append([]string{"sh-gen"}, args...)
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	flag.CommandLine.SetOutput(os.Stderr)

	defer func() {
		os.Args = oldArgs
		flag.CommandLine = oldCommandLine
	}()

	return run()
}

func captureStdout(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("creating stdout pipe: %v", err)
	}
	os.Stdout = w

	runErr := fn()

	if err := w.Close(); err != nil {
		t.Fatalf("closing stdout writer: %v", err)
	}
	os.Stdout = oldStdout

	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("reading captured stdout: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("closing stdout reader: %v", err)
	}

	return string(out), runErr
}

func TestRun_NoInputFiles_ReturnsError(t *testing.T) {
	err := runWithArgs(t, nil)
	if err == nil {
		t.Fatalf("expected run() to fail when no input files are provided")
	}
	if !strings.Contains(err.Error(), "at least one input file is required") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRun_GeneratesCompletionToOutputFile(t *testing.T) {
	tmpDir := t.TempDir()
	input := filepath.Join(tmpDir, "annotations.txt")
	output := filepath.Join(tmpDir, "completion.sh")

	content := strings.Join([]string{
		`# @` + `shgen module my-tool My CLI`,
		`# @` + `shgen command parent=my-tool deploy Deploy service`,
		`# @` + `shgen argument parent=deploy --env Environment`,
	}, "\n")
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("writing input file: %v", err)
	}

	err := runWithArgs(t, []string{"-q", "-o", output, input})
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}

	generated, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("reading generated output: %v", err)
	}

	script := string(generated)
	if !strings.Contains(script, "_my_tool_completion") {
		t.Fatalf("expected generated completion function, got:\n%s", script)
	}
	if !strings.Contains(script, "complete -F _my_tool_completion my-tool") {
		t.Fatalf("expected completion binding for my-tool, got:\n%s", script)
	}
}

func TestPrintTopLevelLegend_MissingMetadata_ReturnsError(t *testing.T) {
	var buf strings.Builder
	err := printTopLevelLegend(&buf, "# no binding", generator.Result{})
	if err == nil {
		t.Fatalf("expected error when completion metadata is missing")
	}
}

func TestRun_InstallFlag_WritesSharedRuntimeAndSourceableComp(t *testing.T) {
	tmpDir := t.TempDir()
	tmpHome := filepath.Join(tmpDir, "home")
	if err := os.MkdirAll(tmpHome, 0o755); err != nil {
		t.Fatalf("creating temp home directory: %v", err)
	}
	t.Setenv("HOME", tmpHome)
	t.Setenv("_shgen_engine_loaded", "")

	input := filepath.Join(tmpDir, "annotations.txt")
	firstContent := strings.Join([]string{
		`# @` + `shgen module my-tool My CLI`,
		`# @` + `shgen command parent=my-tool deploy Deploy service`,
	}, "\n")
	if err := os.WriteFile(input, []byte(firstContent), 0o644); err != nil {
		t.Fatalf("writing first input file: %v", err)
	}

	firstStdout, err := captureStdout(t, func() error {
		return runWithArgs(t, []string{"-q", "--install", input})
	})
	if err != nil {
		t.Fatalf("first run() error = %v", err)
	}
	if !strings.Contains(firstStdout, "complete -F _my_tool_completion my-tool") {
		t.Fatalf("expected generated script on stdout, got:\n%s", firstStdout)
	}

	storeDir := filepath.Join(tmpHome, ".config", "t-l3", "sh-gen")
	runtimePath := filepath.Join(storeDir, "sh-gen.runtime.sh")
	runtimeBytes, err := os.ReadFile(runtimePath)
	if err != nil {
		t.Fatalf("reading installed runtime file: %v", err)
	}
	if !strings.Contains(string(runtimeBytes), "_shgen_complete()") ||
		!strings.Contains(string(runtimeBytes), `export _shgen_engine_loaded="$$"`) ||
		!strings.Contains(string(runtimeBytes), `export _shgen_engine_version="$_shgen_runtime_ver"`) {
		t.Fatalf("expected shared runtime engine in %s, got:\n%s", runtimePath, string(runtimeBytes))
	}

	storedPath := filepath.Join(storeDir, "my-tool.comp.sh")
	firstStored, err := os.ReadFile(storedPath)
	if err != nil {
		t.Fatalf("reading first stored script: %v", err)
	}
	storedText := string(firstStored)
	if !strings.Contains(storedText, "deploy") {
		t.Fatalf("expected stored script to include deploy command, got:\n%s", storedText)
	}
	if strings.Contains(storedText, "_shgen_complete()") {
		t.Fatalf("expected installed .comp.sh to source shared runtime instead of embedding it:\n%s", storedText)
	}
	if !strings.Contains(storedText, "source '"+runtimePath+"'") {
		t.Fatalf("expected installed .comp.sh to source %s, got:\n%s", runtimePath, storedText)
	}

	lazyPath := filepath.Join(storeDir, "my-tool.lazycomp.sh")
	firstLazy, err := os.ReadFile(lazyPath)
	if err != nil {
		t.Fatalf("reading first lazy stored script: %v", err)
	}
	firstLazyText := string(firstLazy)
	if !strings.Contains(firstLazyText, "if ! declare -F _my_tool_completion >/dev/null; then") ||
		!strings.Contains(firstLazyText, `source "`+storedPath+`"`) ||
		!strings.Contains(firstLazyText, "_my_tool_completion \"$@\"") ||
		!strings.Contains(firstLazyText, "complete -F _my_tool_completion_lazy my-tool") {
		t.Fatalf("unexpected lazy script:\n%s", firstLazyText)
	}

	// Overwrite with updated input and verify both files refresh.
	secondContent := strings.Join([]string{
		`# @` + `shgen module my-tool My CLI`,
		`# @` + `shgen command parent=my-tool status Show status`,
	}, "\n")
	if err := os.WriteFile(input, []byte(secondContent), 0o644); err != nil {
		t.Fatalf("writing second input file: %v", err)
	}
	if err := os.WriteFile(lazyPath, []byte("stale-lazy-content"), 0o644); err != nil {
		t.Fatalf("writing stale lazy file: %v", err)
	}

	_, err = captureStdout(t, func() error {
		return runWithArgs(t, []string{"-q", "-i", input})
	})
	if err != nil {
		t.Fatalf("second run() error = %v", err)
	}

	secondStored, err := os.ReadFile(storedPath)
	if err != nil {
		t.Fatalf("reading second stored script: %v", err)
	}
	if strings.Contains(string(secondStored), "deploy") || !strings.Contains(string(secondStored), "status") {
		t.Fatalf("expected overwritten stored script with status command, got:\n%s", string(secondStored))
	}

	secondLazy, err := os.ReadFile(lazyPath)
	if err != nil {
		t.Fatalf("reading second lazy stored script: %v", err)
	}
	if strings.Contains(string(secondLazy), "stale-lazy-content") {
		t.Fatalf("expected lazy script to be overwritten, got:\n%s", string(secondLazy))
	}
}

func TestRun_EngineLoadedInParentShell_OmitsEngineOnStdoutOnly(t *testing.T) {
	tmpDir := t.TempDir()
	input := filepath.Join(tmpDir, "annotations.txt")
	output := filepath.Join(tmpDir, "standalone.sh")
	content := strings.Join([]string{
		`# @` + `shgen module my-tool My CLI`,
		`# @` + `shgen command parent=my-tool deploy Deploy service`,
	}, "\n")
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("writing input file: %v", err)
	}

	origVersion := generator.Version
	t.Cleanup(func() { generator.Version = origVersion })
	generator.Version = "v1.1.0"

	// Simulate matching runtime version already loaded in parent shell.
	t.Setenv("_shgen_engine_loaded", strconv.Itoa(os.Getppid()))
	t.Setenv("_shgen_engine_version", "v1.1.0")

	stdout, err := captureStdout(t, func() error {
		return runWithArgs(t, []string{"-q", input})
	})
	if err != nil {
		t.Fatalf("run() stdout error = %v", err)
	}
	if strings.Contains(stdout, "_shgen_complete()") {
		t.Fatalf("expected runtime engine to be omitted on stdout when PID and version match:\n%s", stdout)
	}
	if !strings.Contains(stdout, "complete -F _my_tool_completion my-tool") {
		t.Fatalf("expected completion spec on stdout:\n%s", stdout)
	}

	// Newer runtime already loaded in parent shell should also omit (no downgrade).
	t.Setenv("_shgen_engine_version", "v2.0.0")
	newerStdout, err := captureStdout(t, func() error {
		return runWithArgs(t, []string{"-q", input})
	})
	if err != nil {
		t.Fatalf("run() newer version error = %v", err)
	}
	if strings.Contains(newerStdout, "_shgen_complete()") {
		t.Fatalf("expected runtime engine to be omitted when parent shell has newer version:\n%s", newerStdout)
	}

	// Older runtime (or pre-versioned runtime without _shgen_engine_version) must embed so the shell upgrades.
	for _, staleVer := range []string{"", "v1.0.0", "dev+deadbeef"} {
		t.Setenv("_shgen_engine_version", staleVer)
		upgradeStdout, err := captureStdout(t, func() error {
			return runWithArgs(t, []string{"-q", input})
		})
		if err != nil {
			t.Fatalf("run() stale version %q error = %v", staleVer, err)
		}
		if !strings.Contains(upgradeStdout, "_shgen_complete()") {
			t.Fatalf("expected runtime engine to be embedded when parent shell has stale version %q:\n%s", staleVer, upgradeStdout)
		}
	}

	// Writing to --output must STILL embed the standalone runtime engine even when versions match.
	t.Setenv("_shgen_engine_version", "v1.1.0")
	if err := runWithArgs(t, []string{"-q", "-o", output, input}); err != nil {
		t.Fatalf("run() -o error = %v", err)
	}
	fileOut, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("reading -o file: %v", err)
	}
	if !strings.Contains(string(fileOut), "_shgen_complete()") {
		t.Fatalf("expected -o file to remain standalone with embedded runtime engine:\n%s", string(fileOut))
	}
}

func TestRun_LegendFlag_PrintsOnlyLegendToStdout(t *testing.T) {
	tmpDir := t.TempDir()
	input := filepath.Join(tmpDir, "annotations.txt")
	content := strings.Join([]string{
		`# @` + `shgen module my-tool My friendly CLI`,
		`# @` + `shgen command parent=my-tool deploy Deploy a service`,
	}, "\n")
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("writing input file: %v", err)
	}

	stdout, err := captureStdout(t, func() error {
		return runWithArgs(t, []string{"-l", "-g", input})
	})
	if err != nil {
		t.Fatalf("run() -l error = %v", err)
	}
	if !strings.Contains(stdout, "my-tool - My friendly CLI") || !strings.Contains(stdout, "Available commands:") || !strings.Contains(stdout, "deploy") {
		t.Fatalf("expected formatted legend on stdout, got:\n%s", stdout)
	}
	if strings.Contains(stdout, "complete -F") {
		t.Fatalf("did not expect completion script code in --legend output:\n%s", stdout)
	}

	// Verify a CLI with position=1 complete=file (like sh-gen's own main.go)
	// still prints its full top-level legend instead of returning early on file completion.
	posInput := filepath.Join(tmpDir, "pos.sh")
	posContent := strings.Join([]string{
		`# @` + `shgen module my-cli CLI with positional input`,
		`# @` + `shgen argument parent=my-cli position=1 repeatable=true complete=file input Input files`,
		`# @` + `shgen argument parent=my-cli alternate=-o complete=file --output Output file`,
	}, "\n")
	if err := os.WriteFile(posInput, []byte(posContent), 0o644); err != nil {
		t.Fatalf("writing positional input file: %v", err)
	}

	posOut, err := captureStdout(t, func() error {
		return runWithArgs(t, []string{"-g", "-l", posInput})
	})
	if err != nil {
		t.Fatalf("run() -g -l positional error = %v", err)
	}
	if !strings.Contains(posOut, "my-cli - CLI with positional input") || !strings.Contains(posOut, "Available arguments:") || !strings.Contains(posOut, "--output, -o") {
		t.Fatalf("expected legend output despite position=1 complete=file, got:\n%s", posOut)
	}
}

func TestRun_LegendFlag_ResilientToHostileBashrcAndSupportsMasquerade(t *testing.T) {
	tmpDir := t.TempDir()
	input := filepath.Join(tmpDir, "k.sh")
	content := strings.Join([]string{
		`# @` + `shgen module k Wrapper CLI`,
		`# @` + `shgen command ns Switch namespace`,
		`# @` + `shgen wildcard parent=k complete=pass masquerade=kubectl`,
		`# @` + `shgen validation pass :`,
	}, "\n")
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("writing input file: %v", err)
	}

	t.Run("bashrc clobbering vars and positional args", func(t *testing.T) {
		home := t.TempDir()
		bashrc := `set -euo pipefail
set -- clobbered args
node_fn=broken
cur=broken
_k_node() { return 1; }
__start_kubectl() { COMPREPLY=(apply get); }
complete -F __start_kubectl kubectl
`
		if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte(bashrc), 0o644); err != nil {
			t.Fatalf("writing .bashrc: %v", err)
		}
		t.Setenv("HOME", home)

		stdout, err := captureStdout(t, func() error {
			return runWithArgs(t, []string{"-l", "-g", input})
		})
		if err != nil {
			t.Fatalf("run() error = %v", err)
		}
		if !strings.Contains(stdout, "k - Wrapper CLI") || !strings.Contains(stdout, "ns") || !strings.Contains(stdout, "Completion for kubectl:") {
			t.Fatalf("expected full legend with kubectl completions, got:\n%s", stdout)
		}
	})

	t.Run("bashrc exiting early in non-interactive shell falls back cleanly", func(t *testing.T) {
		home := t.TempDir()
		if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("[[ $- != *i* ]] && exit 0\n"), 0o644); err != nil {
			t.Fatalf("writing .bashrc: %v", err)
		}
		t.Setenv("HOME", home)

		stdout, err := captureStdout(t, func() error {
			return runWithArgs(t, []string{"-l", input})
		})
		if err != nil {
			t.Fatalf("run() error = %v", err)
		}
		if !strings.Contains(stdout, "k - Wrapper CLI") || !strings.Contains(stdout, "ns") {
			t.Fatalf("expected fallback legend output when .bashrc exits early, got:\n%s", stdout)
		}
	})
}

func TestRun_DirectoryScanning_RecursivelyScansTextAndSkipsHiddenAndBinary(t *testing.T) {
	tmpDir := t.TempDir()
	subDir := filepath.Join(tmpDir, "cmd")
	hiddenDir := filepath.Join(tmpDir, ".hidden")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir cmd: %v", err)
	}
	if err := os.MkdirAll(hiddenDir, 0o755); err != nil {
		t.Fatalf("mkdir .hidden: %v", err)
	}

	if err := os.WriteFile(filepath.Join(tmpDir, "root.go"), []byte("// @shgen module proj Multi-file CLI\n"), 0o644); err != nil {
		t.Fatalf("writing root.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "deploy.go"), []byte("// @shgen command parent=proj deploy Deploy app\n"), 0o644); err != nil {
		t.Fatalf("writing deploy.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(hiddenDir, "ignored.go"), []byte("// @shgen command parent=proj secret-cmd Should be skipped\n"), 0o644); err != nil {
		t.Fatalf("writing hidden file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "binfile"), []byte("\x00# @shgen command parent=proj bin-cmd Should be skipped\n"), 0o644); err != nil {
		t.Fatalf("writing binary file: %v", err)
	}

	t.Setenv("_shgen_engine_loaded", "")
	stdout, err := captureStdout(t, func() error {
		return runWithArgs(t, []string{"-q", tmpDir})
	})
	if err != nil {
		t.Fatalf("run() directory scan error = %v", err)
	}
	if !strings.Contains(stdout, "complete -F _proj_completion proj") || !strings.Contains(stdout, "'deploy||Deploy app'") {
		t.Fatalf("expected annotations from nested directory files, got:\n%s", stdout)
	}
	if strings.Contains(stdout, "secret-cmd") || strings.Contains(stdout, "bin-cmd") {
		t.Fatalf("expected hidden directories and binary files to be skipped, got:\n%s", stdout)
	}
}

func TestRun_SilentSuppressesStdoutButInstallStillWritesFiles(t *testing.T) {
	tmpDir := t.TempDir()
	tmpHome := filepath.Join(tmpDir, "home")
	if err := os.MkdirAll(tmpHome, 0o755); err != nil {
		t.Fatalf("creating temp home directory: %v", err)
	}
	t.Setenv("HOME", tmpHome)

	input := filepath.Join(tmpDir, "annotations.txt")
	content := strings.Join([]string{
		`# @` + `shgen module my-tool My CLI`,
		`# @` + `shgen command parent=my-tool deploy Deploy service`,
	}, "\n")
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("writing input file: %v", err)
	}

	stdout, err := captureStdout(t, func() error {
		return runWithArgs(t, []string{"-s", "--install", input})
	})
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if stdout != "" {
		t.Fatalf("expected no stdout output when --silent is set, got:\n%s", stdout)
	}

	storedPath := filepath.Join(tmpHome, ".config", "t-l3", "sh-gen", "my-tool.comp.sh")
	stored, err := os.ReadFile(storedPath)
	if err != nil {
		t.Fatalf("reading stored script: %v", err)
	}
	if !strings.Contains(string(stored), "complete -F _my_tool_completion my-tool") {
		t.Fatalf("expected stored script to be generated, got:\n%s", string(stored))
	}
}

func captureStderr(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	oldStderr := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("creating stderr pipe: %v", err)
	}
	os.Stderr = w

	runErr := fn()

	if err := w.Close(); err != nil {
		t.Fatalf("closing stderr writer: %v", err)
	}
	os.Stderr = oldStderr

	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("reading captured stderr: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("closing stderr reader: %v", err)
	}

	return string(out), runErr
}

func TestRun_WithoutBash_FallsBackToPureGoLegend(t *testing.T) {
	tmpDir := t.TempDir()
	input := filepath.Join(tmpDir, "cli.sh")
	content := strings.Join([]string{
		`# @` + `shgen module my-tool My friendly CLI`,
		`# @` + `shgen module parent=my-tool ops Operations module`,
		`# @` + `shgen command parent=my-tool deploy Deploy a service`,
		`# @` + `shgen command parent=my-tool status Show status`,
		`# @` + `shgen argument parent=my-tool alternate=-o complete=file --output Output path`,
		`# @` + `shgen argument parent=my-tool --verbose Verbose logging`,
	}, "\n")
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("writing input file: %v", err)
	}

	t.Setenv("HOME", t.TempDir())
	t.Setenv("_shgen_engine_loaded", "")

	for _, tc := range []struct {
		name string
		cols string
		args []string
	}{
		{name: "ungrouped 80 cols", cols: "80", args: []string{"-l", input}},
		{name: "grouped 80 cols", cols: "80", args: []string{"-l", "-g", input}},
		{name: "grouped 160 cols", cols: "160", args: []string{"-l", "-g", input}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COLUMNS", tc.cols)

			bashOut, err := captureStdout(t, func() error {
				return runWithArgs(t, tc.args)
			})
			if err != nil {
				t.Fatalf("run() with bash error = %v", err)
			}

			origLookPath := lookPath
			lookPath = func(file string) (string, error) {
				return "", exec.ErrNotFound
			}
			t.Cleanup(func() { lookPath = origLookPath })

			fallbackOut, err := captureStdout(t, func() error {
				return runWithArgs(t, tc.args)
			})
			if err != nil {
				t.Fatalf("run() without bash error = %v", err)
			}

			if fallbackOut != bashOut {
				t.Fatalf("pure-Go legend fallback differed from bash output:\n--- fallback ---\n%q\n--- bash ---\n%q", fallbackOut, bashOut)
			}
		})
	}

	t.Run("default invocation writes script to stdout and legend to stderr without bash", func(t *testing.T) {
		t.Setenv("COLUMNS", "80")
		origLookPath := lookPath
		lookPath = func(file string) (string, error) {
			return "", exec.ErrNotFound
		}
		t.Cleanup(func() { lookPath = origLookPath })

		var stdout string
		stderr, err := captureStderr(t, func() error {
			var runErr error
			stdout, runErr = captureStdout(t, func() error {
				return runWithArgs(t, []string{"-g", input})
			})
			return runErr
		})
		if err != nil {
			t.Fatalf("run() without bash error = %v", err)
		}
		if !strings.Contains(stdout, "complete -F _my_tool_completion my-tool") {
			t.Fatalf("expected completion script on stdout, got:\n%s", stdout)
		}
		if !strings.Contains(stderr, "my-tool - My friendly CLI") ||
			!strings.Contains(stderr, "Available modules:") ||
			!strings.Contains(stderr, "Available commands:") ||
			!strings.Contains(stderr, "Available arguments:") ||
			!strings.Contains(stderr, "--output, -o") {
			t.Fatalf("expected formatted legend on stderr, got:\n%s", stderr)
		}
	})
}

func TestIsTerminal(t *testing.T) {
	if isTerminal(nil) {
		t.Fatalf("expected isTerminal(nil) to be false")
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("creating pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()
	if isTerminal(w) {
		t.Fatalf("expected pipe not to be detected as a TTY")
	}

	f, err := os.CreateTemp(t.TempDir(), "out-*.sh")
	if err != nil {
		t.Fatalf("creating temp file: %v", err)
	}
	defer f.Close()
	if isTerminal(f) {
		t.Fatalf("expected regular file not to be detected as a TTY")
	}
}

func TestRun_TTYStdoutBehavior(t *testing.T) {
	tmpDir := t.TempDir()
	input := filepath.Join(tmpDir, "cli.sh")
	content := strings.Join([]string{
		`# @` + `shgen module my-tool My friendly CLI`,
		`# @` + `shgen command parent=my-tool deploy Deploy a service`,
	}, "\n")
	if err := os.WriteFile(input, []byte(content), 0o644); err != nil {
		t.Fatalf("writing input file: %v", err)
	}

	withTTY := func(t *testing.T, tty bool) {
		t.Helper()
		orig := isTerminal
		isTerminal = func(*os.File) bool { return tty }
		t.Cleanup(func() { isTerminal = orig })
	}

	runCaptured := func(t *testing.T, args []string) (string, string, error) {
		t.Helper()
		var stdout string
		stderr, err := captureStderr(t, func() error {
			var runErr error
			stdout, runErr = captureStdout(t, func() error {
				return runWithArgs(t, args)
			})
			return runErr
		})
		return stdout, stderr, err
	}

	t.Run("default TTY invocation prints commented hint to stdout and legend to stderr", func(t *testing.T) {
		withTTY(t, true)
		t.Setenv("HOME", t.TempDir())

		stdout, stderr, err := runCaptured(t, []string{input})
		if err != nil {
			t.Fatalf("run() error = %v", err)
		}
		if stdout != ttyUsageHint {
			t.Fatalf("expected TTY usage hint on stdout,\ngot:\n%q\nwant:\n%q", stdout, ttyUsageHint)
		}
		for _, line := range strings.Split(strings.TrimSuffix(stdout, "\n"), "\n") {
			if line != "" && !strings.HasPrefix(line, "#") {
				t.Fatalf("expected every non-empty line of TTY output to be commented, got: %q", line)
			}
		}
		if strings.Contains(stdout, "complete -F") {
			t.Fatalf("did not expect generated script on TTY stdout, got:\n%s", stdout)
		}
		if !strings.Contains(stderr, "my-tool - My friendly CLI") || !strings.Contains(stderr, "deploy") {
			t.Fatalf("expected top-level legend on stderr, got:\n%s", stderr)
		}
	})

	t.Run("TTY with quiet suppresses legend but keeps commented hint on stdout", func(t *testing.T) {
		withTTY(t, true)

		stdout, stderr, err := runCaptured(t, []string{"-q", input})
		if err != nil {
			t.Fatalf("run() -q error = %v", err)
		}
		if stdout != ttyUsageHint {
			t.Fatalf("expected TTY usage hint on stdout, got:\n%q", stdout)
		}
		if stderr != "" {
			t.Fatalf("expected empty stderr with --quiet, got:\n%q", stderr)
		}
	})

	t.Run("TTY with silent suppresses all stdout and stderr output", func(t *testing.T) {
		withTTY(t, true)

		stdout, stderr, err := runCaptured(t, []string{"-s", input})
		if err != nil {
			t.Fatalf("run() -s error = %v", err)
		}
		if stdout != "" {
			t.Fatalf("expected empty stdout with --silent, got:\n%q", stdout)
		}
		if stderr != "" {
			t.Fatalf("expected empty stderr with --silent, got:\n%q", stderr)
		}
	})

	t.Run("TTY with --output writes full script to file and prints legend to stderr", func(t *testing.T) {
		withTTY(t, true)
		t.Setenv("HOME", t.TempDir())
		outFile := filepath.Join(tmpDir, "out.comp.sh")

		stdout, stderr, err := runCaptured(t, []string{"-o", outFile, input})
		if err != nil {
			t.Fatalf("run() -o error = %v", err)
		}
		if stdout != "" {
			t.Fatalf("expected empty stdout when writing to --output, got:\n%q", stdout)
		}
		if !strings.Contains(stderr, "my-tool - My friendly CLI") {
			t.Fatalf("expected top-level legend on stderr, got:\n%s", stderr)
		}
		written, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("reading output file: %v", err)
		}
		if !strings.Contains(string(written), "complete -F _my_tool_completion my-tool") {
			t.Fatalf("expected generated script in --output file, got:\n%s", string(written))
		}
	})

	t.Run("TTY with --legend still prints legend to stdout", func(t *testing.T) {
		withTTY(t, true)
		t.Setenv("HOME", t.TempDir())

		stdout, stderr, err := runCaptured(t, []string{"-l", input})
		if err != nil {
			t.Fatalf("run() -l error = %v", err)
		}
		if !strings.Contains(stdout, "my-tool - My friendly CLI") || !strings.Contains(stdout, "deploy") {
			t.Fatalf("expected top-level legend on stdout for --legend, got:\n%s", stdout)
		}
		if stderr != "" {
			t.Fatalf("expected empty stderr for --legend, got:\n%q", stderr)
		}
	})

	t.Run("TTY with --install still installs files and prints hint on stdout", func(t *testing.T) {
		withTTY(t, true)
		tmpHome := filepath.Join(t.TempDir(), "home")
		if err := os.MkdirAll(tmpHome, 0o755); err != nil {
			t.Fatalf("creating temp home: %v", err)
		}
		t.Setenv("HOME", tmpHome)

		stdout, _, err := runCaptured(t, []string{"-q", "-i", input})
		if err != nil {
			t.Fatalf("run() -i error = %v", err)
		}
		if stdout != ttyUsageHint {
			t.Fatalf("expected TTY usage hint on stdout, got:\n%q", stdout)
		}
		storedPath := filepath.Join(tmpHome, ".config", "t-l3", "sh-gen", "my-tool.comp.sh")
		stored, err := os.ReadFile(storedPath)
		if err != nil {
			t.Fatalf("reading installed completion file: %v", err)
		}
		if !strings.Contains(string(stored), "complete -F _my_tool_completion my-tool") {
			t.Fatalf("expected installed completion script, got:\n%s", string(stored))
		}
	})

	t.Run("non-TTY stdout writes generated script and legend to stderr", func(t *testing.T) {
		withTTY(t, false)
		t.Setenv("HOME", t.TempDir())
		t.Setenv("_shgen_engine_loaded", "")

		stdout, stderr, err := runCaptured(t, []string{input})
		if err != nil {
			t.Fatalf("run() error = %v", err)
		}
		if !strings.Contains(stdout, "complete -F _my_tool_completion my-tool") {
			t.Fatalf("expected generated script on non-TTY stdout, got:\n%s", stdout)
		}
		if strings.Contains(stdout, ttyUsageHint) {
			t.Fatalf("did not expect TTY usage hint on non-TTY stdout")
		}
		if !strings.Contains(stderr, "my-tool - My friendly CLI") {
			t.Fatalf("expected top-level legend on stderr, got:\n%s", stderr)
		}
	})
}
