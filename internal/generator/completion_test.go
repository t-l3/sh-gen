package generator

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/t-l3/sh-gen/internal/annotation"
)

func TestGenerate_ArgumentComplete_OverridesWildcard(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "deploy", Description: "deploy app"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "--env", Description: "target environment", Complete: "envs"},
		{Kind: annotation.KindWildcard, Parent: "k", Complete: "wild-values"},
		{Kind: annotation.KindValidation, Name: "envs", Script: `echo -e "dev\nstaging\nprod"`},
		{Kind: annotation.KindValidation, Name: "wild-values", Script: `echo "__wild__"`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	_, replies := runBashCompletion(t, scriptPath, "_k_completion", "k deploy --env ", `k deploy --env ""`, 3, "")

	got := strings.Join(replies, ",")
	if !strings.Contains(got, "dev") || !strings.Contains(got, "staging") || !strings.Contains(got, "prod") {
		t.Fatalf("expected env completion values, got: %#v", replies)
	}
	if strings.Contains(got, "__wild__") {
		t.Fatalf("expected wildcard completion to be bypassed, got: %#v", replies)
	}
}

func TestGenerate_CommandComplete_OverridesWildcard(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "deploy", Description: "deploy app", Complete: "targets"},
		{Kind: annotation.KindWildcard, Parent: "k", Complete: "wild-values"},
		{Kind: annotation.KindValidation, Name: "targets", Script: `echo -e "api\nworker\nweb"`},
		{Kind: annotation.KindValidation, Name: "wild-values", Script: `echo "__wild__"`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	_, replies := runBashCompletion(t, scriptPath, "_k_completion", "k deploy ", `k deploy ""`, 2, "")

	got := strings.Join(replies, ",")
	if !strings.Contains(got, "api") || !strings.Contains(got, "worker") || !strings.Contains(got, "web") {
		t.Fatalf("expected command completion values, got: %#v", replies)
	}
	if strings.Contains(got, "__wild__") {
		t.Fatalf("expected wildcard completion to be bypassed, got: %#v", replies)
	}
}

func TestGenerate_CommandComplete_AfterFlagValue_OverridesWildcard(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "deploy", Description: "deploy app", Complete: "targets"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "--namespace", Alternate: "-n", Complete: "none"},
		{Kind: annotation.KindWildcard, Parent: "k", Complete: "wild-values"},
		{Kind: annotation.KindValidation, Name: "targets", Script: `echo -e "api\nworker\nweb"`},
		{Kind: annotation.KindValidation, Name: "wild-values", Script: `echo "__wild__"`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	_, replies := runBashCompletion(t, scriptPath, "_k_completion", "k deploy -n kube-public ", `k deploy -n kube-public ""`, 4, "")

	got := strings.Join(replies, ",")
	if !strings.Contains(got, "api") || !strings.Contains(got, "worker") || !strings.Contains(got, "web") {
		t.Fatalf("expected command completion values after flag value, got: %#v", replies)
	}
	if strings.Contains(got, "__wild__") {
		t.Fatalf("expected wildcard completion to be bypassed, got: %#v", replies)
	}
}

func TestGenerate_ModuleComplete_OverridesWildcard_ForFirstPositionalArg(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k", Complete: "repos"},
		{Kind: annotation.KindWildcard, Parent: "k", Complete: "wild-values"},
		{Kind: annotation.KindValidation, Name: "repos", Script: `echo -e "alpha\nbeta\ngamma"`},
		{Kind: annotation.KindValidation, Name: "wild-values", Script: `echo "__wild__"`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	_, replies := runBashCompletion(t, scriptPath, "_k_completion", "k ", `k ""`, 1, "")

	got := strings.Join(replies, ",")
	if !strings.Contains(got, "alpha") || !strings.Contains(got, "beta") || !strings.Contains(got, "gamma") {
		t.Fatalf("expected module completion values, got: %#v", replies)
	}
	if strings.Contains(got, "__wild__") {
		t.Fatalf("expected wildcard completion to be bypassed, got: %#v", replies)
	}
}

func TestGenerate_PositionalArguments_SingleAndRepeatable(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "copy"},
		{Kind: annotation.KindArgument, Parent: "copy", Name: "src", Position: 1, Complete: "sources"},
		{Kind: annotation.KindArgument, Parent: "copy", Name: "dst", Position: 2, Repeatable: true, Complete: "dests"},
		{Kind: annotation.KindValidation, Name: "sources", Script: `echo -e "srcA\nsrcB"`},
		{Kind: annotation.KindValidation, Name: "dests", Script: `echo -e "dst1\ndst2"`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

	_, pos1 := runBashCompletion(t, scriptPath, "_k_completion", "k copy ", `k copy ""`, 2, "")
	if strings.Join(pos1, ",") != "srcA,srcB" {
		t.Fatalf("expected position 1 completions, got %#v", pos1)
	}

	_, pos2 := runBashCompletion(t, scriptPath, "_k_completion", "k copy srcA ", `k copy srcA ""`, 3, "")
	if strings.Join(pos2, ",") != "dst1,dst2" {
		t.Fatalf("expected position 2 completions, got %#v", pos2)
	}

	_, pos3 := runBashCompletion(t, scriptPath, "_k_completion", "k copy srcA dst1 ", `k copy srcA dst1 ""`, 4, "")
	if strings.Join(pos3, ",") != "dst1,dst2" {
		t.Fatalf("expected repeatable position 2 completions at position 3, got %#v", pos3)
	}
}

func TestGenerate_FileCompletion_EnablesFilenameMode(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k", Complete: "file"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "pick", Complete: "file"},
		{Kind: annotation.KindArgument, Parent: "pick", Name: "--output", Complete: "file"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	mockCompopt := `compopt() { printf 'COMPOPT:%s\n' "$*"; }`

	cases := []struct {
		name  string
		line  string
		words string
		cword int
	}{
		{"module file", "k ", `k ""`, 1},
		{"command file", "k pick ", `k pick ""`, 2},
		{"flag file", "k pick --output ", `k pick --output ""`, 3},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			printed, _ := runBashCompletion(t, scriptPath, "_k_completion", tc.line, tc.words, tc.cword, mockCompopt)
			if !strings.Contains(printed, "COMPOPT:-o filenames") {
				t.Fatalf("expected compopt -o filenames for %s, got:\n%s", tc.name, printed)
			}
		})
	}
}

func TestGenerate_NoSpaceOption_AppliedOnlyWhenConfigured(t *testing.T) {
	t.Run("applied when NoSpace is true", func(t *testing.T) {
		anns := []annotation.Annotation{
			{Kind: annotation.KindModule, Name: "k", Complete: "repos"},
			{Kind: annotation.KindCommand, Parent: "k", Name: "deploy", Complete: "targets"},
			{Kind: annotation.KindArgument, Parent: "deploy", Name: "--env", Complete: "envs"},
			{Kind: annotation.KindValidation, Name: "repos", Script: `echo -e "alpha\nbeta"`, NoSpace: true},
			{Kind: annotation.KindValidation, Name: "targets", Script: `echo -e "web\napi"`, NoSpace: true},
			{Kind: annotation.KindValidation, Name: "envs", Script: `echo -e "dev\nprod"`, NoSpace: true},
			{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		}

		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
		mockCompopt := `compopt() { printf 'COMPOPT:%s\n' "$*"; }`

		cases := []struct {
			name  string
			line  string
			words string
			cword int
		}{
			{"module", "k ", `k ""`, 1},
			{"command", "k deploy ", `k deploy ""`, 2},
			{"flag", "k deploy --env ", `k deploy --env ""`, 3},
		}

		for _, tc := range cases {
			printed, _ := runBashCompletion(t, scriptPath, "_k_completion", tc.line, tc.words, tc.cword, mockCompopt)
			if !strings.Contains(printed, "COMPOPT:-o nospace") {
				t.Fatalf("expected compopt -o nospace for %s, got:\n%s", tc.name, printed)
			}
		}
	})

	t.Run("not applied when NoSpace is false", func(t *testing.T) {
		anns := []annotation.Annotation{
			{Kind: annotation.KindModule, Name: "k", Complete: "repos"},
			{Kind: annotation.KindCommand, Parent: "k", Name: "deploy", Complete: "targets"},
			{Kind: annotation.KindArgument, Parent: "deploy", Name: "--env", Complete: "envs"},
			{Kind: annotation.KindValidation, Name: "repos", Script: `echo -e "alpha\nbeta"`},
			{Kind: annotation.KindValidation, Name: "targets", Script: `echo -e "web\napi"`},
			{Kind: annotation.KindValidation, Name: "envs", Script: `echo -e "dev\nprod"`},
			{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		}

		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
		mockCompopt := `compopt() { printf 'COMPOPT:%s\n' "$*"; }`

		cases := []struct {
			name  string
			line  string
			words string
			cword int
		}{
			{"module", "k ", `k ""`, 1},
			{"command", "k deploy ", `k deploy ""`, 2},
			{"flag", "k deploy --env ", `k deploy --env ""`, 3},
		}

		for _, tc := range cases {
			printed, _ := runBashCompletion(t, scriptPath, "_k_completion", tc.line, tc.words, tc.cword, mockCompopt)
			if strings.Contains(printed, "COMPOPT:-o nospace") {
				t.Fatalf("expected no nospace option for %s when NoSpace is false, got:\n%s", tc.name, printed)
			}
		}
	})
}

func TestGenerate_NestedModulesAndCommands(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindModule, Parent: "k", Name: "devtool", Description: "dev tools"},
		{Kind: annotation.KindModule, Parent: "devtool", Name: "clean", Description: "cleanup"},
		{Kind: annotation.KindModule, Parent: "clean", Name: "cache", Description: "cache sub"},
		{Kind: annotation.KindCommand, Parent: "clean", Name: "rpms", Description: "remove rpm build artifacts"},
		{Kind: annotation.KindCommand, Parent: "clean", Name: "containers", Description: "remove dev containers"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

	_, devtoolReplies := runBashCompletion(t, scriptPath, "_k_completion", "k devtool ", `k devtool ""`, 2, "")
	if len(devtoolReplies) != 1 || devtoolReplies[0] != "clean" {
		t.Fatalf("expected 'clean' under `k devtool`, got %#v", devtoolReplies)
	}

	_, cleanReplies := runBashCompletion(t, scriptPath, "_k_completion", "k devtool clean ", `k devtool clean ""`, 3, "")
	got := strings.Join(cleanReplies, ",")
	for _, want := range []string{"cache", "rpms", "containers"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q under `k devtool clean`, got %#v", want, cleanReplies)
		}
	}
}

func TestGenerate_ValidationContextVariables_AvailableForArgumentCompletion(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "secret"},
		{Kind: annotation.KindArgument, Parent: "secret", Name: "--namespace", Alternate: "-n", Complete: "none"},
		{Kind: annotation.KindArgument, Parent: "secret", Name: "secret", Position: 1},
		{Kind: annotation.KindArgument, Parent: "secret", Name: "--key", Alternate: "-k", Complete: "ctx-values"},
		{Kind: annotation.KindValidation, Name: "ctx-values", Script: `printf "ns:%s\ncmd:%s\narg1:%s\nargsecret:%s\n" "$_K_ARG_NAMESPACE" "$_K_COM_SECRET" "$_K_COM_ARG1" "$_K_ARG_SECRET"`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

	// Space-separated flag value.
	_, replies := runBashCompletion(
		t, scriptPath, "_k_completion",
		"k secret mysecret --namespace kube-system --key ",
		`k secret mysecret --namespace kube-system --key ""`,
		6, "",
	)
	got := strings.Join(replies, ",")
	for _, want := range []string{"ns:kube-system", "cmd:secret", "arg1:mysecret", "argsecret:mysecret"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in replies, got %#v", want, replies)
		}
	}

	// Equals-separated flag value (--namespace=kube-public and short -n=staging).
	_, eqReplies := runBashCompletion(
		t, scriptPath, "_k_completion",
		"k secret mysecret --namespace=kube-public --key ",
		`k secret mysecret --namespace=kube-public --key ""`,
		5, "",
	)
	if !strings.Contains(strings.Join(eqReplies, ","), "ns:kube-public") {
		t.Fatalf("expected ns:kube-public for --namespace=kube-public, got %#v", eqReplies)
	}

	_, shortEqReplies := runBashCompletion(
		t, scriptPath, "_k_completion",
		"k secret mysecret -n=staging --key ",
		`k secret mysecret -n=staging --key ""`,
		5, "",
	)
	if !strings.Contains(strings.Join(shortEqReplies, ","), "ns:staging") {
		t.Fatalf("expected ns:staging for -n=staging, got %#v", shortEqReplies)
	}
}

func TestGenerate_QuotedAndEscapedValueCompletion(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "pick", Complete: "items"},
		{Kind: annotation.KindArgument, Parent: "pick", Name: "--flag", Description: "a flag"},
		{Kind: annotation.KindValidation, Name: "items", Script: `printf '%s\n' 'my\ cool\ project' 'my\ cool\ \$price' 'it\'\''s\ ok' '-dash\ value'`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

	t.Run("unquoted escapes spaces and special characters", func(t *testing.T) {
		_, got := runBashCompletion(t, scriptPath, "_k_completion",
			"k pick my", `k pick my`, 2, "")
		slices.Sort(got)
		want := []string{`my\ cool\ \$price`, `my\ cool\ project`}
		if !slices.Equal(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("backslash-escaped cur matches and stays escaped", func(t *testing.T) {
		_, got := runBashCompletion(t, scriptPath, "_k_completion",
			`k pick my\ cool\ p`, `k pick 'my\ cool\ p'`, 2, "")
		want := []string{`my\ cool\ project`}
		if !slices.Equal(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("open double quote leaves spaces unescaped and escapes dollar", func(t *testing.T) {
		_, got := runBashCompletion(t, scriptPath, "_k_completion",
			`k pick "my`, `k pick '"my'`, 2, "")
		slices.Sort(got)
		want := []string{`my cool \$price`, `my cool project`}
		if !slices.Equal(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("open single quote leaves dollar literal and escapes apostrophe", func(t *testing.T) {
		_, got := runBashCompletion(t, scriptPath, "_k_completion",
			`k pick 'my`, `k pick "'my"`, 2, "")
		slices.Sort(got)
		want := []string{`my cool $price`, `my cool project`}
		if !slices.Equal(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}

		_, apos := runBashCompletion(t, scriptPath, "_k_completion",
			`k pick 'it`, `k pick "'it"`, 2, "")
		wantApos := []string{`it'\''s ok`}
		if !slices.Equal(apos, wantApos) {
			t.Fatalf("apostrophe in single quote got %#v, want %#v", apos, wantApos)
		}
	})

	t.Run("closed outer quotes wrap completed replies", func(t *testing.T) {
		_, dq := runBashCompletion(t, scriptPath, "_k_completion",
			`k pick "my cool p"`, `k pick '"my cool p"'`, 2, "")
		wantDQ := []string{`"my cool project"`}
		if !slices.Equal(dq, wantDQ) {
			t.Fatalf("closed double quote got %#v, want %#v", dq, wantDQ)
		}

		_, sq := runBashCompletion(t, scriptPath, "_k_completion",
			`k pick 'my cool p'`, `k pick "'my cool p'"`, 2, "")
		wantSQ := []string{`'my cool project'`}
		if !slices.Equal(sq, wantSQ) {
			t.Fatalf("closed single quote got %#v, want %#v", sq, wantSQ)
		}
	})

	t.Run("quoted leading dash completes value instead of flag", func(t *testing.T) {
		_, got := runBashCompletion(t, scriptPath, "_k_completion",
			`k pick "-d`, `k pick '"-d'`, 2, "")
		want := []string{`-dash value`}
		if !slices.Equal(got, want) {
			t.Fatalf("quoted dash value got %#v, want %#v", got, want)
		}
	})
}

func TestGenerate_ValidationContextVariables_DequotesQuotedAndEscapedArgs(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k"},
		{Kind: annotation.KindCommand, Parent: "k", Name: "secret"},
		{Kind: annotation.KindArgument, Parent: "secret", Name: "--namespace", Alternate: "-n", Complete: "none"},
		{Kind: annotation.KindArgument, Parent: "secret", Name: "secret", Position: 1},
		{Kind: annotation.KindArgument, Parent: "secret", Name: "--key", Complete: "ctx-values"},
		{Kind: annotation.KindValidation, Name: "ctx-values", Script: `printf "ns:%s\narg1:%s\nargsecret:%s\n" "$_K_ARG_NAMESPACE" "$_K_COM_ARG1" "$_K_ARG_SECRET" | sed 's/ /\\ /g'`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

	_, replies := runBashCompletion(
		t, scriptPath, "_k_completion",
		`k secret "my secret" --namespace "kube system" --key `,
		`k secret '"my secret"' --namespace '"kube system"' --key ""`,
		6, "",
	)
	got := strings.Join(replies, ",")
	for _, want := range []string{`ns:kube\ system`, `arg1:my\ secret`, `argsecret:my\ secret`} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in replies, got %#v", want, replies)
		}
	}

	_, eqReplies := runBashCompletion(
		t, scriptPath, "_k_completion",
		`k secret my\ secret --namespace="kube public" --key `,
		`k secret 'my\ secret' '--namespace="kube public"' --key ""`,
		5, "",
	)
	eqGot := strings.Join(eqReplies, ",")
	for _, want := range []string{`ns:kube\ public`, `arg1:my\ secret`} {
		if !strings.Contains(eqGot, want) {
			t.Fatalf("expected %q in eqReplies, got %#v", want, eqReplies)
		}
	}
}

func TestGenerate_Dequote_DoesNotExecuteCommandSubstitution(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "pwned")
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k", Complete: "vals"},
		{Kind: annotation.KindValidation, Name: "vals", Script: `echo "safe"`},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}
	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

	payload := fmt.Sprintf(`"$(touch %s)`, marker)
	runBashCompletion(t, scriptPath, "_k_completion",
		"k "+payload, fmt.Sprintf("k '%s'", payload), 1, "")

	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("dequoting executed command substitution and created %s", marker)
	}
}

func TestGenerate_FileCompletion_SupportsQuotedAndEscapedPrefix(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "my cool file.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("writing fixture file: %v", err)
	}

	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k", Complete: "file"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
	}
	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	cdSetup := fmt.Sprintf("cd %q", dir)

	for _, tc := range []struct {
		name  string
		line  string
		words string
	}{
		{"double quoted", `k "my cool`, `k '"my cool'`},
		{"single quoted", `k 'my cool`, `k "'my cool"`},
		{"backslash escaped", `k my\ cool`, `k 'my\ cool'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, got := runBashCompletion(t, scriptPath, "_k_completion", tc.line, tc.words, 1, cdSetup)
			want := []string{"my cool file.txt"}
			if !slices.Equal(got, want) {
				t.Fatalf("%s got %#v, want %#v", tc.name, got, want)
			}
		})
	}
}

func TestGenerate_Conditional_CommandsModulesFlagsPositionalsAndWildcard(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "tool", Description: "conditional CLI"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		{Kind: annotation.KindExternal, Script: `_is_admin() { [[ "${TEST_ADMIN:-0}" == "1" ]]; }`},
		{Kind: annotation.KindExternal, Script: `_has_wild() { [[ "${TEST_WILD:-0}" == "1" ]]; }`},
		{Kind: annotation.KindValidation, Name: "is-prod", Script: `[[ "${_TOOL_ARG_ENV:-${TEST_ENV:-}}" == "prod" ]]`},
		{Kind: annotation.KindValidation, Name: "envs", Script: `printf 'dev\nprod\n'`},
		{Kind: annotation.KindValidation, Name: "prod-targets", Script: `printf 'prod-api\nprod-web\n'`},
		{Kind: annotation.KindValidation, Name: "dev-targets", Script: `printf 'dev-local\n'`},
		{Kind: annotation.KindValidation, Name: "approvers", Script: `printf 'alice\nbob\n'`},
		{Kind: annotation.KindValidation, Name: "wild-vals", Script: `printf 'wild-a\nwild-b\n'`},

		// Conditional module (with nested child command)
		{Kind: annotation.KindModule, Parent: "tool", Name: "admin", Description: "Admin tools", Conditional: "_is_admin"},
		{Kind: annotation.KindCommand, Parent: "admin", Name: "reset", Description: "Reset system"},
		{Kind: annotation.KindArgument, Parent: "reset", Name: "--hard", Description: "Hard reset"},

		// Conditional commands (positive + negated validation, plus unconditional)
		{Kind: annotation.KindCommand, Parent: "tool", Name: "deploy", Description: "Deploy app"},
		{Kind: annotation.KindCommand, Parent: "tool", Name: "rollback", Description: "Rollback prod", Conditional: "is-prod"},
		{Kind: annotation.KindCommand, Parent: "tool", Name: "seed", Description: "Seed dev DB", Conditional: "!is-prod"},

		// Conditional flags & positionals on deploy (driven by --env context variable)
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "--env", Alternate: "-e", Complete: "envs", Description: "Target env"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "--confirm", Description: "Confirm prod deploy", Conditional: "is-prod"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "--approver", Complete: "approvers", Description: "Prod approver", Conditional: "is-prod"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "--hot-reload", Description: "Dev hot reload", Conditional: "!is-prod"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "target", Position: 1, Complete: "prod-targets", Conditional: "is-prod"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "target", Position: 1, Complete: "dev-targets", Conditional: "!is-prod"},

		// Conditional wildcard on root
		{Kind: annotation.KindWildcard, Parent: "tool", Complete: "wild-vals", Conditional: "_has_wild"},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "tool", UseSemanticGroups: true})

	t.Run("hides failing module, command, and wildcard while showing passing negated command", func(t *testing.T) {
		printed, replies := runBashCompletion(t, scriptPath, "_tool_completion", "tool ", `tool ""`, 1, "TEST_ADMIN=0 TEST_ENV=dev TEST_WILD=0")
		if slices.Contains(replies, "admin") || strings.Contains(printed, "Available modules:") {
			t.Fatalf("expected hidden admin module and empty module header to be omitted, replies=%#v printed=\n%s", replies, printed)
		}
		if slices.Contains(replies, "rollback") || strings.Contains(printed, "rollback") {
			t.Fatalf("expected rollback to be hidden in dev, replies=%#v printed=\n%s", replies, printed)
		}
		if !slices.Contains(replies, "deploy") || !slices.Contains(replies, "seed") {
			t.Fatalf("expected deploy and seed in dev, got replies=%#v", replies)
		}
		if slices.Contains(replies, "wild-a") || strings.Contains(printed, "Additional completion:") {
			t.Fatalf("expected wildcard to be hidden when _has_wild fails, replies=%#v printed=\n%s", replies, printed)
		}
	})

	t.Run("shows passing module, command, and wildcard while hiding failing negated command", func(t *testing.T) {
		printed, replies := runBashCompletion(t, scriptPath, "_tool_completion", "tool ", `tool ""`, 1, "TEST_ADMIN=1 TEST_ENV=prod TEST_WILD=1")
		for _, want := range []string{"admin", "deploy", "rollback", "wild-a", "wild-b"} {
			if !slices.Contains(replies, want) {
				t.Fatalf("expected %q in replies, got %#v\nprinted:\n%s", want, replies, printed)
			}
		}
		if slices.Contains(replies, "seed") || strings.Contains(printed, "seed") {
			t.Fatalf("expected negated command seed to be hidden in prod, replies=%#v printed=\n%s", replies, printed)
		}
	})

	t.Run("hidden module suppresses completions on itself and nested child commands", func(t *testing.T) {
		printedMod, repliesMod := runBashCompletion(t, scriptPath, "_tool_completion", "tool admin ", `tool admin ""`, 2, "TEST_ADMIN=0 TEST_WILD=0")
		if len(repliesMod) != 0 || strings.TrimSpace(printedMod) != "" {
			t.Fatalf("expected empty completion inside hidden module, replies=%#v printed=%q", repliesMod, printedMod)
		}
		printedChild, repliesChild := runBashCompletion(t, scriptPath, "_tool_completion", "tool admin reset ", `tool admin reset ""`, 3, "TEST_ADMIN=0 TEST_WILD=0")
		if len(repliesChild) != 0 || strings.TrimSpace(printedChild) != "" {
			t.Fatalf("expected empty completion inside child of hidden module, replies=%#v printed=%q", repliesChild, printedChild)
		}
		_, repliesAllowed := runBashCompletion(t, scriptPath, "_tool_completion", "tool admin reset ", `tool admin reset ""`, 3, "TEST_ADMIN=1")
		if !slices.Equal(repliesAllowed, []string{"--hard"}) {
			t.Fatalf("expected --hard when admin module is allowed, got %#v", repliesAllowed)
		}
	})

	t.Run("context-variable conditional flags, flag values, and mutually exclusive positionals", func(t *testing.T) {
		// In prod mode: --confirm and --approver shown, --hot-reload hidden, pos1 -> prod-targets.
		_, prodFlags := runBashCompletion(t, scriptPath, "_tool_completion", "tool deploy --env prod -", `tool deploy --env prod -`, 4, "")
		if !slices.Contains(prodFlags, "--confirm") || !slices.Contains(prodFlags, "--approver") || slices.Contains(prodFlags, "--hot-reload") {
			t.Fatalf("unexpected prod flags: %#v", prodFlags)
		}
		_, prodApprover := runBashCompletion(t, scriptPath, "_tool_completion", "tool deploy --env prod --approver ", `tool deploy --env prod --approver ""`, 5, "")
		if !slices.Equal(prodApprover, []string{"alice", "bob"}) {
			t.Fatalf("expected prod approver completions, got %#v", prodApprover)
		}
		_, prodPos := runBashCompletion(t, scriptPath, "_tool_completion", "tool deploy --env prod ", `tool deploy --env prod ""`, 4, "")
		if !slices.Equal(prodPos, []string{"prod-api", "prod-web"}) {
			t.Fatalf("expected prod-targets for positional 1, got %#v", prodPos)
		}

		// In dev mode: --hot-reload shown, --confirm/--approver hidden, --approver value suppressed, pos1 -> dev-targets.
		_, devFlags := runBashCompletion(t, scriptPath, "_tool_completion", "tool deploy --env dev -", `tool deploy --env dev -`, 4, "")
		if !slices.Contains(devFlags, "--hot-reload") || slices.Contains(devFlags, "--confirm") || slices.Contains(devFlags, "--approver") {
			t.Fatalf("unexpected dev flags: %#v", devFlags)
		}
		_, devApprover := runBashCompletion(t, scriptPath, "_tool_completion", "tool deploy --env dev --approver ", `tool deploy --env dev --approver ""`, 5, "")
		if slices.Contains(devApprover, "alice") || slices.Contains(devApprover, "bob") {
			t.Fatalf("expected hidden --approver value completion to be skipped in dev, got %#v", devApprover)
		}
		_, devPos := runBashCompletion(t, scriptPath, "_tool_completion", "tool deploy --env dev ", `tool deploy --env dev ""`, 4, "")
		if !slices.Equal(devPos, []string{"dev-local"}) {
			t.Fatalf("expected dev-targets for positional 1, got %#v", devPos)
		}
	})

	t.Run("legend-only mode evaluates conditionals", func(t *testing.T) {
		printedDev, _ := runBashCompletion(t, scriptPath, "_tool_completion", "tool ", `tool ""`, 1, "_SHGEN_LEGEND_ONLY=1 TEST_ADMIN=0 TEST_ENV=dev TEST_WILD=0")
		if strings.Contains(printedDev, "admin") || strings.Contains(printedDev, "rollback") || !strings.Contains(printedDev, "seed") {
			t.Fatalf("unexpected dev legend output:\n%s", printedDev)
		}
		printedProd, _ := runBashCompletion(t, scriptPath, "_tool_completion", "tool ", `tool ""`, 1, "_SHGEN_LEGEND_ONLY=1 TEST_ADMIN=1 TEST_ENV=prod TEST_WILD=0")
		if !strings.Contains(printedProd, "admin") || !strings.Contains(printedProd, "rollback") || strings.Contains(printedProd, "seed") {
			t.Fatalf("unexpected prod legend output:\n%s", printedProd)
		}
	})
}

func TestGenerate_Conditional_HiddenCommandFallsBackToParentWildcard(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k", Description: "kubectl wrapper"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		{Kind: annotation.KindExternal, Script: `_use_custom_get() { [[ "${CUSTOM_GET:-0}" == "1" ]]; }`},
		{Kind: annotation.KindCommand, Parent: "k", Name: "get", Description: "Custom get", Conditional: "_use_custom_get"},
		{Kind: annotation.KindArgument, Parent: "get", Name: "--custom-flag", Description: "Custom flag"},
		{Kind: annotation.KindWildcard, Parent: "k", Complete: "pass", Masquerade: "kubectl"},
		{Kind: annotation.KindValidation, Name: "pass", Script: `:`},
		{Kind: annotation.KindExternal, Script: `__start_kubectl() {
    COMPREPLY=("pods" "services")
}
complete -F __start_kubectl kubectl`},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})

	// When _use_custom_get is false, `k get <TAB>` delegates to parent's kubectl wildcard.
	_, fallback := runBashCompletion(t, scriptPath, "_k_completion", "k get ", `k get ""`, 2, "CUSTOM_GET=0")
	if !slices.Equal(fallback, []string{"pods", "services"}) {
		t.Fatalf("expected parent wildcard fallback when conditional command is hidden, got %#v", fallback)
	}

	// When _use_custom_get is true, `k get <TAB>` uses the custom command.
	_, custom := runBashCompletion(t, scriptPath, "_k_completion", "k get ", `k get ""`, 2, "CUSTOM_GET=1")
	if !slices.Equal(custom, []string{"--custom-flag"}) {
		t.Fatalf("expected custom command completions when conditional passes, got %#v", custom)
	}
}

func TestGenerate_Conditional_SubshellIsolationCachingAndSetU(t *testing.T) {
	counterFile := filepath.Join(t.TempDir(), "count")
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "iso", Description: "isolation test"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		// Script that calls exit, changes directory, prints noisy stdout/stderr, clobbers loop vars,
		// and increments a counter file to verify per-invocation caching.
		{Kind: annotation.KindExternal, Script: fmt.Sprintf(`_noisy_pass() {
    echo "x" >> %q
    echo "NOISY_STDOUT"
    echo "NOISY_STDERR" >&2
    cd /tmp
    name=clobbered
    entry=clobbered
    exit 0
}`, counterFile)},
		{Kind: annotation.KindExternal, Script: `_noisy_fail() {
    echo "FAIL_STDOUT"
    echo "FAIL_STDERR" >&2
    exit 1
}`},
		{Kind: annotation.KindCommand, Parent: "iso", Name: "one", Description: "First", Conditional: "_noisy_pass"},
		{Kind: annotation.KindCommand, Parent: "iso", Name: "two", Description: "Second", Conditional: "_noisy_pass"},
		{Kind: annotation.KindCommand, Parent: "iso", Name: "neg", Description: "Negated", Conditional: "!_noisy_pass"},
		{Kind: annotation.KindCommand, Parent: "iso", Name: "hidden", Description: "Hidden", Conditional: "_noisy_fail"},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "iso"})
	printed, replies := runBashCompletion(t, scriptPath, "_iso_completion", "iso ", `iso ""`, 1, "set -u")

	if !slices.Equal(replies, []string{"one", "two"}) {
		t.Fatalf("expected replies [one two], got %#v", replies)
	}
	for _, noise := range []string{"NOISY_STDOUT", "NOISY_STDERR", "FAIL_STDOUT", "FAIL_STDERR", "clobbered"} {
		if strings.Contains(printed, noise) {
			t.Fatalf("expected conditional stdout/stderr to be suppressed and vars isolated, got:\n%s", printed)
		}
	}

	rawCount, err := os.ReadFile(counterFile)
	if err != nil {
		t.Fatalf("reading counter file: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawCount)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected _noisy_pass to be cached and executed once per completion, ran %d times", len(lines))
	}
}

func TestGenerate_Conditional_RootModuleAndInvalidValue(t *testing.T) {
	t.Run("root module conditional gates root and child commands", func(t *testing.T) {
		anns := []annotation.Annotation{
			{Kind: annotation.KindModule, Name: "gated", Description: "gated CLI", Conditional: "_root_ok"},
			{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
			{Kind: annotation.KindExternal, Script: `_root_ok() { [[ "${ROOT_OK:-0}" == "1" ]]; }`},
			{Kind: annotation.KindCommand, Parent: "gated", Name: "run", Description: "Run task"},
			{Kind: annotation.KindArgument, Parent: "run", Name: "--fast", Description: "Run fast"},
		}
		scriptPath := generateScriptFile(t, anns, Options{ProgramName: "gated"})

		printedRoot, repliesRoot := runBashCompletion(t, scriptPath, "_gated_completion", "gated ", `gated ""`, 1, "ROOT_OK=0")
		if len(repliesRoot) != 0 || strings.TrimSpace(printedRoot) != "" {
			t.Fatalf("expected hidden root to produce no completions, replies=%#v printed=%q", repliesRoot, printedRoot)
		}
		printedChild, repliesChild := runBashCompletion(t, scriptPath, "_gated_completion", "gated run ", `gated run ""`, 2, "ROOT_OK=0")
		if len(repliesChild) != 0 || strings.TrimSpace(printedChild) != "" {
			t.Fatalf("expected child under hidden root to produce no completions, replies=%#v printed=%q", repliesChild, printedChild)
		}
		_, repliesOk := runBashCompletion(t, scriptPath, "_gated_completion", "gated run ", `gated run ""`, 2, "ROOT_OK=1")
		if !slices.Equal(repliesOk, []string{"--fast"}) {
			t.Fatalf("expected --fast when root conditional passes, got %#v", repliesOk)
		}
	})

	t.Run("rejects invalid conditional containing record delimiters", func(t *testing.T) {
		for _, bad := range []string{"a,b", "a|b", "!"} {
			var buf strings.Builder
			_, err := Generate(&buf, []annotation.Annotation{
				{Kind: annotation.KindModule, Name: "bad"},
				{Kind: annotation.KindCommand, Parent: "bad", Name: "run", Conditional: bad},
			}, Options{ProgramName: "bad"})
			if err == nil {
				t.Fatalf("expected Generate() error for invalid conditional %q", bad)
			}
		}
	})
}

func TestGenerate_ShellVariableCompletion_ArgumentsPositionalsAndWildcard(t *testing.T) {
	anns := []annotation.Annotation{
		{Kind: annotation.KindModule, Name: "k", Description: "kubectl wrapper"},
		{Kind: annotation.KindExternal, Script: bashCompWordsHelper()},
		{Kind: annotation.KindValidation, Name: "envs", Script: `printf 'dev\nprod\n'`},
		{Kind: annotation.KindValidation, Name: "targets", Script: `printf 'api\nweb\n'`},
		{Kind: annotation.KindValidation, Name: "pass", Script: `printf 'fallback-item\n'`},

		// Command with value-taking flags (validation, none, file), boolean flag, and positionals (with & without complete=)
		{Kind: annotation.KindCommand, Parent: "k", Name: "deploy", Description: "Deploy app"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "--env", Alternate: "-e", Complete: "envs", Description: "Env"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "--secret", Complete: "none", Description: "Secret"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "--config", Complete: "file", Description: "Config file"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "--dry-run", Description: "Dry run"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "target", Position: 1, Complete: "targets", Description: "Target"},
		{Kind: annotation.KindArgument, Parent: "deploy", Name: "note", Position: 2, Description: "Free-form note"},

		// Command with command-level complete=
		{Kind: annotation.KindCommand, Parent: "k", Name: "run", Complete: "targets", Description: "Run target"},

		// Command with NO positionals and only a boolean flag (no user data expected)
		{Kind: annotation.KindCommand, Parent: "k", Name: "status", Description: "Show status"},
		{Kind: annotation.KindArgument, Parent: "status", Name: "--short", Description: "Short output"},

		// Wildcard + masquerade on root
		{Kind: annotation.KindWildcard, Parent: "k", Complete: "pass", Masquerade: "kubectl"},
		{Kind: annotation.KindExternal, Script: `__start_kubectl() { COMPREPLY=("kubectl-fallback"); }
complete -F __start_kubectl kubectl`},
	}

	scriptPath := generateScriptFile(t, anns, Options{ProgramName: "k"})
	varSetup := `
KCOL_NAME='NAME:.metadata.name'
KCOL_NODE='NODE:.spec.nodeName'
KCOL_VOLUMES='VOLUMES:.spec.volumes[*].name'
SHGEN_TEST_SECRET='top-secret'
SHGEN_TEST_TARGET='svc-alpha'
`

	t.Run("flag values complete shell variables for validation, none, file, and --flag= forms", func(t *testing.T) {
		_, r1 := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy --env $KCOL_N`, `k deploy --env '$KCOL_N'`, 3, varSetup)
		slices.Sort(r1)
		if !slices.Equal(r1, []string{"$KCOL_NAME", "$KCOL_NODE"}) {
			t.Fatalf("validation flag var completion got %#v", r1)
		}

		_, r2 := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy --secret $SHGEN_TEST_S`, `k deploy --secret '$SHGEN_TEST_S'`, 3, varSetup)
		if !slices.Equal(r2, []string{"$SHGEN_TEST_SECRET"}) {
			t.Fatalf("complete=none flag var completion got %#v", r2)
		}

		_, r3 := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy --config $SHGEN_TEST_T`, `k deploy --config '$SHGEN_TEST_T'`, 3, varSetup)
		if !slices.Equal(r3, []string{"$SHGEN_TEST_TARGET"}) {
			t.Fatalf("complete=file flag var completion got %#v", r3)
		}

		// Equals-split as Bash COMP_WORDBREAKS produces: COMP_WORDS=(k deploy --env "=" "$KCOL_V")
		_, r4 := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy --env=$KCOL_V`, `k deploy --env "=" '$KCOL_V'`, 4, varSetup)
		if !slices.Equal(r4, []string{"$KCOL_VOLUMES"}) {
			t.Fatalf("wordbreak-split --flag=$VAR got %#v", r4)
		}

		// Single-word --flag=$VAR (when '=' is not in COMP_WORDBREAKS)
		_, r5 := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy --env=$KCOL_V`, `k deploy '--env=$KCOL_V'`, 2, varSetup)
		if !slices.Equal(r5, []string{"--env=$KCOL_VOLUMES"}) {
			t.Fatalf("single-word --flag=$VAR got %#v", r5)
		}
	})

	t.Run("positional arguments (with and without complete=) and command complete= support variables", func(t *testing.T) {
		_, pos1 := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy $SHGEN_TEST_T`, `k deploy '$SHGEN_TEST_T'`, 2, varSetup)
		if !slices.Equal(pos1, []string{"$SHGEN_TEST_TARGET"}) {
			t.Fatalf("positional 1 var completion got %#v", pos1)
		}

		// Positional 2 has NO complete=, still expects user data
		_, pos2 := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy api $SHGEN_TEST_S`, `k deploy api '$SHGEN_TEST_S'`, 3, varSetup)
		if !slices.Equal(pos2, []string{"$SHGEN_TEST_SECRET"}) {
			t.Fatalf("positional 2 (no complete=) var completion got %#v", pos2)
		}

		// Command-level complete=
		_, cmdPos := runBashCompletion(t, scriptPath, "_k_completion",
			`k run $SHGEN_TEST_T`, `k run '$SHGEN_TEST_T'`, 2, varSetup)
		if !slices.Equal(cmdPos, []string{"$SHGEN_TEST_TARGET"}) {
			t.Fatalf("command complete= var completion got %#v", cmdPos)
		}

		// Command with no positionals and boolean flag does NOT trigger variable completion
		_, noData := runBashCompletion(t, scriptPath, "_k_completion",
			`k status --short $KCOL_N`, `k status --short '$KCOL_N'`, 3, varSetup)
		if len(noData) != 0 {
			t.Fatalf("expected no variable completion where no user data is expected, got %#v", noData)
		}
	})

	t.Run("wildcard and masquerade compound custom-columns variable completion", func(t *testing.T) {
		mockCompopt := varSetup + `compopt() { printf 'COMPOPT:%s\n' "$*"; }`

		// First variable after = (split on '=' by COMP_WORDBREAKS)
		printed1, r1 := runBashCompletion(t, scriptPath, "_k_completion",
			`k get pods -o custom-columns=$KCOL_NA`,
			`k get pods -o custom-columns "=" '$KCOL_NA'`, 6, mockCompopt)
		if !slices.Equal(r1, []string{"$KCOL_NAME"}) {
			t.Fatalf("first custom-columns var got %#v", r1)
		}
		if !strings.Contains(printed1, "COMPOPT:-o nospace") {
			t.Fatalf("expected nospace after '=' in custom-columns, got:\n%s", printed1)
		}

		// Multiple comma-separated variables: k get pods -o custom-columns=$KCOL_NAME,$KCOL_NODE,$KCOL_V
		printed2, r2 := runBashCompletion(t, scriptPath, "_k_completion",
			`k get pods -o custom-columns=$KCOL_NAME,$KCOL_NODE,$KCOL_V`,
			`k get pods -o custom-columns "=" '$KCOL_NAME,$KCOL_NODE,$KCOL_V'`, 6, mockCompopt)
		if !slices.Equal(r2, []string{"$KCOL_NAME,$KCOL_NODE,$KCOL_VOLUMES"}) {
			t.Fatalf("compound custom-columns var got %#v", r2)
		}
		if !strings.Contains(printed2, "COMPOPT:-o nospace") {
			t.Fatalf("expected nospace for compound variable value, got:\n%s", printed2)
		}

		// Empty var prefix right after comma + '$': suggests all matching KCOL_* variables
		_, r3 := runBashCompletion(t, scriptPath, "_k_completion",
			`k get pods -o custom-columns=$KCOL_NAME,$`,
			`k get pods -o custom-columns "=" '$KCOL_NAME,$'`, 6, varSetup)
		if !slices.Contains(r3, "$KCOL_NAME,$KCOL_NODE") || !slices.Contains(r3, "$KCOL_NAME,$KCOL_VOLUMES") {
			t.Fatalf("expected KCOL_* completions after bare '$', got sample=%#v", r3[:min(10, len(r3))])
		}

		// Colon in unquoted prefix trims up to last ':' when COMP_WORDBREAKS contains ':'
		_, rColon := runBashCompletion(t, scriptPath, "_k_completion",
			`k get pods -o custom-columns=NAME:.metadata.name,$KCOL_NO`,
			`k get pods -o custom-columns "=" 'NAME:.metadata.name,$KCOL_NO'`, 6, varSetup)
		if !slices.Equal(rColon, []string{".metadata.name,$KCOL_NODE"}) {
			t.Fatalf("expected colon-trimmed reply for custom-columns=NAME:.metadata.name,$KCOL_NO, got %#v", rColon)
		}
	})

	t.Run("quoting, escaping, braces, and illegal variable starts", func(t *testing.T) {
		// Double-quoted open string completes variable (stripping leading '"' for Readline) with nospace
		mockCompopt := varSetup + `compopt() { printf 'COMPOPT:%s\n' "$*"; }`
		pDQ, rDQ := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy --env "$KCOL_V`, `k deploy --env '"$KCOL_V'`, 3, mockCompopt)
		if !slices.Equal(rDQ, []string{"$KCOL_VOLUMES"}) || !strings.Contains(pDQ, "COMPOPT:-o nospace") {
			t.Fatalf("double-quoted var got replies=%#v printed=%q", rDQ, pDQ)
		}

		// Braced ${VAR, ${#VAR, and ${!VAR close with '}'
		_, rBrace := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy --env ${KCOL_V`, `k deploy --env '${KCOL_V'`, 3, varSetup)
		if !slices.Equal(rBrace, []string{"${KCOL_VOLUMES}"}) {
			t.Fatalf("braced var got %#v", rBrace)
		}
		_, rLen := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy --env ${#KCOL_V`, `k deploy --env '${#KCOL_V'`, 3, varSetup)
		if !slices.Equal(rLen, []string{"${#KCOL_VOLUMES}"}) {
			t.Fatalf("braced length var got %#v", rLen)
		}

		// Double backslash before $ IS unescaped and completes
		_, rDblBS := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy --env \\$KCOL_V`, `k deploy --env '\\$KCOL_V'`, 3, varSetup)
		if !slices.Equal(rDblBS, []string{`\\$KCOL_VOLUMES`}) {
			t.Fatalf("double-backslash unescaped $ got %#v", rDblBS)
		}

		// Escaped \$ is NOT expanded — falls through to normal completion (not variables)
		_, rEsc := runBashCompletion(t, scriptPath, "_k_completion",
			`k get pods \$KCOL_V`, `k get pods '\$KCOL_V'`, 3, varSetup)
		if !slices.Equal(rEsc, []string{"kubectl-fallback"}) {
			t.Fatalf("escaped \\$ should not trigger var completion, got %#v", rEsc)
		}

		// Escaped "\$ inside double quotes is NOT expanded
		_, rDQEsc := runBashCompletion(t, scriptPath, "_k_completion",
			`k get pods "\$KCOL_V`, `k get pods '"\$KCOL_V'`, 3, varSetup)
		if !slices.Equal(rDQEsc, []string{"kubectl-fallback"}) {
			t.Fatalf("double-quoted escaped \\$ should not trigger var completion, got %#v", rDQEsc)
		}

		// Single-quoted '$VAR is NEVER expanded
		_, rSQ := runBashCompletion(t, scriptPath, "_k_completion",
			`k get pods '$KCOL_V`, `k get pods "'\$KCOL_V"`, 3, varSetup)
		if !slices.Equal(rSQ, []string{"kubectl-fallback"}) {
			t.Fatalf("single-quoted $ should not trigger var completion, got %#v", rSQ)
		}

		// Single quote closed before $ DOES expand: 'literal'$KCOL_V
		_, rAfterSQ := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy --secret 'lit'$KCOL_V`, `k deploy --secret "'lit'\$KCOL_V"`, 3, varSetup)
		if !slices.Equal(rAfterSQ, []string{"'lit'$KCOL_VOLUMES"}) {
			t.Fatalf("var after closed single quote got %#v", rAfterSQ)
		}

		// Digit after $ ($1) is not a legal variable name start
		_, rDigit := runBashCompletion(t, scriptPath, "_k_completion",
			`k get pods $1`, `k get pods '$1'`, 3, varSetup)
		if !slices.Equal(rDigit, []string{"kubectl-fallback"}) {
			t.Fatalf("$1 should not trigger var completion, got %#v", rDigit)
		}

		// Already-closed ${VAR} is no longer completing a variable name
		_, rClosed := runBashCompletion(t, scriptPath, "_k_completion",
			`k get pods ${KCOL_NAME}`, `k get pods '${KCOL_NAME}'`, 3, varSetup)
		if !slices.Equal(rClosed, []string{"kubectl-fallback"}) {
			t.Fatalf("closed ${VAR} should not trigger var completion, got %#v", rClosed)
		}
	})

	t.Run("internal sh-gen locals do not leak into variable completions under set -u", func(t *testing.T) {
		_, allVars := runBashCompletion(t, scriptPath, "_k_completion",
			`k deploy --env $`, `k deploy --env '$'`, 3, "set -u\n"+varSetup)
		for _, leaked := range []string{"$node_name", "$node_opts", "$wc_complete", "$_shgen_engine_loaded", "$_K_COM_DEPLOY", "$cur_raw", "$sub_commands"} {
			if slices.Contains(allVars, leaked) {
				t.Fatalf("internal variable %s leaked into user variable completion", leaked)
			}
		}
		if !slices.Contains(allVars, "$KCOL_NAME") || !slices.Contains(allVars, "$SHGEN_TEST_SECRET") {
			t.Fatalf("expected user variables in bare '$' completion")
		}
	})

	t.Run("interactive TTY displays clean variable names without repeating compound prefixes", func(t *testing.T) {
		script := fmt.Sprintf(`
set -u
source %q
%s
interactive_tty=1
printed=0
legend_buf=""
COLUMNS=80
orig_wordbreaks="$COMP_WORDBREAKS"
cur_raw='$KCOL_NAME,$KCOL_N'
cur_quote=''
prev='='
_shgen_ctx_vars=()
_shgen_complete_var
printf 'REPLIES=%%s\n' "${COMPREPLY[*]}"
printf 'LEGEND=%%s\n' "$legend_buf"
`, scriptPath, varSetup)
		cmd := exec.Command("bash", "--norc", "--noprofile", "-c", script)
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash failed under set -u: %v\n%s", err, string(raw))
		}
		out := string(raw)
		if !strings.Contains(out, "REPLIES=$KCOL_NAME,$KCOL_NAME $KCOL_NAME,$KCOL_NODE") {
			t.Fatalf("unexpected COMPREPLY:\n%s", out)
		}
		legendIdx := strings.Index(out, "LEGEND=")
		legend := out[legendIdx:]
		if !strings.Contains(legend, "$KCOL_NAME") || !strings.Contains(legend, "$KCOL_NODE") {
			t.Fatalf("expected clean $KCOL_NAME and $KCOL_NODE in interactive legend:\n%s", legend)
		}
		if strings.Contains(legend, "$KCOL_NAME,$KCOL_NODE") {
			t.Fatalf("did not expect compound prefix repeated in interactive legend:\n%s", legend)
		}
	})
}
