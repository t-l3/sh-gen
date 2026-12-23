package annotation

import (
	"strings"
	"testing"
)

func TestScan_ModuleComplete_ParsesValidationOption(t *testing.T) {
	r := strings.NewReader(`# @` + `shgen module complete=src-ls src A helper function to cd to src repos`)

	anns, err := Scan(r, "test.sh")
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(anns) != 1 {
		t.Fatalf("expected 1 annotation, got %d", len(anns))
	}

	ann := anns[0]
	if ann.Kind != KindModule || ann.Name != "src" || ann.Complete != "src-ls" {
		t.Fatalf("unexpected annotation: %#v", ann)
	}
	if ann.Description != "A helper function to cd to src repos" {
		t.Fatalf("unexpected description: %q", ann.Description)
	}
	if ann.Source != "test.sh" || ann.Line != 1 {
		t.Fatalf("unexpected source/line: %q:%d", ann.Source, ann.Line)
	}
}

func TestScan_ModuleParentAfterName(t *testing.T) {
	r := strings.NewReader(`# @` + `shgen module my-tool:deploy parent=my-tool Deploy subcommands`)

	anns, err := Scan(r, "test")
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(anns) != 1 {
		t.Fatalf("expected 1 annotation, got %d", len(anns))
	}

	ann := anns[0]
	if ann.Kind != KindModule || ann.Name != "my-tool:deploy" || ann.Parent != "my-tool" || ann.Description != "Deploy subcommands" {
		t.Fatalf("unexpected annotation: %#v", ann)
	}
}

func TestScan_ValidationOptionNoSpace_AndScriptWithEquals(t *testing.T) {
	r := strings.NewReader(`# @` + `shgen validation option=nospace src-ls kubectl get ns -o custom-columns=NAME:.metadata.name`)

	anns, err := Scan(r, "test")
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(anns) != 1 {
		t.Fatalf("expected 1 annotation, got %d", len(anns))
	}

	ann := anns[0]
	if ann.Kind != KindValidation || ann.Name != "src-ls" || !ann.NoSpace {
		t.Fatalf("unexpected validation annotation: %#v", ann)
	}
	if ann.Script != `kubectl get ns -o custom-columns=NAME:.metadata.name` {
		t.Fatalf("unexpected validation script: %q", ann.Script)
	}
}

func TestScan_ArgumentPositionalAndRepeatable(t *testing.T) {
	r := strings.NewReader(strings.Join([]string{
		`# @` + `shgen argument ?parent=secret ?complete=secret-keys ?position=2 key Secret key name`,
		`# @` + `shgen argument ?parent=deploy ?alternate=-n ?repeatable=true --namespace Namespace`,
		`# @` + `shgen argument parent=deploy validate=legacy-val --legacy Legacy validate alias`,
	}, "\n"))

	anns, err := Scan(r, "test")
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(anns) != 3 {
		t.Fatalf("expected 3 annotations, got %d", len(anns))
	}

	pos := anns[0]
	if pos.Kind != KindArgument || pos.Parent != "secret" || pos.Position != 2 || pos.Complete != "secret-keys" || pos.Name != "key" {
		t.Fatalf("unexpected positional annotation: %#v", pos)
	}

	rep := anns[1]
	if rep.Kind != KindArgument || rep.Name != "--namespace" || rep.Alternate != "-n" || !rep.Repeatable {
		t.Fatalf("unexpected repeatable annotation: %#v", rep)
	}

	leg := anns[2]
	if leg.Kind != KindArgument || leg.Name != "--legacy" || leg.Complete != "legacy-val" {
		t.Fatalf("unexpected legacy validate annotation: %#v", leg)
	}
}

func TestScan_CommandComplete(t *testing.T) {
	r := strings.NewReader(`# @` + `shgen command parent=my-tool complete=targets deploy Deploy app`)

	anns, err := Scan(r, "test")
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(anns) != 1 {
		t.Fatalf("expected 1 annotation, got %d", len(anns))
	}

	ann := anns[0]
	if ann.Kind != KindCommand || ann.Parent != "my-tool" || ann.Name != "deploy" || ann.Complete != "targets" || ann.Description != "Deploy app" {
		t.Fatalf("unexpected command annotation: %#v", ann)
	}
}

func TestScan_WildcardAndExternal(t *testing.T) {
	r := strings.NewReader(strings.Join([]string{
		`# @` + `shgen wildcard parent=my-tool complete=pass masquerade=kubectl`,
		`# @` + `shgen external _helper() { echo ok; }`,
	}, "\n"))

	anns, err := Scan(r, "test")
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(anns) != 2 {
		t.Fatalf("expected 2 annotations, got %d", len(anns))
	}

	if anns[0].Kind != KindWildcard || anns[0].Parent != "my-tool" || anns[0].Complete != "pass" || anns[0].Masquerade != "kubectl" {
		t.Fatalf("unexpected wildcard fields: %#v", anns[0])
	}
	if anns[1].Kind != KindExternal || anns[1].Script != `_helper() { echo ok; }` {
		t.Fatalf("unexpected external fields: %#v", anns[1])
	}
}

func TestScan_InvalidAnnotationsAreIgnored(t *testing.T) {
	r := strings.NewReader(strings.Join([]string{
		`# @` + `shgen unknown something`,
		`# @` + `shgen argument position=0 secret Invalid positional index`,
		`# @` + `shgen argument repeatable=maybe --bad Invalid bool`,
		`# @` + `shgen module root Root module`,
	}, "\n"))

	anns, err := Scan(r, "test")
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(anns) != 1 {
		t.Fatalf("expected 1 valid annotation, got %d: %#v", len(anns), anns)
	}
	if anns[0].Kind != KindModule || anns[0].Name != "root" {
		t.Fatalf("unexpected annotation: %#v", anns[0])
	}
}

func TestScan_MultilineContinuations(t *testing.T) {
	src := strings.Join([]string{
		`# @` + `shgen external _my_passthrough() { \`,
		`#     # Inner comment stays intact \`,
		`#     type __start_kubectl &>/dev/null || true; \`,
		`#     __start_kubectl; \`,
		`# }`,
		`// @` + `shgen argument parent=deploy \`,
		`//     complete=image-tags \`,
		`//     alternate=-t --tag Image tag to deploy`,
		`@` + `shgen validation multi-val \`,
		`    echo "first"; \`,
		`    echo "second"`,
		`# @` + `shgen validation escaped-bs echo "ends with \\"`,
		`# @` + `shgen module root Root`,
	}, "\n")

	anns, err := Scan(strings.NewReader(src), "multi.sh")
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(anns) != 5 {
		t.Fatalf("expected 5 annotations, got %d: %#v", len(anns), anns)
	}

	ext := anns[0]
	if ext.Kind != KindExternal || ext.Line != 1 {
		t.Fatalf("unexpected external annotation: %#v", ext)
	}
	if !strings.Contains(ext.Script, "# Inner comment stays intact") || !strings.Contains(ext.Script, "\n") {
		t.Fatalf("expected multi-line external script with inner comment preserved, got:\n%s", ext.Script)
	}

	arg := anns[1]
	if arg.Kind != KindArgument || arg.Parent != "deploy" || arg.Complete != "image-tags" || arg.Alternate != "-t" || arg.Name != "--tag" || arg.Description != "Image tag to deploy" {
		t.Fatalf("unexpected multi-line argument: %#v", arg)
	}

	val := anns[2]
	if val.Kind != KindValidation || val.Name != "multi-val" || !strings.Contains(val.Script, "echo \"first\";\n") || !strings.Contains(val.Script, "echo \"second\"") {
		t.Fatalf("unexpected multi-line validation: %#v", val)
	}

	// Even number of trailing backslashes must NOT join the next line.
	if anns[3].Kind != KindValidation || anns[3].Name != "escaped-bs" || anns[4].Kind != KindModule || anns[4].Name != "root" {
		t.Fatalf("escaped trailing backslash incorrectly consumed next line: %#v / %#v", anns[3], anns[4])
	}
}

func TestScan_ConditionalOption_AllCompletionKinds(t *testing.T) {
	src := strings.Join([]string{
		`# @` + `shgen module ?conditional=_has_root my-tool Root tool`,
		`# @` + `shgen module parent=my-tool conditional=is-admin admin Admin tools`,
		`# @` + `shgen command parent=my-tool conditional=_is_git_repo commit Commit changes`,
		`# @` + `shgen command parent=my-tool conditional=!is-git-repo init Initialize repo`,
		`# @` + `shgen argument parent=commit conditional=is-prod alternate=-f --force Force commit`,
		`# @` + `shgen argument parent=commit position=1 conditional=_has_targets target Target name`,
		`# @` + `shgen wildcard parent=my-tool complete=pass masquerade=kubectl conditional=_has_kubectl`,
		// Invalid conditionals should be silently skipped by Scan.
		`# @` + `shgen command parent=my-tool conditional=! bad1 Empty negation`,
		`# @` + `shgen command parent=my-tool conditional=a,b bad2 Comma in conditional`,
		`# @` + `shgen command parent=my-tool conditional=a|b bad3 Pipe in conditional`,
	}, "\n")

	anns, err := Scan(strings.NewReader(src), "cond.sh")
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(anns) != 7 {
		t.Fatalf("expected 7 valid annotations, got %d: %#v", len(anns), anns)
	}

	checks := []struct {
		idx  int
		kind Kind
		name string
		cond string
	}{
		{0, KindModule, "my-tool", "_has_root"},
		{1, KindModule, "admin", "is-admin"},
		{2, KindCommand, "commit", "_is_git_repo"},
		{3, KindCommand, "init", "!is-git-repo"},
		{4, KindArgument, "--force", "is-prod"},
		{5, KindArgument, "target", "_has_targets"},
		{6, KindWildcard, "", "_has_kubectl"},
	}
	for _, tc := range checks {
		got := anns[tc.idx]
		if got.Kind != tc.kind || got.Name != tc.name || got.Conditional != tc.cond {
			t.Fatalf("ann[%d] = %#v, want kind=%q name=%q conditional=%q", tc.idx, got, tc.kind, tc.name, tc.cond)
		}
	}
}
