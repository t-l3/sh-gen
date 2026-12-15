package generator

import (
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
