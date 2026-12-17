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
	return runBashCompletionAtPoint(t, scriptPath, fn, line, len(line), words, cword, extraSetup)
}

func runBashCompletionAtPoint(t *testing.T, scriptPath, fn, line string, point int, words string, cword int, extraSetup string) (printed string, replies []string) {
	t.Helper()
	quotedLine := "'" + strings.ReplaceAll(line, "'", `'\''`) + "'"
	script := fmt.Sprintf(`
set +e
source %q
%s
COMP_LINE=%s
COMP_POINT=%d
COMP_WORDS=(%s)
COMP_CWORD=%d
COMPREPLY=()
%s
printf '__PRINT_END__\n'
printf '%%s\n' "${COMPREPLY[@]}"
`, scriptPath, extraSetup, quotedLine, point, words, cword, fn)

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

func TestGenerate_WildcardMasquerade_PreservesMidLineCursorPosition(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindWildcard, Parent: "k", Complete: "kubectl-passthrough", Masquerade: "kubectl"},
		{Kind: annotation.KindValidation, Name: "kubectl-passthrough", Script: ":"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		{Kind: annotation.KindExternal, Script: `__start_kubectl() {
    local prefix="${COMP_LINE:0:COMP_POINT}"
    local cur="${COMP_WORDS[COMP_CWORD]}"
    COMPREPLY=()
    if [[ "$prefix" == "kubectl get secret -n ku" && "$cur" == "ku" && $COMP_CWORD -eq 4 ]]; then
        COMPREPLY+=("kube-public" "kube-system")
    elif [[ "$prefix" == "kubectl get secret -n " && $COMP_CWORD -eq 4 ]]; then
        COMPREPLY+=("default" "kube-public" "kube-system")
    else
        COMPREPLY+=("__BAD_PREFIX__:$prefix" "__BAD_CUR__:$cur" "__BAD_CWORD__:$COMP_CWORD")
    fi
}
complete -F __start_kubectl kubectl`},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

	t.Run("mid-line partial token preserves COMP_POINT before trailing args", func(t *testing.T) {
		line := "k get secret -n ku test"
		point := len("k get secret -n ku")
		_, replies := runBashCompletionAtPoint(t, scriptPath, "_k_completion", line, point, `k get secret -n ku test`, 4, "")
		if strings.Join(replies, ",") != "kube-public,kube-system" {
			t.Fatalf("expected namespace completions at mid-line cursor, got %#v", replies)
		}
	})

	t.Run("mid-line empty word before trailing args preserves COMP_POINT", func(t *testing.T) {
		line := "k get secret -n test"
		point := len("k get secret -n ")
		_, replies := runBashCompletionAtPoint(t, scriptPath, "_k_completion", line, point, `k get secret -n test`, 4, "")
		if strings.Join(replies, ",") != "default,kube-public,kube-system" {
			t.Fatalf("expected namespace completions on empty mid-line slot, got %#v", replies)
		}
	})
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
	if !strings.Contains(out.String(), `_shgen_complete --spec=2 '_K' 0 26 _k_node`) {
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
		if !strings.Contains(script, "'deploy||deploy app'") {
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

func TestIsVersionSatisfied(t *testing.T) {
	cases := []struct {
		loaded string
		target string
		want   bool
	}{
		{"", "v1.0.0", false},
		{"v1.0.0", "v1.0.0", true},
		{"v1.0.1", "v1.0.0", true},
		{"v1.0.10", "v1.0.9", true},
		{"v1.0.9", "v1.0.10", false},
		{"v1.1.0", "v1.0.9", true},
		{"v1.0.9", "v1.1.0", false},
		{"v2.0.0", "v1.9.9", true},
		{"v1.9.9", "v2.0.0", false},
		{"dev+aaaa1111", "dev+aaaa1111", true},
		{"dev+aaaa1111", "dev+bbbb2222", false},
		{"dev+aaaa1111", "v1.0.0", false},
		{"v1.0.0", "dev+aaaa1111", false},
		{"invalid", "v1.0.0", false},
	}
	for _, tc := range cases {
		if got := IsVersionSatisfied(tc.loaded, tc.target); got != tc.want {
			t.Errorf("IsVersionSatisfied(%q, %q) = %v, want %v", tc.loaded, tc.target, got, tc.want)
		}
	}
}

func TestGenerate_RuntimeVersionGuard_BashBehavior(t *testing.T) {
	origVersion := Version
	t.Cleanup(func() { Version = origVersion })

	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "mini"},
	}

	writeVersioned := func(ver string) string {
		Version = ver
		return generateScriptFile(t, anns, Options{ProgramName: "mini", RuntimeMode: RuntimeEmbed})
	}

	s100 := writeVersioned("v1.0.0")
	s109 := writeVersioned("v1.0.9")
	s1010 := writeVersioned("v1.0.10")
	s200 := writeVersioned("v2.0.0")
	sDev1 := writeVersioned("dev+11111111")
	sDev2 := writeVersioned("dev+22222222")

	runBash := func(script string) string {
		t.Helper()
		cmd := exec.Command("bash", "--norc", "--noprofile", "-u", "-c", script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash failed: %v\noutput:\n%s", err, string(out))
		}
		return strings.TrimSpace(string(out))
	}

	t.Run("upgrades pre-versioned runtime", func(t *testing.T) {
		got := runBash(fmt.Sprintf(`
_shgen_complete() { echo "OLD"; }
source %q
printf "%%s|%%s" "$_shgen_engine_version" "$(declare -f _shgen_complete | grep -c OLD || true)"
`, s100))
		if got != "v1.0.0|0" {
			t.Fatalf("got %q, want %q", got, "v1.0.0|0")
		}
	})

	t.Run("upgrades older semver including multi-digit patch", func(t *testing.T) {
		got := runBash(fmt.Sprintf(`
source %q
_shgen_complete() { echo "MARKER_109"; }
source %q
printf "%%s|%%s" "$_shgen_engine_version" "$(declare -f _shgen_complete | grep -c MARKER_109 || true)"
`, s109, s1010))
		if got != "v1.0.10|0" {
			t.Fatalf("got %q, want %q", got, "v1.0.10|0")
		}
	})

	t.Run("does not downgrade newer semver", func(t *testing.T) {
		got := runBash(fmt.Sprintf(`
source %q
_shgen_complete() { echo "MARKER_200"; }
source %q
printf "%%s|%%s" "$_shgen_engine_version" "$(declare -f _shgen_complete | grep -c MARKER_200 || true)"
`, s200, s100))
		if got != "v2.0.0|1" {
			t.Fatalf("got %q, want %q", got, "v2.0.0|1")
		}
	})

	t.Run("skips reload when same version is already loaded", func(t *testing.T) {
		got := runBash(fmt.Sprintf(`
source %q
_shgen_complete() { echo "MARKER_SAME"; }
source %q
printf "%%s|%%s" "$_shgen_engine_version" "$(declare -f _shgen_complete | grep -c MARKER_SAME || true)"
`, s1010, s1010))
		if got != "v1.0.10|1" {
			t.Fatalf("got %q, want %q", got, "v1.0.10|1")
		}
	})

	t.Run("reloads in place for different dev hashes", func(t *testing.T) {
		got := runBash(fmt.Sprintf(`
source %q
_shgen_complete() { echo "MARKER_DEV1"; }
source %q
printf "%%s|%%s" "$_shgen_engine_version" "$(declare -f _shgen_complete | grep -c MARKER_DEV1 || true)"
`, sDev1, sDev2))
		if got != "dev+22222222|0" {
			t.Fatalf("got %q, want %q", got, "dev+22222222|0")
		}
	})
}

func TestGenerate_InteractiveLegend_FlushAndClearHooks(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "mini"},
	}
	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "mini", RuntimeMode: RuntimeEmbed})

	runBash := func(body string) string {
		t.Helper()
		cmd := exec.Command("bash", "--norc", "--noprofile", "-c", body)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash failed: %v\noutput:\n%s", err, string(out))
		}
		return string(out)
	}

	t.Run("line width expands 8-column tab stops", func(t *testing.T) {
		out := strings.TrimSpace(runBash(fmt.Sprintf(`
source %q
_shgen_line_width "plain" w1
_shgen_line_width $'  [tab]\tShow contextual help' w2
_shgen_line_width $'12345678\tx' w3
printf '%%d|%%d|%%d' "$w1" "$w2" "$w3"
`, scriptPath)))
		if out != "5|28|17" {
			t.Fatalf("got widths %q, want %q", out, "5|28|17")
		}
	})

	t.Run("flush renders inline below prompt without padding by default and without touching PS0", func(t *testing.T) {
		out := runBash(fmt.Sprintf(`
unset SHGEN_LEGEND_PADDING
source %q
PS0="[USER_PS0]"
COMP_LINE="mini "
COLUMNS=40
LINES=10
legend_buf=$'\nline1\n12345678901234567890123456789012345678901\nline3\n'
_shgen_flush_legend
printf '|ACTIVE=%%d|PS0=%%s|HOOKS=%%d' "$_shgen_legend_active" "$PS0" "$_shgen_hooks_installed"
unset COMP_LINE
printf '|AFTER_CMD_ACTIVE=%%d' "$_shgen_legend_active"
`, scriptPath))
		// line1 (1 row) + 41-char line at 40 cols (2 rows) + line3 (1 row) = 4 rows.
		if !strings.Contains(out, "\n\x1b[Jline1\n") {
			t.Fatalf("expected inline erase-below directly followed by first line by default, got: %q", out)
		}
		if !strings.Contains(out, "\x1b[4A\r") {
			t.Fatalf("expected cursor-up 4 rows accounting for wrapped line, got: %q", out)
		}
		if !strings.Contains(out, "|ACTIVE=1|PS0=[USER_PS0]|HOOKS=1") {
			t.Fatalf("expected active inline legend, untouched PS0, and temporary hooks installed, got: %q", out)
		}
		if !strings.Contains(out, "\x1b[J|AFTER_CMD_ACTIVE=0") {
			t.Fatalf("expected DEBUG trap to clear legend right before user command after COMP_LINE ends, got: %q", out)
		}
	})

	t.Run("flush adds optional blank buffer row when SHGEN_LEGEND_PADDING is enabled and spare height exists", func(t *testing.T) {
		out := runBash(fmt.Sprintf(`
source %q
SHGEN_LEGEND_PADDING=1
COMP_LINE="mini "
COLUMNS=40
LINES=10
legend_buf=$'\nline1\n12345678901234567890123456789012345678901\nline3\n'
_shgen_flush_legend
printf '|ACTIVE=%%d' "$_shgen_legend_active"
`, scriptPath))
		// 4 content rows + 1 blank buffer row = 5 rows total.
		if !strings.Contains(out, "\n\x1b[J\nline1\n") {
			t.Fatalf("expected inline erase-below followed by blank buffer row, got: %q", out)
		}
		if !strings.Contains(out, "\x1b[5A\r") {
			t.Fatalf("expected cursor-up 5 rows (4 content + 1 blank buffer row), got: %q", out)
		}
		if !strings.Contains(out, "|ACTIVE=1") {
			t.Fatalf("expected active inline legend, got: %q", out)
		}
	})

	t.Run("flush omits optional blank buffer row when legend fills exact max height", func(t *testing.T) {
		out := runBash(fmt.Sprintf(`
source %q
SHGEN_LEGEND_PADDING=1
COMP_LINE="mini "
COLUMNS=80
LINES=6
legend_buf=$'\nline1\nline2\nline3\nline4\n'
_shgen_flush_legend
printf '|ACTIVE=%%d' "$_shgen_legend_active"
`, scriptPath))
		// LINES=6 -> max_rows=4, total_rows=4 (no spare height): no blank buffer row and no truncation.
		if !strings.Contains(out, "\n\x1b[Jline1\nline2\nline3\nline4\x1b[4A\r") {
			t.Fatalf("expected exact-fit legend without blank buffer row and 4-row cursor-up, got: %q", out)
		}
		if !strings.Contains(out, "|ACTIVE=1") {
			t.Fatalf("expected active inline legend, got: %q", out)
		}
	})

	t.Run("flush truncates oversized legend on first tab without blank buffer row and expands full on second tab", func(t *testing.T) {
		out := runBash(fmt.Sprintf(`
source %q
SHGEN_LEGEND_PADDING=1
COMP_LINE="mini "
COMP_POINT=5
COLUMNS=80
LINES=6
legend_buf=$'\nline1\nline2\nline3\nline4\nline5\nline6\n'

# First tab: truncates to LINES-2 (4 rows: 3 content + 1 footer) and stays inline.
_shgen_flush_legend
printf '|T1_ACTIVE=%%d|T1_KEY=%%s|' "$_shgen_legend_active" "${_shgen_trunc_key-UNSET}"

# Second tab at same COMP_LINE:COMP_POINT: expands full legend and switches to scrollable fallback.
_shgen_flush_legend
printf '|T2_ACTIVE=%%d|T2_KEY=%%s' "$_shgen_legend_active" "${_shgen_trunc_key-UNSET}"
`, scriptPath))
		if !strings.Contains(out, "\n\x1b[Jline1\nline2\nline3\n... (+3 more lines — press [tab] again for full output)\x1b[4A\r") {
			t.Fatalf("expected truncated inline legend without blank buffer row and 4-row cursor-up on first tab, got: %q", out)
		}
		if !strings.Contains(out, "|T1_ACTIVE=1|T1_KEY=mini :5|") {
			t.Fatalf("expected active truncated legend and truncation key on first tab, got: %q", out)
		}
		if !strings.Contains(out, "line1\nline2\nline3\nline4\nline5\nline6\n") {
			t.Fatalf("expected full legend printed on second tab, got: %q", out)
		}
		if !strings.Contains(out, "|T2_ACTIVE=0|T2_KEY=UNSET") {
			t.Fatalf("expected scrollable fallback and cleared truncation key on second tab, got: %q", out)
		}
	})

	t.Run("finish interactive suppresses below-prompt output for single completed match", func(t *testing.T) {
		out := runBash(fmt.Sprintf(`
source %q
COMP_LINE="mini se"
COMP_POINT=7
COLUMNS=80
LINES=24
interactive_tty=1
printed=1
legend_buf=$'\n     secret\t(A secret command)\n'
COMPREPLY=("secret")
_shgen_legend_active=1
_shgen_finish_interactive
printf 'ACTIVE=%%d|KEY=%%s' "$_shgen_legend_active" "${_shgen_trunc_key-UNSET}"
`, scriptPath))
		if strings.Contains(out, "secret") {
			t.Fatalf("did not expect single completed suggestion to be printed below prompt, got: %q", out)
		}
		if !strings.Contains(out, "ACTIVE=0|KEY=UNSET") {
			t.Fatalf("expected legend to remain inactive on unique match, got: %q", out)
		}
	})

	t.Run("file and validation completions buffer below-prompt suggestions when multiple matches", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
			t.Fatalf("mkdir subdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "alpha.txt"), []byte("a"), 0o644); err != nil {
			t.Fatalf("write alpha.txt: %v", err)
		}

		out := runBash(fmt.Sprintf(`
source %q
cd %q
interactive_tty=1
legend_buf=""
printed=0
cur="" cur_raw="" cur_quote=""
_shgen_complete_value file ""
printf 'FILE_PRINTED=%%d|FILE_BUF=<%%s>\n' "$printed" "$legend_buf"

_mock_val() { printf '%%s\n' 'test\ dir\ 1/' 'test\ dir\ 2/'; }
legend_buf=""
printed=0
cur="test" cur_raw="test" cur_quote=""
_shgen_complete_value _mock_val "nospace"
printf 'VAL_PRINTED=%%d|VAL_BUF=<%%s>\n' "$printed" "$legend_buf"
`, scriptPath, dir))
		if !strings.Contains(out, "FILE_PRINTED=1|") || !strings.Contains(out, "alpha.txt") || !strings.Contains(out, "subdir/") {
			t.Fatalf("expected interactive file completion to buffer sorted basenames with dir slash:\n%s", out)
		}
		if !strings.Contains(out, "VAL_PRINTED=1|") || !strings.Contains(out, "test dir 1/") || !strings.Contains(out, "test dir 2/") {
			t.Fatalf("expected interactive validation completion to buffer human-readable candidates:\n%s", out)
		}
	})

	t.Run("self-reverting hooks restore unset, empty, string, and array PROMPT_COMMAND, DEBUG trap, PS0, and exit status", func(t *testing.T) {
		out := strings.TrimSpace(runBash(fmt.Sprintf(`
source %q

# 1. Unset PROMPT_COMMAND + unset PS0
unset PROMPT_COMMAND PS0
_shgen_legend_active=1
_shgen_install_clear_hooks
(exit 13)
eval "$PROMPT_COMMAND" >/dev/null
printf 'UNSET_RC=%%d|PC=%%s|DBG=%%s|PS0=%%s|VARS=%%s\n' \
    "$?" "$(declare -p PROMPT_COMMAND 2>/dev/null || echo UNSET)" \
    "$(trap -p DEBUG)" "${PS0-UNSET}" "$(compgen -v _shgen_ | sort | tr '\n' ',')"

# 2. Empty string PROMPT_COMMAND + custom PS0
PROMPT_COMMAND=""
PS0="KEEP_PS0"
_shgen_legend_active=1
_shgen_install_clear_hooks
eval "$PROMPT_COMMAND" >/dev/null
printf 'EMPTY_PC=%%s|PS0=%%s|DBG=%%s\n' "$(declare -p PROMPT_COMMAND)" "$PS0" "$(trap -p DEBUG)"

# 3. Non-empty string PROMPT_COMMAND preserves user hook and $?
user_hook() { printf 'USER_RC=%%d;' "$?"; }
PROMPT_COMMAND="user_hook"
_shgen_legend_active=1
_shgen_install_clear_hooks
(exit 19)
eval "$PROMPT_COMMAND"
printf 'STR_PC=%%s|DBG=%%s\n' "$PROMPT_COMMAND" "$(trap -p DEBUG)"

# 4. Array PROMPT_COMMAND restores exact array and preserves $?
h1() { local r=$?; printf 'H1=%%d;' "$r"; return $r; }
h2() { printf 'H2=%%d;' "$?"; }
unset PROMPT_COMMAND
PROMPT_COMMAND=(h1 h2)
_shgen_legend_active=1
_shgen_install_clear_hooks
(exit 27)
for _elem in "${PROMPT_COMMAND[@]}"; do
    eval "$_elem"
done
printf 'ARR_PC=%%s|DBG=%%s|VARS=%%s\n' \
    "${PROMPT_COMMAND[*]}" "$(trap -p DEBUG)" "$(compgen -v _shgen_ | sort | tr '\n' ',')"
`, scriptPath)))
		for _, want := range []string{
			"UNSET_RC=13|PC=UNSET|DBG=|PS0=UNSET|VARS=_shgen_engine_loaded,_shgen_engine_version,",
			`EMPTY_PC=declare -- PROMPT_COMMAND=""|PS0=KEEP_PS0|DBG=`,
			"USER_RC=19;STR_PC=user_hook|DBG=",
			"H1=27;H2=27;ARR_PC=h1 h2|DBG=|VARS=_shgen_engine_loaded,_shgen_engine_version,",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("expected %q in output:\n%s", want, out)
			}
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

func TestGenerate_WildcardMasquerade_ConsistentMixedLegendFormatting(t *testing.T) {
	// max_opt_width = len("--namespace, -n") + 2 = 17.
	baseAnns := func(masqScript string) []annotation.Annotation {
		return []annotation.Annotation{
			{Kind: annotation.KindModule, Name: "k", Description: "kubectl wrapper"},
			{Kind: annotation.KindCommand, Parent: "k", Name: "secret", Description: "Print secret values"},
			{Kind: annotation.KindArgument, Parent: "secret", Name: "--namespace", Alternate: "-n", Description: "Target namespace"},
			{Kind: annotation.KindWildcard, Parent: "k", Complete: "kubectl-passthrough", Masquerade: "kubectl"},
			{Kind: annotation.KindValidation, Name: "kubectl-passthrough", Script: ":"},
			{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
			{Kind: annotation.KindExternal, Script: masqScript + "\ncomplete -F __start_kubectl kubectl"},
		}
	}

	t.Run("filtered mixed match without masquerade description aligns and tags masquerade source", func(t *testing.T) {
		anns := baseAnns(`__start_kubectl() { COMPREPLY=("set"); }`)
		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k", UseSemanticGroups: true})

		printed, replies := runBashCompletion(t, scriptPath, "_k_completion", "k se", "k se", 1, "export COLUMNS=120")

		wantLocal := fmt.Sprintf("%17s\t(Print secret values)", "secret")
		wantMasq := fmt.Sprintf("%17s\t(kubectl)", "set")
		if !strings.Contains(printed, wantLocal) || !strings.Contains(printed, wantMasq) {
			t.Fatalf("expected aligned local %q and masquerade %q, got:\n%q", wantLocal, wantMasq, printed)
		}
		if len(replies) != 2 {
			t.Fatalf("expected 2 replies (set, secret), got %#v", replies)
		}
	})

	t.Run("filtered mixed match retains Cobra-style masquerade descriptions and aligns to max_opt_width", func(t *testing.T) {
		anns := baseAnns(`__start_kubectl() {
    COMPREPLY=(
        "scale  (Set a new size for a deployment)"
        "set    (Set specific features on objects)"
    )
}`)
		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k", UseSemanticGroups: true})

		printed, _ := runBashCompletion(t, scriptPath, "_k_completion", "k s", "k s", 1, "export COLUMNS=120")

		for _, want := range []string{
			fmt.Sprintf("%17s\t(Print secret values)", "secret"),
			fmt.Sprintf("%17s\t(Set a new size for a deployment)", "scale"),
			fmt.Sprintf("%17s\t(Set specific features on objects)", "set"),
		} {
			if !strings.Contains(printed, want) {
				t.Fatalf("expected %q in mixed legend output, got:\n%q", want, printed)
			}
		}
	})

	t.Run("filtered mixed match with plain wildcard omits source tag but stays aligned", func(t *testing.T) {
		anns := []annotation.Annotation{
			{Kind: annotation.KindModule, Name: "k", Description: "wrapper"},
			{Kind: annotation.KindCommand, Parent: "k", Name: "secret", Description: "Print secret values"},
			{Kind: annotation.KindWildcard, Parent: "k", Complete: "extra"},
			{Kind: annotation.KindValidation, Name: "extra", Script: `printf '%s\n' set`},
			{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		}
		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

		// max_opt_width = len("secret") + 2 = 8.
		printed, _ := runBashCompletion(t, scriptPath, "_k_completion", "k se", "k se", 1, "export COLUMNS=120")

		wantLocal := fmt.Sprintf("%8s\t(Print secret values)", "secret")
		wantWild := fmt.Sprintf("%8s\n", "set")
		if !strings.Contains(printed, wantLocal) || !strings.Contains(printed, wantWild) {
			t.Fatalf("expected aligned %q and %q, got:\n%q", wantLocal, wantWild, printed)
		}
	})

	t.Run("empty tab with plain masquerade items keeps compact grid and separates from local items when ungrouped", func(t *testing.T) {
		anns := baseAnns(`__start_kubectl() { COMPREPLY=(apply get pods); }`)
		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k", UseSemanticGroups: false})

		printed, _ := runBashCompletion(t, scriptPath, "_k_completion", "k ", `k ""`, 1, "export COLUMNS=120")

		if strings.Contains(printed, "(kubectl)") {
			t.Fatalf("did not expect per-item (kubectl) tags on unfiltered compact grid, got:\n%s", printed)
		}
		if !strings.Contains(printed, "(Print secret values)\n\napply") {
			t.Fatalf("expected blank separator between local rows and compact grid when ungrouped, got:\n%q", printed)
		}
	})

	t.Run("empty tab with Cobra-style masquerade descriptions aligns under Completion header", func(t *testing.T) {
		anns := baseAnns(`__start_kubectl() {
    COMPREPLY=(
        "annotate       (Update the annotations on a resource)"
        "api-resources  (Print the supported API resources)"
    )
}`)
		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k", UseSemanticGroups: true})

		printed, _ := runBashCompletion(t, scriptPath, "_k_completion", "k ", `k ""`, 1, "export COLUMNS=120")

		for _, want := range []string{
			"Completion for kubectl:\n",
			fmt.Sprintf("%17s\t(Update the annotations on a resource)", "annotate"),
			fmt.Sprintf("%17s\t(Print the supported API resources)", "api-resources"),
		} {
			if !strings.Contains(printed, want) {
				t.Fatalf("expected %q in empty-tab legend output, got:\n%q", want, printed)
			}
		}
	})

	t.Run("wildcard-only with Cobra descriptions widens alignment for long names and keeps flags after values", func(t *testing.T) {
		anns := baseAnns(`__start_kubectl() {
    COMPREPLY=(
        "--dry-run            (Must be none, server, or client)"
        "poddisruptionbudget  (Create a pod disruption budget)"
        "job                  (Create a job)"
    )
}`)
		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k", UseSemanticGroups: true})

		printed, _ := runBashCompletion(t, scriptPath, "_k_completion", "k create ", `k create ""`, 2, "export COLUMNS=120")

		// len("poddisruptionbudget") = 19 -> align_w = 21 (> max_opt_width 17).
		wantPDB := fmt.Sprintf("%21s\t(Create a pod disruption budget)", "poddisruptionbudget")
		wantJob := fmt.Sprintf("%21s\t(Create a job)", "job")
		wantFlag := fmt.Sprintf("%21s\t(Must be none, server, or client)", "--dry-run")
		for _, want := range []string{wantPDB, wantJob, wantFlag} {
			if !strings.Contains(printed, want) {
				t.Fatalf("expected %q in wildcard-only legend, got:\n%q", want, printed)
			}
		}
		if strings.Index(printed, wantFlag) < strings.Index(printed, wantJob) {
			t.Fatalf("expected flags after values, got:\n%s", printed)
		}
	})

	t.Run("parse wildcard item handles tab-separated, Cobra-style, and avoids false-matching plain filenames", func(t *testing.T) {
		anns := baseAnns(`__start_kubectl() { :; }`)
		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

		cmd := exec.Command("bash", "--norc", "--noprofile", "-c", fmt.Sprintf(`
source %q
_shgen_parse_wildcard_item $'scale\tSet size' n1 d1
_shgen_parse_wildcard_item $'  set\t(Set features)' n2 d2
_shgen_parse_wildcard_item 'api-versions  (Print versions (v1, v2))' n3 d3
_shgen_parse_wildcard_item 'my file (1)' n4 d4
printf '1=%%s|%%s\n2=%%s|%%s\n3=%%s|%%s\n4=%%s|%%s\n' "$n1" "$d1" "$n2" "$d2" "$n3" "$d3" "$n4" "$d4"
`, scriptPath))
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash failed: %v\n%s", err, string(raw))
		}
		want := "1=scale|Set size\n2=set|Set features\n3=api-versions|Print versions (v1, v2)\n4=my file (1)|\n"
		if string(raw) != want {
			t.Fatalf("got:\n%q\nwant:\n%q", string(raw), want)
		}
	})
}

func TestGenerate_RuntimeABI_BackwardsAndForwardsCompatibility(t *testing.T) {
	runtimeFile := filepath.Join(t.TempDir(), "sh-gen.runtime.sh")
	if err := os.WriteFile(runtimeFile, []byte(RuntimeScript()), 0o644); err != nil {
		t.Fatalf("writing runtime script: %v", err)
	}

	t.Run("legacy spec v1 script works alongside current spec v2 script in the same shell", func(t *testing.T) {
		v2Script := generateScriptFile(t, []annotation.Annotation{
			{Kind: annotation.KindModule, Name: "newcli", Description: "new CLI"},
			{Kind: annotation.KindModule, Parent: "newcli", Name: "ops", Description: "Ops | module |"},
			{Kind: annotation.KindCommand, Parent: "newcli", Name: "deploy", Description: "Deploy | app |"},
			{Kind: annotation.KindArgument, Parent: "newcli", Name: "--flag", Alternate: "-f", Description: "Flag | desc |"},
			{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		}, Options{ProgramName: "newcli", RuntimeMode: RuntimeOmit})

		// Verbatim legacy v0.1.x (spec v1) completion script: omits --spec, uses
		// 2-field 'name|description' in sub_modules/sub_commands, and omits newer node vars.
		legacyScript := filepath.Join(t.TempDir(), "oldcli.comp.sh")
		legacyBody := `#!/usr/bin/env bash
_oldcli_val_envs() { printf 'dev\nprod\n'; }
_oldcli_node() {
    case "$1" in
        '')
            node_name='oldcli'
            node_desc='legacy CLI'
            sub_modules=(
                'admin|Admin | ops |'
            )
            sub_commands=(
                'run|Run | job |'
            )
            flags=(
                '--env|-e|_oldcli_val_envs|repeat|Target | env |'
            )
            positionals=(
                '1|target||repeat|Target | arg |'
            )
            ;;
        *) return 1 ;;
    esac
}
_oldcli_completion() {
    _shgen_complete '_OLDCLI' 1 12 _oldcli_node '' 'admin' 'run'
}
complete -F _oldcli_completion oldcli
`
		if err := os.WriteFile(legacyScript, []byte(legacyBody), 0o644); err != nil {
			t.Fatalf("writing legacy script: %v", err)
		}

		cmd := exec.Command("bash", "--norc", "--noprofile", "-u", "-c", fmt.Sprintf(`
source %q
source %q
source %q

COMP_LINE="oldcli " COMP_POINT=7 COMP_WORDS=(oldcli "") COMP_CWORD=1 COMPREPLY=()
_oldcli_completion
printf '__OLD_REPLIES__:%%s\n' "${COMPREPLY[*]}"

COMP_LINE="oldcli --env " COMP_POINT=13 COMP_WORDS=(oldcli --env "") COMP_CWORD=2 COMPREPLY=()
_oldcli_completion
printf '__OLD_VALS__:%%s\n' "${COMPREPLY[*]}"

COMP_LINE="newcli " COMP_POINT=7 COMP_WORDS=(newcli "") COMP_CWORD=1 COMPREPLY=()
_newcli_completion
printf '__NEW_REPLIES__:%%s\n' "${COMPREPLY[*]}"
`, runtimeFile, v2Script, legacyScript))
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash failed under set -u: %v\noutput:\n%s", err, string(raw))
		}
		out := string(raw)
		for _, want := range []string{
			"(Admin | ops |)",
			"(Run | job |)",
			"(Target | env |)",
			"__OLD_REPLIES__:admin run --env -e",
			"__OLD_VALS__:dev prod",
			"(Ops | module |)",
			"(Deploy | app |)",
			"(Flag | desc |)",
			"__NEW_REPLIES__:ops deploy --flag -f",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("expected %q in output:\n%s", want, out)
			}
		}
	})

	t.Run("unknown future opts tokens and _shgen_complete flags are safely ignored", func(t *testing.T) {
		futureScript := filepath.Join(t.TempDir(), "future.comp.sh")
		futureBody := bashCompWordsHelper() + `
_future_node() {
    case "$1" in
        '')
            node_name='future'
            node_desc='future CLI'
            node_opts='future_node_flag,group=core'
            sub_commands=(
                'deploy|deprecated,group=ops|Deploy service'
            )
            flags=(
                '--tag|-t||repeat,future_bool,hint=TAG|Image tag'
            )
            ;;
        *) return 1 ;;
    esac
}
_future_completion() {
    _shgen_complete --spec=2 --future-flag=1 '_FUTURE' 0 12 _future_node '' 'deploy'
}
complete -F _future_completion future
`
		if err := os.WriteFile(futureScript, []byte(futureBody), 0o644); err != nil {
			t.Fatalf("writing future script: %v", err)
		}

		cmd := exec.Command("bash", "--norc", "--noprofile", "-u", "-c", fmt.Sprintf(`
source %q
source %q
COMP_LINE="future --tag " COMP_POINT=13 COMP_WORDS=(future --tag "") COMP_CWORD=2 COMPREPLY=()
_future_completion
printf 'REPLIES=%%s\n' "${COMPREPLY[*]}"
`, runtimeFile, futureScript))
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash failed under set -u: %v\noutput:\n%s", err, string(raw))
		}
		out := string(raw)
		if !strings.Contains(out, "(Deploy service)") || !strings.Contains(out, "(Image tag)") || !strings.Contains(out, "REPLIES=deploy --tag -t") {
			t.Fatalf("expected future script with unknown opts/flags to complete cleanly, got:\n%s", out)
		}
	})

	t.Run("opt helpers parse boolean and key-value tokens cleanly under set -u", func(t *testing.T) {
		cmd := exec.Command("bash", "--norc", "--noprofile", "-u", "-c", fmt.Sprintf(`
source %q
opts='repeat,group=admin,nospace,hint=FILE'
_shgen_has_opt "$opts" repeat && r1=1 || r1=0
_shgen_has_opt "$opts" nospace && r2=1 || r2=0
_shgen_has_opt "$opts" rep && r3=1 || r3=0
_shgen_has_opt "" repeat && r4=1 || r4=0
_shgen_get_opt "$opts" group g1 && g1_ok=1 || g1_ok=0
_shgen_get_opt "$opts" hint g2 && g2_ok=1 || g2_ok=0
_shgen_get_opt "$opts" missing g3 && g3_ok=1 || g3_ok=0
printf 'has=%%d,%%d,%%d,%%d|get=%%d:%%s,%%d:%%s,%%d:%%s\n' "$r1" "$r2" "$r3" "$r4" "$g1_ok" "$g1" "$g2_ok" "$g2" "$g3_ok" "$g3"
`, runtimeFile))
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash failed: %v\n%s", err, string(raw))
		}
		want := "has=1,1,0,0|get=1:admin,1:FILE,0:\n"
		if string(raw) != want {
			t.Fatalf("got %q, want %q", string(raw), want)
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
