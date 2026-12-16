package generator

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/t-l3/sh-gen/internal/annotation"
)

func bashCompWordsHelper() string {
	return `_get_comp_words_by_ref() {
    local OPTIND opt no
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
}`
}

func generateScriptFile(t *testing.T, anns []annotation.Annotation, opts Options) string {
	t.Helper()
	var out bytes.Buffer
	if _, err := Generate(&out, anns, opts); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	scriptPath := filepath.Join(t.TempDir(), "completion.sh")
	if err := os.WriteFile(scriptPath, out.Bytes(), 0o644); err != nil {
		t.Fatalf("writing generated script: %v", err)
	}
	return scriptPath
}

func runBashCompletion(t *testing.T, scriptPath, fn, line, words string, cword int, extraSetup string) (printed string, replies []string) {
	t.Helper()
	script := fmt.Sprintf(`
set +e
source %q
%s
COMP_LINE=%q
COMP_POINT=${#COMP_LINE}
COMP_WORDS=(%s)
COMP_CWORD=%d
COMPREPLY=()
%s
printf '__PRINT_END__\n'
printf '%%s\n' "${COMPREPLY[@]}"
`, scriptPath, extraSetup, line, words, cword, fn)

	cmd := exec.Command("bash", "--norc", "--noprofile", "-c", script)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("running bash completion failed: %v\noutput:\n%s", err, string(raw))
	}

	parts := strings.SplitN(string(raw), "__PRINT_END__\n", 2)
	if len(parts) != 2 {
		t.Fatalf("missing print sentinel in output:\n%s", string(raw))
	}
	for _, l := range strings.Split(strings.TrimSpace(parts[1]), "\n") {
		if trimmed := strings.TrimSpace(l); trimmed != "" {
			replies = append(replies, trimmed)
		}
	}
	return parts[0], replies
}

func TestGenerate_WildcardMasquerade_PrintsCommandsAndFlagsWithFlagsAfterCommands(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k", Description: "kubectl wrapper"},
		{Kind: annotation.KindWildcard, Parent: "k", Complete: "kubectl-passthrough", Masquerade: "kubectl"},
		{Kind: annotation.KindValidation, Name: "kubectl-passthrough", Script: "_k_kubectl_passthrough"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		{Kind: annotation.KindExternal, Script: `_k_kubectl_passthrough() { echo "__fallback__"; }`},
		{Kind: annotation.KindExternal, Script: `__start_kubectl() {
    local cur="${COMP_WORDS[COMP_CWORD]}"
    COMPREPLY=()
    if [[ -z "$cur" ]]; then
        COMPREPLY+=("get-clusters" "get-contexts" "--audience" "-n")
    fi
}
complete -F __start_kubectl kubectl`},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	printed, replies := runBashCompletion(t, scriptPath, "_k_completion", "k create token ", `k create token ""`, 3, "")

	if !strings.HasPrefix(printed, "\n") {
		t.Fatalf("expected printed output to start with newline, got: %q", printed)
	}
	if !strings.Contains(printed, "get-clusters") || !strings.Contains(printed, "get-contexts") {
		t.Fatalf("expected wildcard commands in output, got:\n%s", printed)
	}
	if !strings.Contains(printed, "--audience") || !strings.Contains(printed, "-n") {
		t.Fatalf("expected wildcard flags in output, got:\n%s", printed)
	}
	if strings.Index(printed, "--audience") < strings.Index(printed, "get-clusters") {
		t.Fatalf("expected wildcard flags after commands, got:\n%s", printed)
	}
	if strings.Contains(printed, "__fallback__") {
		t.Fatalf("unexpected fallback when masquerade had matches:\n%s", printed)
	}

	got := strings.Join(replies, ",")
	for _, want := range []string{"get-clusters", "get-contexts", "--audience", "-n"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in COMPREPLY, got %#v", want, replies)
		}
	}
}

func TestGenerate_WildcardPassthrough_NoOutputWhenNoFurtherCompletions(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k", Description: "kubectl wrapper"},
		{Kind: annotation.KindWildcard, Parent: "k", Complete: "kubectl-passthrough", Masquerade: "kubectl"},
		{Kind: annotation.KindValidation, Name: "kubectl-passthrough", Script: ":"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		{Kind: annotation.KindExternal, Script: `__start_kubectl() {
    local cur="${COMP_WORDS[COMP_CWORD]}"
    local prev="${COMP_WORDS[COMP_CWORD-1]}"
    COMPREPLY=()
    [[ -z "$cur" && "$prev" == "secrets" ]] && COMPREPLY+=("bootstrap-token-abcdef")
}
complete -F __start_kubectl kubectl`},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k", UseSemanticGroups: true})
	printed, replies := runBashCompletion(t, scriptPath, "_k_completion", "k get secrets bootstrap-token-abcdef ", `k get secrets bootstrap-token-abcdef ""`, 4, "")

	if strings.TrimSpace(printed) != "" {
		t.Fatalf("expected no printed output, got %q", printed)
	}
	if len(replies) != 0 {
		t.Fatalf("expected empty COMPREPLY, got %#v", replies)
	}
}

func TestGenerate_WildcardMasquerade_PreservesDirectoryTokenForFileCompletion(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindWildcard, Parent: "k", Complete: "kubectl-passthrough", Masquerade: "kubectl"},
		{Kind: annotation.KindValidation, Name: "kubectl-passthrough", Script: ":"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		{Kind: annotation.KindExternal, Script: `__start_kubectl() {
    local cur="${COMP_WORDS[COMP_CWORD]}"
    local token_from_line="${COMP_LINE:0:COMP_POINT}"
    token_from_line="${token_from_line##* }"
    COMPREPLY=()
    if [[ "$cur" == ".dev/" && "$token_from_line" == ".dev/" ]]; then
        COMPREPLY+=(".dev/data")
    else
        COMPREPLY+=("__BAD_CUR__:$cur" "__BAD_LINE_TOKEN__:$token_from_line")
    fi
}
complete -F __start_kubectl kubectl`},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	_, replies := runBashCompletion(t, scriptPath, "_k_completion", "k apply -f .dev/", `k apply -f .dev/`, 3, "")

	if len(replies) != 1 || replies[0] != ".dev/data" {
		t.Fatalf("expected delegated completion to receive .dev/ intact, got %#v", replies)
	}
}

func TestGenerate_WildcardFallbackStdout_IsCapturedAndPrintedInColumns(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindWildcard, Parent: "k", Complete: "kubectl-passthrough"},
		{Kind: annotation.KindValidation, Name: "kubectl-passthrough", Script: `printf '%s\n' pods services namespaces`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	printed, replies := runBashCompletion(t, scriptPath, "_k_completion", "k ", `k ""`, 1, "export COLUMNS=120")

	for _, want := range []string{"pods", "services", "namespaces"} {
		if !strings.Contains(printed, want) {
			t.Fatalf("expected %q in printed output, got:\n%s", want, printed)
		}
		if !strings.Contains(strings.Join(replies, ","), want) {
			t.Fatalf("expected %q in COMPREPLY, got %#v", want, replies)
		}
	}
}

func TestGenerate_ComputesMaxOptWidthFromLongestDisplayLabel(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindModule, Parent: "k", Name: "cluster-contexts"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "very-long-command-name"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "get"},
		{Kind: annotation.KindArgument, Parent: "get", Name: "--output-format", Alternate: "-o"},
		{Kind: annotation.KindArgument, Parent: "get", Name: "--namespace-override", Alternate: "-n"},
	}

	var out bytes.Buffer
	if _, err := Generate(&out, anns, Options{ProgramName: "k"}); err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if !strings.Contains(out.String(), `_shgen_complete '_K' 0 26 _k_node`) {
		t.Fatalf("expected max_opt_width 26 (len(\"--namespace-override, -n\")+2) in _shgen_complete call, got:\n%s", out.String())
	}
}

func TestGenerate_ArgumentsWithAlternate_MatchIndependentlyAndPrintOnce(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "get", Description: "get resources"},
		{Kind: annotation.KindArgument, Parent: "get", Name: "--output", Alternate: "-o", Description: "Output format"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

	printedLong, repliesLong := runBashCompletion(t, scriptPath, "_k_completion", "k get --o", "k get --o", 2, "")
	if strings.Count(printedLong, "--output, -o") != 1 {
		t.Fatalf("expected long-form match to print once, got:\n%s", printedLong)
	}
	if len(repliesLong) != 1 || repliesLong[0] != "--output" {
		t.Fatalf("expected only --output in COMPREPLY, got %#v", repliesLong)
	}

	printedShort, repliesShort := runBashCompletion(t, scriptPath, "_k_completion", "k get -o", "k get -o", 2, "")
	if strings.Count(printedShort, "--output, -o") != 1 {
		t.Fatalf("expected short-form match to print once, got:\n%s", printedShort)
	}
	if len(repliesShort) != 1 || repliesShort[0] != "-o" {
		t.Fatalf("expected only -o in COMPREPLY, got %#v", repliesShort)
	}
}

func TestGenerate_DeterministicOutputAcrossValidationOrder(t *testing.T) {
	makeAnns := func(valOrder []string) []annotation.Annotation {
		anns := []annotation.Annotation{
			{Kind: annotation.KindModule, Name: "k", Description: "root"},
			{Kind: annotation.KindCommand, Parent: "k", Name: "get", Description: "get resources", Complete: "targets"},
		}
		for _, name := range valOrder {
			anns = append(anns, annotation.Annotation{
				Kind:   annotation.KindValidation,
				Name:   name,
				Script: fmt.Sprintf(`echo "%s-value"`, name),
			})
		}
		return anns
	}

	var outA, outB bytes.Buffer
	if _, err := Generate(&outA, makeAnns([]string{"zeta", "alpha", "targets"}), Options{ProgramName: "k"}); err != nil {
		t.Fatalf("Generate(A) error = %v", err)
	}
	if _, err := Generate(&outB, makeAnns([]string{"targets", "zeta", "alpha"}), Options{ProgramName: "k"}); err != nil {
		t.Fatalf("Generate(B) error = %v", err)
	}
	if outA.String() != outB.String() {
		t.Fatalf("expected deterministic output regardless of validation declaration order")
	}
}

func TestGenerate_ProgramNameSelection(t *testing.T) {
	re := regexp.MustCompile(`(?m)^complete -F _([a-zA-Z0-9_]+)_completion ([a-zA-Z0-9_\-]+)$`)

	t.Run("first module name", func(t *testing.T) {
		anns := []annotation.Annotation{
			{Kind: annotation.KindModule, Name: "beta", Description: "beta root"},
			{Kind: annotation.KindModule, Name: "alpha", Description: "alpha root"},
		}
		var out bytes.Buffer
		res, err := Generate(&out, anns, Options{})
		if err != nil {
			t.Fatalf("Generate() error = %v", err)
		}
		if res.ProgramName != "beta" || res.CompletionFunc != "_beta_completion" {
			t.Fatalf("unexpected Result: %#v", res)
		}
		m := re.FindStringSubmatch(out.String())
		if len(m) != 3 || m[2] != "beta" {
			t.Fatalf("expected program name 'beta', got %#v", m)
		}
	})

	t.Run("override program name preserves root commands", func(t *testing.T) {
		anns := []annotation.Annotation{
			{Kind: annotation.KindModule, Name: "orig", Description: "original root"},
			{Kind: annotation.KindCommand, Parent: "orig", Name: "deploy", Description: "deploy app"},
		}
		var out bytes.Buffer
		res, err := Generate(&out, anns, Options{ProgramName: "custom"})
		if err != nil {
			t.Fatalf("Generate() error = %v", err)
		}
		if res.ProgramName != "custom" || res.CompletionFunc != "_custom_completion" {
			t.Fatalf("unexpected Result: %#v", res)
		}
		script := out.String()
		m := re.FindStringSubmatch(script)
		if len(m) != 3 || m[2] != "custom" {
			t.Fatalf("expected overridden program name 'custom', got %#v", m)
		}
		if !strings.Contains(script, "'deploy|deploy app'") {
			t.Fatalf("expected commands from original root module to be preserved under override:\n%s", script)
		}
	})
}

func TestGenerate_ValidationWithoutName_ReturnsError(t *testing.T) {
	anns := []annotation.Annotation{{Kind: annotation.KindValidation, Script: `echo nope`}}
	var out bytes.Buffer
	if _, err := Generate(&out, anns, Options{ProgramName: "k"}); err == nil {
		t.Fatalf("expected error for validation without name")
	}
}

func TestGenerate_RuntimeModes(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "mini", Description: "minimal tool"},
		{Kind: annotation.KindArgument, Parent: "mini", Name: "--verbose", Alternate: "-v", Description: "verbose output"},
	}

	t.Run("embed includes runtime engine and PID export", func(t *testing.T) {
		var out bytes.Buffer
		if _, err := Generate(&out, anns, Options{ProgramName: "mini", RuntimeMode: RuntimeEmbed}); err != nil {
			t.Fatalf("Generate() error = %v", err)
		}
		script := out.String()
		if !strings.Contains(script, "_shgen_complete()") || !strings.Contains(script, `export _shgen_engine_loaded="$$"`) {
			t.Fatalf("expected embedded runtime engine and PID export:\n%s", script)
		}
		for _, unwanted := range []string{"# --- Validations", "# --- External helpers"} {
			if strings.Contains(script, unwanted) {
				t.Fatalf("expected unused section %q to be omitted:\n%s", unwanted, script)
			}
		}
	})

	t.Run("source references external runtime file", func(t *testing.T) {
		var out bytes.Buffer
		if _, err := Generate(&out, anns, Options{ProgramName: "mini", RuntimeMode: RuntimeSource, RuntimePath: "/tmp/sh-gen.runtime.sh"}); err != nil {
			t.Fatalf("Generate() error = %v", err)
		}
		script := out.String()
		if strings.Contains(script, "_shgen_complete()") {
			t.Fatalf("did not expect embedded runtime in RuntimeSource mode:\n%s", script)
		}
		if !strings.Contains(script, `source '/tmp/sh-gen.runtime.sh'`) {
			t.Fatalf("expected source directive for runtime file:\n%s", script)
		}
	})

	t.Run("omit skips runtime engine", func(t *testing.T) {
		var out bytes.Buffer
		if _, err := Generate(&out, anns, Options{ProgramName: "mini", RuntimeMode: RuntimeOmit}); err != nil {
			t.Fatalf("Generate() error = %v", err)
		}
		script := out.String()
		if strings.Contains(script, "_shgen_complete()") || strings.Contains(script, "source ") {
			t.Fatalf("did not expect runtime engine or source in RuntimeOmit mode:\n%s", script)
		}
	})
}

func TestGenerate_PathQualifiedParents_DisambiguateDuplicateNames(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "cli", Description: "root"},
		{Kind: annotation.KindModule, Parent: "cli", Name: "secret", Description: "secret ops"},
		{Kind: annotation.KindCommand, Parent: "secret", Name: "list", Description: "list secrets"},
		{Kind: annotation.KindArgument, Parent: "secret/list", Name: "--reveal", Description: "reveal values"},
		{Kind: annotation.KindModule, Parent: "cli", Name: "node", Description: "node ops"},
		{Kind: annotation.KindCommand, Parent: "node", Name: "list", Description: "list nodes"},
		{Kind: annotation.KindArgument, Parent: "node/list", Name: "--wide", Description: "wide output"},
		// Also test duplicate nested module names: prod/db/migrate vs dev/db/migrate.
		{Kind: annotation.KindModule, Parent: "cli", Name: "prod", Description: "prod env"},
		{Kind: annotation.KindModule, Parent: "prod", Name: "db", Description: "prod db"},
		{Kind: annotation.KindCommand, Parent: "prod/db", Name: "migrate", Description: "migrate prod"},
		{Kind: annotation.KindArgument, Parent: "prod/db/migrate", Name: "--confirm", Description: "confirm prod"},
		{Kind: annotation.KindModule, Parent: "cli", Name: "dev", Description: "dev env"},
		{Kind: annotation.KindModule, Parent: "dev", Name: "db", Description: "dev db"},
		{Kind: annotation.KindCommand, Parent: "dev/db", Name: "migrate", Description: "migrate dev"},
		{Kind: annotation.KindArgument, Parent: "dev/db/migrate", Name: "--seed", Description: "seed dev"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "cli"})

	_, secretList := runBashCompletion(t, scriptPath, "_cli_completion", "cli secret list ", `cli secret list ""`, 3, "")
	if len(secretList) != 1 || secretList[0] != "--reveal" {
		t.Fatalf("expected only --reveal under `cli secret list`, got %#v", secretList)
	}

	_, nodeList := runBashCompletion(t, scriptPath, "_cli_completion", "cli node list ", `cli node list ""`, 3, "")
	if len(nodeList) != 1 || nodeList[0] != "--wide" {
		t.Fatalf("expected only --wide under `cli node list`, got %#v", nodeList)
	}

	_, prodMigrate := runBashCompletion(t, scriptPath, "_cli_completion", "cli prod db migrate ", `cli prod db migrate ""`, 4, "")
	if len(prodMigrate) != 1 || prodMigrate[0] != "--confirm" {
		t.Fatalf("expected only --confirm under `cli prod db migrate`, got %#v", prodMigrate)
	}

	_, devMigrate := runBashCompletion(t, scriptPath, "_cli_completion", "cli dev db migrate ", `cli dev db migrate ""`, 4, "")
	if len(devMigrate) != 1 || devMigrate[0] != "--seed" {
		t.Fatalf("expected only --seed under `cli dev db migrate`, got %#v", devMigrate)
	}
}

func TestGenerate_FileCompletion_PreservesSpacesInFilenames(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindArgument, Parent: "k", Name: "--file", Complete: "file"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "my spaced file.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("creating spaced test file: %v", err)
	}

	_, replies := runBashCompletion(t, scriptPath, "_k_completion", "k --file my", `k --file my`, 2, fmt.Sprintf("cd %q", workDir))
	if len(replies) != 1 || replies[0] != "my spaced file.txt" {
		t.Fatalf("expected single space-preserving reply 'my spaced file.txt', got %#v", replies)
	}
}

func TestGenerate_WildcardMasquerade_LegendShowsPassthroughName(t *testing.T) {
	t.Run("with masquerade shows passthrough CLI name", func(t *testing.T) {
		anns := []annotation.Annotation{
			{Kind: annotation.KindModule, Name: "k", Description: "kubectl wrapper"},
			{Kind: annotation.KindCommand, Parent: "k", Name: "ns", Description: "switch namespace"},
			{Kind: annotation.KindWildcard, Parent: "k", Complete: "kubectl-passthrough", Masquerade: "kubectl"},
			{Kind: annotation.KindValidation, Name: "kubectl-passthrough", Script: ":"},
			{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
			{Kind: annotation.KindExternal, Script: `__start_kubectl() { COMPREPLY=(apply get pods); }
complete -F __start_kubectl kubectl`},
		}

		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k", UseSemanticGroups: true})
		printed, _ := runBashCompletion(t, scriptPath, "_k_completion", "k ", `k ""`, 1, "")

		if !strings.Contains(printed, "Completion for kubectl:") {
			t.Fatalf("expected 'Completion for kubectl:' header, got:\n%s", printed)
		}
		if strings.Contains(printed, "Additional completion:") {
			t.Fatalf("did not expect generic 'Additional completion:' header when masquerade is set, got:\n%s", printed)
		}
	})

	t.Run("without masquerade falls back to Additional completion", func(t *testing.T) {
		anns := []annotation.Annotation{
			{Kind: annotation.KindModule, Name: "k", Description: "wrapper"},
			{Kind: annotation.KindWildcard, Parent: "k", Complete: "extra"},
			{Kind: annotation.KindValidation, Name: "extra", Script: `printf '%s\n' foo bar`},
			{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		}

		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k", UseSemanticGroups: true})
		printed, _ := runBashCompletion(t, scriptPath, "_k_completion", "k ", `k ""`, 1, "")

		if !strings.Contains(printed, "Additional completion:") {
			t.Fatalf("expected fallback 'Additional completion:' header when masquerade is unset, got:\n%s", printed)
		}
	})
}

func TestGenerate_SharedHelpers_CoexistAcrossMultipleScripts(t *testing.T) {
	scriptA := generateScriptFile(t, []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "tool-a", Description: "first tool"},
		{Kind: annotation.KindCommand, Parent: "tool-a", Name: "alpha", Description: "run alpha"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}, Options{ProgramName: "tool-a", UseSemanticGroups: true})

	scriptB := generateScriptFile(t, []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "tool-b", Description: "second tool"},
		{Kind: annotation.KindCommand, Parent: "tool-b", Name: "beta", Description: "run beta"},
	}, Options{ProgramName: "tool-b", UseSemanticGroups: false})

	script := fmt.Sprintf(`
source %q
source %q
# Verify shared helpers are generic _shgen_* names, not per-program copies.
declare -F _shgen_print_columns >/dev/null || { echo "MISSING_GENERIC_HELPER"; exit 1; }
declare -F _tool_a_print_columns >/dev/null && { echo "UNEXPECTED_PER_PROG_HELPER_A"; exit 1; }
declare -F _tool_b_print_columns >/dev/null && { echo "UNEXPECTED_PER_PROG_HELPER_B"; exit 1; }

COMP_LINE="tool-a " COMP_POINT=7 COMP_WORDS=(tool-a "") COMP_CWORD=1 COMPREPLY=()
_tool_a_completion
printf '__SEP__\n'
COMP_LINE="tool-b " COMP_POINT=7 COMP_WORDS=(tool-b "") COMP_CWORD=1 COMPREPLY=()
_tool_b_completion
`, scriptA, scriptB)

	cmd := exec.Command("bash", "--norc", "--noprofile", "-c", script)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("running multi-script bash check failed: %v\n%s", err, string(raw))
	}

	parts := strings.SplitN(string(raw), "__SEP__\n", 2)
	if len(parts) != 2 {
		t.Fatalf("missing separator in output:\n%s", string(raw))
	}
	if !strings.Contains(parts[0], "Available commands:") || !strings.Contains(parts[0], "alpha") {
		t.Fatalf("expected tool-a to show grouped commands, got:\n%s", parts[0])
	}
	if strings.Contains(parts[1], "Available commands:") || !strings.Contains(parts[1], "beta") {
		t.Fatalf("expected tool-b to show ungrouped commands, got:\n%s", parts[1])
	}
}

func TestGenerate_LocalSemanticGroups_RenderHeadersAndColumns(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k", Description: "wrapper"},
		{Kind: annotation.KindModule, Parent: "k", Name: "ctx", Description: "contexts"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "get", Description: "get resources"},
		{Kind: annotation.KindArgument, Parent: "k", Name: "--namespace", Alternate: "-n", Description: "namespace"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k", UseSemanticGroups: true})
	printed, replies := runBashCompletion(t, scriptPath, "_k_completion", "k ", `k ""`, 1, "export COLUMNS=120")

	for _, want := range []string{"k - wrapper", "Available modules:", "ctx", "Available commands:", "get", "Available arguments:", "--namespace, -n"} {
		if !strings.Contains(printed, want) {
			t.Fatalf("expected %q in legend output, got:\n%s", want, printed)
		}
	}
	got := strings.Join(replies, ",")
	for _, want := range []string{"ctx", "get", "--namespace", "-n"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in COMPREPLY, got %#v", want, replies)
		}
	}
}

func TestGenerate_RepeatableArguments_AffectSuggestionVisibility(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "get"},
		{Kind: annotation.KindArgument, Parent: "get", Name: "--namespace", Alternate: "-n", Description: "namespace", Repeatable: false},
		{Kind: annotation.KindArgument, Parent: "get", Name: "--label", Alternate: "-l", Description: "label selector", Repeatable: true},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

	_, nonRepeat := runBashCompletion(t, scriptPath, "_k_completion", "k get --namespace dev --n", "k get --namespace dev --n", 4, "")
	for _, c := range nonRepeat {
		if c == "--namespace" || c == "-n" {
			t.Fatalf("expected non-repeatable --namespace/-n to be suppressed, got %#v", nonRepeat)
		}
	}

	_, repeatable := runBashCompletion(t, scriptPath, "_k_completion", "k get --label app=demo --l", "k get --label app=demo --l", 4, "")
	if len(repeatable) != 1 || repeatable[0] != "--label" {
		t.Fatalf("expected repeatable --label to remain suggested, got %#v", repeatable)
	}
}

func TestGenerate_ValidationContextVariables_UseProgramNamePrefixAndStayLocal(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "dev"},
		{Kind: annotation.KindCommand, Parent: "dev", Name: "secret"},
		{Kind: annotation.KindArgument, Parent: "secret", Name: "--namespace", Alternate: "-n", Complete: "none"},
		{Kind: annotation.KindArgument, Parent: "secret", Name: "secret", Position: 1},
		{Kind: annotation.KindArgument, Parent: "secret", Name: "--key", Alternate: "-k", Complete: "ctx-check"},
		{Kind: annotation.KindValidation, Name: "ctx-check", Script: `printf 'ns=%s\ncom=%s\narg1=%s\npos=%s\n' "$_DEV_ARG_NAMESPACE" "$_DEV_COM_SECRET" "$_DEV_COM_ARG1" "$_DEV_ARG_SECRET"`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "dev"})

	// Verify variables are visible inside validation AND do not leak to caller scope afterwards.
	script := fmt.Sprintf(`
source %q
COMP_LINE="dev secret mysec -n prod --key "
COMP_POINT=${#COMP_LINE}
COMP_WORDS=(dev secret mysec -n prod --key "")
COMP_CWORD=6
COMPREPLY=()
_dev_completion
printf 'REPLIES:%%s\n' "${COMPREPLY[*]}"
printf 'LEAK:ns=%%s,com=%%s,arg1=%%s,pos=%%s\n' "${_DEV_ARG_NAMESPACE:-}" "${_DEV_COM_SECRET:-}" "${_DEV_COM_ARG1:-}" "${_DEV_ARG_SECRET:-}"
`, scriptPath)

	cmd := exec.Command("bash", "--norc", "--noprofile", "-c", script)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash execution failed: %v\n%s", err, string(raw))
	}
	out := string(raw)
	for _, want := range []string{"ns=prod", "com=secret", "arg1=mysec", "pos=mysec"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in validation replies, got:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "LEAK:ns=,com=,arg1=,pos=") {
		t.Fatalf("expected context variables to stay local and not leak globally, got:\n%s", out)
	}
}

func TestGenerate_DescriptionsWithSpecialCharsAreSafelyQuoted(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k", Description: `Tool with $HOME, "quotes", 'single', and | pipe`},
		{Kind: annotation.KindCommand, Parent: "k", Name: "run", Description: `Runs $(whoami) | safe 'desc'`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	printed, replies := runBashCompletion(t, scriptPath, "_k_completion", "k ", `k ""`, 1, "")

	if !strings.Contains(printed, `Tool with $HOME, "quotes", 'single', and | pipe`) {
		t.Fatalf("expected literal module description without shell expansion, got:\n%s", printed)
	}
	if !strings.Contains(printed, `Runs $(whoami) | safe 'desc'`) {
		t.Fatalf("expected literal command description without shell expansion, got:\n%s", printed)
	}
	if len(replies) != 1 || replies[0] != "run" {
		t.Fatalf("expected command 'run' in replies, got %#v", replies)
	}
}

// Keep strconv imported in case helper extensions need it; check syntax via bash -n.
func TestGenerate_EndToEnd_DevExamplesPassBashSyntaxAndCompletion(t *testing.T) {
	files := []struct {
		path    string
		prog    string
		line    string
		words   string
		cword   int
		wantSub string
	}{
		{
			path:    filepath.Join("..", "..", ".dev", "k"),
			prog:    "k",
			line:    "k ",
			words:   `k ""`,
			cword:   1,
			wantSub: "secret",
		},
		{
			path:    filepath.Join("..", "..", ".dev", "example.txt"),
			prog:    "sh-gen-test",
			line:    "sh-gen-test deploy --tag ",
			words:   `sh-gen-test deploy --tag ""`,
			cword:   3,
			wantSub: "latest",
		},
		{
			path:    filepath.Join("..", "..", ".dev", "cd-search.sh"),
			prog:    "cd-search",
			line:    "cd-search /tm",
			words:   `cd-search /tm`,
			cword:   1,
			wantSub: "/tmp/",
		},
		{
			path:    filepath.Join("..", "..", "main.go"),
			prog:    "sh-gen",
			line:    "sh-gen --",
			words:   `sh-gen --`,
			cword:   1,
			wantSub: "--output",
		},
	}

	for _, tc := range files {
		t.Run(tc.prog, func(t *testing.T) {
			f, err := os.Open(tc.path)
			if err != nil {
				t.Fatalf("opening %s: %v", tc.path, err)
			}
			anns, err := annotation.Scan(f, tc.path)
			f.Close()
			if err != nil {
				t.Fatalf("scanning %s: %v", tc.path, err)
			}
			anns = append(anns, annotation.Annotation{Kind: annotation.KindExternal, Script: bashCompWordsHelper()})

			scriptPath := generateScriptFile(t, anns, Options{UseSemanticGroups: true})

			// Syntax check with bash -n.
			if out, err := exec.Command("bash", "-n", scriptPath).CombinedOutput(); err != nil {
				t.Fatalf("bash -n failed for %s: %v\n%s", tc.prog, err, string(out))
			}

			fn := "_" + sanitizeIdent(tc.prog) + "_completion"
			_, replies := runBashCompletion(t, scriptPath, fn, tc.line, tc.words, tc.cword, "")
			if !strings.Contains(strings.Join(replies, ","), tc.wantSub) {
				t.Fatalf("expected %q in replies for %s (cword %s), got %#v", tc.wantSub, tc.prog, strconv.Itoa(tc.cword), replies)
			}
		})
	}
}
