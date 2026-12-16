// sh-gen scans source/script files or directories for @shgen annotations and
// generates a bash completion script from the discovered CLI structure.
//
// Usage:
//
//	sh-gen [flags] <path> [path...]
//
// Flags:
//
//	-o, --output  <file>   Write output to <file> instead of stdout.
//	-i, --install          Install output to ~/.config/t-l3/sh-gen/{sh-gen.runtime.sh,[name].comp.sh,[name].lazycomp.sh}.
//	-n, --name    <name>   Override the program name used in the completion script.
//	-g, --grouped          Prefix command and argument groups with semantic labels.
//	-l, --legend           Print only the top-level help legend to stdout (or --output).
//	-q, --quiet            Do not print top-level legend output to stderr after generation.
//	-s, --silent           Suppress all non-error output (both script and legend output).
//	-h, --help             Show this help message.
//
// @shgen module                                                          sh-gen  Scans source files or directories for @shgen annotations and generates bash completion scripts
// @shgen argument parent=sh-gen position=1 repeatable=true complete=file input   Input file(s) or directory(ies) to scan for @shgen annotations
// @shgen argument parent=sh-gen complete=file alternate=-o             --output  Write completion output to a file instead of stdout
// @shgen argument parent=sh-gen               alternate=-i             --install Store completion output in ~/.config/t-l3/sh-gen/{sh-gen.runtime.sh,[name].comp.sh,[name].lazycomp.sh}
// @shgen argument parent=sh-gen complete=none alternate=-n             --name    Override the program name used in the generated completion script
// @shgen argument parent=sh-gen               alternate=-g             --grouped Group completion output into completion types
// @shgen argument parent=sh-gen               alternate=-l             --legend  Print only the top-level help legend to stdout
// @shgen argument parent=sh-gen               alternate=-q             --quiet   Suppress top-level legend output to stderr
// @shgen argument parent=sh-gen               alternate=-s             --silent  Suppress all non-error output (script + top-level legend)
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/t-l3/sh-gen/internal/annotation"
	"github.com/t-l3/sh-gen/internal/generator"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "sh-gen: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		outputFile     string
		shouldInstall  bool
		overrideName   string
		semanticGroups bool
		legendOnly     bool
		quiet          bool
		silent         bool
	)

	flag.StringVar(&outputFile, "output", "", "Write output to `file` instead of stdout")
	flag.StringVar(&outputFile, "o", outputFile, "See --output `file`")
	flag.BoolVar(&shouldInstall, "install", false, "Install output to ~/.config/t-l3/sh-gen/{sh-gen.runtime.sh,[name].comp.sh,[name].lazycomp.sh}")
	flag.BoolVar(&shouldInstall, "i", shouldInstall, "See --install")
	flag.StringVar(&overrideName, "name", "", "Override the program `name` used in the completion script")
	flag.StringVar(&overrideName, "n", overrideName, "See --name `name`")
	flag.BoolVar(&semanticGroups, "grouped", false, "Group completion output into completion types")
	flag.BoolVar(&semanticGroups, "g", semanticGroups, "See --grouped")
	flag.BoolVar(&legendOnly, "legend", false, "Print only the top-level help legend to stdout (or --output)")
	flag.BoolVar(&legendOnly, "l", legendOnly, "See --legend")
	flag.BoolVar(&quiet, "quiet", false, "Suppress top-level legend output to stderr")
	flag.BoolVar(&quiet, "q", quiet, "See --quiet")
	flag.BoolVar(&silent, "silent", false, "Suppress all non-error output (script + top-level legend)")
	flag.BoolVar(&silent, "s", silent, "See --silent")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: sh-gen [flags] <path> [path...]\n\n")
		fmt.Fprintf(os.Stderr, "Scans files or directories for @shgen annotations and generates a bash completion script.\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	inputs := flag.Args()
	if len(inputs) == 0 {
		flag.Usage()
		return fmt.Errorf("at least one input file is required")
	}

	allAnnotations, err := scanInputs(inputs)
	if err != nil {
		return err
	}

	// Determine output writer.
	out := os.Stdout
	if outputFile != "" {
		f, err := os.Create(outputFile)
		if err != nil {
			return fmt.Errorf("creating output file %s: %w", outputFile, err)
		}
		defer f.Close()
		out = f
	}

	legendCols := legendColumns()

	// Legend-only mode: render the top-level help legend directly to out.
	if legendOnly {
		var standalone bytes.Buffer
		res, err := generator.Generate(&standalone, allAnnotations, generator.Options{
			ProgramName:       overrideName,
			UseSemanticGroups: semanticGroups,
			RuntimeMode:       generator.RuntimeEmbed,
			LegendColumns:     legendCols,
		})
		if err != nil {
			return fmt.Errorf("generating completion script: %w", err)
		}
		if !silent {
			if err := printTopLevelLegend(out, standalone.String(), res); err != nil {
				return fmt.Errorf("printing top-level legend: %w", err)
			}
		}
		return nil
	}

	stdoutIsTTY := outputFile == "" && isTerminal(os.Stdout)

	// When printing to stdout (non-TTY) and the shared runtime engine is already
	// loaded in the parent bash shell, omit re-printing the engine. Files written
	// via --output always embed the runtime so they remain standalone.
	runtimeMode := generator.RuntimeEmbed
	if outputFile == "" && !stdoutIsTTY && isEngineLoadedInParentShell() {
		runtimeMode = generator.RuntimeOmit
	}

	var generated bytes.Buffer
	res, err := generator.Generate(&generated, allAnnotations, generator.Options{
		ProgramName:       overrideName,
		UseSemanticGroups: semanticGroups,
		RuntimeMode:       runtimeMode,
		LegendColumns:     legendCols,
	})
	if err != nil {
		return fmt.Errorf("generating completion script: %w", err)
	}

	if !silent {
		if stdoutIsTTY {
			if _, err := io.WriteString(out, ttyUsageHint); err != nil {
				return fmt.Errorf("writing TTY usage hint: %w", err)
			}
		} else {
			if _, err := out.Write(generated.Bytes()); err != nil {
				return fmt.Errorf("writing generated completion script: %w", err)
			}
		}
	}

	if shouldInstall {
		if err := installCompletion(allAnnotations, generator.Options{
			ProgramName:       overrideName,
			UseSemanticGroups: semanticGroups,
		}); err != nil {
			return fmt.Errorf("storing generated completion script: %w", err)
		}
	}

	if !silent && !quiet {
		// Legend generation runs in a fresh child bash shell when bash is available,
		// so ensure the script it sources includes the runtime engine even if stdout omitted it.
		legendScript := generated.String()
		if runtimeMode != generator.RuntimeEmbed && hasBash() {
			var standalone bytes.Buffer
			if _, err := generator.Generate(&standalone, allAnnotations, generator.Options{
				ProgramName:       overrideName,
				UseSemanticGroups: semanticGroups,
				RuntimeMode:       generator.RuntimeEmbed,
				LegendColumns:     legendCols,
			}); err != nil {
				return fmt.Errorf("generating legend completion script: %w", err)
			}
			legendScript = standalone.String()
		}
		if err := printTopLevelLegend(os.Stderr, legendScript, res); err != nil {
			return fmt.Errorf("printing top-level legend: %w", err)
		}
	}

	return nil
}

const ttyUsageHint = `# Redirect or source sh-gen to load or store generated script output
# Examples:

# sh-gen [annotated file] > generated.comp.sh # Redirect to file
# sh-gen [annotated file] | cat # Print to terminal
# . <(sh-gen [annotated file]) # Source in current shell
`

var isTerminal = func(f *os.File) bool {
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func isEngineLoadedInParentShell() bool {
	loadedPID := strings.TrimSpace(os.Getenv("_shgen_engine_loaded"))
	if loadedPID == "" || loadedPID != strconv.Itoa(os.Getppid()) {
		return false
	}
	return generator.IsVersionSatisfied(os.Getenv("_shgen_engine_version"), generator.RuntimeVersion())
}

func scanInputs(paths []string) ([]annotation.Annotation, error) {
	var all []annotation.Annotation
	for _, root := range paths {
		info, err := os.Stat(root)
		if err != nil {
			return nil, fmt.Errorf("opening %s: %w", root, err)
		}
		if !info.IsDir() {
			anns, err := scanFile(root)
			if err != nil {
				return nil, err
			}
			all = append(all, anns...)
			continue
		}

		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if p != root {
					name := d.Name()
					if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" {
						return filepath.SkipDir
					}
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			binary, err := isBinaryFile(p)
			if err != nil || binary {
				return err
			}
			anns, err := scanFile(p)
			if err != nil {
				return err
			}
			all = append(all, anns...)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("scanning directory %s: %w", root, err)
		}
	}
	return all, nil
}

func scanFile(path string) ([]annotation.Annotation, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	defer f.Close()

	anns, err := annotation.Scan(f, path)
	if err != nil {
		return nil, fmt.Errorf("scanning %s: %w", path, err)
	}
	return anns, nil
}

func isBinaryFile(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	var buf [512]byte
	n, err := f.Read(buf[:])
	if err != nil && err != io.EOF {
		return false, err
	}
	return bytes.IndexByte(buf[:n], 0) >= 0, nil
}

func installCompletion(annotations []annotation.Annotation, opts generator.Options) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolving user home directory: %w", err)
	}

	storeDir := filepath.Join(home, ".config", "t-l3", "sh-gen")
	if err := os.MkdirAll(storeDir, 0o755); err != nil {
		return fmt.Errorf("creating store directory %s: %w", storeDir, err)
	}

	runtimePath := filepath.Join(storeDir, "sh-gen.runtime.sh")
	if err := os.WriteFile(runtimePath, []byte(generator.RuntimeScript()), 0o644); err != nil {
		return fmt.Errorf("writing shared runtime file %s: %w", runtimePath, err)
	}

	opts.RuntimeMode = generator.RuntimeSource
	opts.RuntimePath = runtimePath

	var script bytes.Buffer
	res, err := generator.Generate(&script, annotations, opts)
	if err != nil {
		return fmt.Errorf("generating install completion script: %w", err)
	}

	storePath := filepath.Join(storeDir, res.ProgramName+".comp.sh")
	if err := os.WriteFile(storePath, script.Bytes(), 0o644); err != nil {
		return fmt.Errorf("writing store file %s: %w", storePath, err)
	}

	lazyPath := filepath.Join(storeDir, res.ProgramName+".lazycomp.sh")
	lazyScript := buildLazyCompletionScript(res.ProgramName, res.CompletionFunc, storePath)
	if err := os.WriteFile(lazyPath, []byte(lazyScript), 0o644); err != nil {
		return fmt.Errorf("writing lazy store file %s: %w", lazyPath, err)
	}

	return nil
}

func buildLazyCompletionScript(program, completionFunc, completionPath string) string {
	lazyCompletionFunc := completionFunc + "_lazy"
	return fmt.Sprintf(`%s() {
	if ! declare -F %s >/dev/null; then
		source %q
	fi
	%s "$@"
}
complete -F %s %s
`, lazyCompletionFunc, completionFunc, completionPath, completionFunc, lazyCompletionFunc, program)
}

var lookPath = exec.LookPath

func hasBash() bool {
	_, err := lookPath("bash")
	return err == nil
}

func legendColumns() int {
	cols, err := strconv.Atoi(strings.TrimSpace(os.Getenv("COLUMNS")))
	if err != nil || cols <= 0 {
		return 0
	}
	return cols
}

func printTopLevelLegend(dst io.Writer, script string, res generator.Result) error {
	if res.CompletionFunc == "" || res.ProgramName == "" {
		return fmt.Errorf("missing completion binding metadata")
	}

	bashPath, err := lookPath("bash")
	if err != nil {
		// Fall back to the pre-rendered pure-Go legend when bash is unavailable
		// (e.g. inside a minimal scratch container).
		if res.TopLevelLegend == "" {
			return nil
		}
		if _, err := io.WriteString(dst, res.TopLevelLegend); err != nil {
			return fmt.Errorf("writing legend output: %w", err)
		}
		return nil
	}

	tmp, err := os.CreateTemp("", "sh-gen-completion-*.bash")
	if err != nil {
		return fmt.Errorf("creating temporary completion file: %w", err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.WriteString(script); err != nil {
		tmp.Close()
		return fmt.Errorf("writing temporary completion file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("closing temporary completion file: %w", err)
	}

	// First try with ~/.bashrc loaded at top-level scope so masqueraded external
	// completions (e.g. kubectl) are discovered. If ~/.bashrc exits early or
	// fails in non-interactive shells, fall back to a clean shell without it.
	legendOutput, err := execLegendBash(bashPath, tmpPath, res, true)
	if err != nil || len(legendOutput) == 0 {
		cleanOutput, cleanErr := execLegendBash(bashPath, tmpPath, res, false)
		if cleanErr == nil && len(cleanOutput) > 0 {
			legendOutput = cleanOutput
			err = nil
		} else if err != nil {
			return fmt.Errorf("executing generated completion function: %w: %s", err, strings.TrimSpace(string(legendOutput)))
		}
	}

	if len(legendOutput) == 0 {
		return nil
	}

	if _, err := dst.Write(legendOutput); err != nil {
		return fmt.Errorf("writing legend output: %w", err)
	}
	return nil
}

func execLegendBash(bashPath, scriptPath string, res generator.Result, loadBashrc bool) ([]byte, error) {
	var rcBlock string
	if loadBashrc {
		rcBlock = `if [[ -r "$HOME/.bashrc" ]]; then
	. "$HOME/.bashrc" &>/dev/null || true
fi
set +euo pipefail 2>/dev/null || set +eu
`
	}

	legendCommand := fmt.Sprintf(`%sif ! declare -F _get_comp_words_by_ref >/dev/null; then
	_get_comp_words_by_ref() {
		local OPTIND=1 opt no
		while getopts "n:" opt; do
			case "$opt" in
				n) no="$OPTARG" ;;
			esac
		done
		shift $((OPTIND-1))

		local _cur_ref=$1 _prev_ref=$2 _words_ref=$3 _cword_ref=$4
		local _cur="${COMP_WORDS[COMP_CWORD]}" _prev=""
		(( COMP_CWORD > 0 )) && _prev="${COMP_WORDS[COMP_CWORD-1]}"

		eval "$_cur_ref=\"\$_cur\""
		eval "$_prev_ref=\"\$_prev\""
		eval "$_words_ref=(\"\${COMP_WORDS[@]}\")"
		eval "$_cword_ref=\$COMP_CWORD"
	}
fi
unset -f _shgen_complete
source %q
COMP_LINE=%q
COMP_POINT=${#COMP_LINE}
COMP_WORDS=(%q "")
COMP_CWORD=1
COMPREPLY=()
_SHGEN_LEGEND_ONLY=1 %s`, rcBlock, scriptPath, res.ProgramName+" ", res.ProgramName, res.CompletionFunc)

	cmd := exec.Command(bashPath, "--norc", "--noprofile", "-c", legendCommand)
	return cmd.Output()
}
