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

func cdSearchScriptPath() string {
	return filepath.Join("..", "..", ".dev", "cd-search.sh")
}

func setupCdSearchFixture(t *testing.T) (baseDir, root1, root2, missingRoot string) {
	t.Helper()
	baseDir = t.TempDir()
	root1 = filepath.Join(baseDir, "root1")
	root2 = filepath.Join(baseDir, "root2")
	missingRoot = filepath.Join(baseDir, "missing")

	dirs := []string{
		filepath.Join(root1, "t-l3", "other-proj"),
		filepath.Join(root1, "acme", "web"),
		filepath.Join(root1, "shared", "only-in-1"),
		filepath.Join(root1, "Elden Ring", "Game"),
		filepath.Join(root2, "t-l3", "sh-gen"),
		filepath.Join(root2, "shared", "only-in-2"),
		filepath.Join(root2, "personal", "notes"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	if err := os.WriteFile(filepath.Join(root1, "README.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	return baseDir, root1, root2, missingRoot
}

func TestCdSearch_GeneratedCompletion(t *testing.T) {
	baseDir, root1, root2, missingRoot := setupCdSearchFixture(t)

	f, err := os.Open(cdSearchScriptPath())
	if err != nil {
		t.Fatalf("opening cd-search.sh: %v", err)
	}
	anns, err := annotation.Scan(f, cdSearchScriptPath())
	f.Close()
	if err != nil {
		t.Fatalf("scanning cd-search.sh: %v", err)
	}
	anns = append(anns, annotation.Annotation{Kind: annotation.KindExternal, Script: bashCompWordsHelper()})
	compFile := generateScriptFile(t, anns, Options{})

	t.Run("first arg completes absolute directories", func(t *testing.T) {
		prefix := filepath.Join(baseDir, "root")
		_, got := runBashCompletion(t, compFile, "_cd_search_completion",
			"cd-search "+prefix, fmt.Sprintf("cd-search %q", prefix), 1, "")

		want := []string{root1 + "/", root2 + "/"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("subsequent arg starting with slash completes additional absolute paths", func(t *testing.T) {
		prefix := filepath.Join(baseDir, "root")
		_, got := runBashCompletion(t, compFile, "_cd_search_completion",
			"cd-search "+root1+" "+prefix, fmt.Sprintf("cd-search %q %q", root1, prefix), 2, "")

		want := []string{root1 + "/", root2 + "/"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("final arg completes deduplicated matching sub-paths across all search roots", func(t *testing.T) {
		_, got := runBashCompletion(t, compFile, "_cd_search_completion",
			"cd-search "+root1+" "+missingRoot+" "+root2+" ",
			fmt.Sprintf(`cd-search %q %q %q ""`, root1, missingRoot, root2), 4, "")

		slices.Sort(got)
		want := []string{"Elden\\ Ring/", "acme/", "personal/", "shared/", "t-l3/"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("nested sub-path merges directories across roots", func(t *testing.T) {
		_, got := runBashCompletion(t, compFile, "_cd_search_completion",
			"cd-search "+root1+" "+root2+" t-l3/",
			fmt.Sprintf(`cd-search %q %q "t-l3/"`, root1, root2), 3, "")

		slices.Sort(got)
		want := []string{"t-l3/other-proj/", "t-l3/sh-gen/"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("stops completing after a sub-path was supplied", func(t *testing.T) {
		_, got := runBashCompletion(t, compFile, "_cd_search_completion",
			"cd-search "+root1+" t-l3/other-proj ",
			fmt.Sprintf(`cd-search %q "t-l3/other-proj" ""`, root1), 3, "")

		if len(got) != 0 {
			t.Fatalf("expected empty completions after sub-path, got %#v", got)
		}
	})

	t.Run("alias completion shim expands alias roots", func(t *testing.T) {
		setup := fmt.Sprintf("shopt -s expand_aliases\nalias src=%q\n", fmt.Sprintf("cd-search %s %s", root1, root2))

		_, nested := runBashCompletion(t, compFile, "_cd_search_alias",
			"src t-l3/", `src "t-l3/"`, 1, setup)
		slices.Sort(nested)
		want := []string{"t-l3/other-proj/", "t-l3/sh-gen/"}
		if !slices.Equal(nested, want) {
			t.Fatalf("alias completion got %#v, want %#v", nested, want)
		}
	})
}

func TestCdSearch_QuotedAndSpacedCompletion(t *testing.T) {
	baseDir := t.TempDir()
	root1 := filepath.Join(baseDir, "root1")
	root2 := filepath.Join(baseDir, "root2")
	spacedRoot := filepath.Join(baseDir, "my roots")

	dirs := []string{
		filepath.Join(root1, "my cool project", "sub dir"),
		filepath.Join(root2, "my cool other project", "nested"),
		filepath.Join(spacedRoot, "space root project"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	f, err := os.Open(cdSearchScriptPath())
	if err != nil {
		t.Fatalf("opening cd-search.sh: %v", err)
	}
	anns, err := annotation.Scan(f, cdSearchScriptPath())
	f.Close()
	if err != nil {
		t.Fatalf("scanning cd-search.sh: %v", err)
	}
	anns = append(anns, annotation.Annotation{Kind: annotation.KindExternal, Script: bashCompWordsHelper()})
	compFile := generateScriptFile(t, anns, Options{})
	aliasSetup := fmt.Sprintf("shopt -s expand_aliases\nalias src=%q\n", fmt.Sprintf("cd-search %s %s", root1, root2))

	t.Run("unquoted completion escapes spaces and continues on backslash-escaped prefix", func(t *testing.T) {
		_, got := runBashCompletion(t, compFile, "_cd_search_alias",
			"src my", `src my`, 1, aliasSetup)
		slices.Sort(got)
		want := []string{`my\ cool\ other\ project/`, `my\ cool\ project/`}
		if !slices.Equal(got, want) {
			t.Fatalf("unquoted partial got %#v, want %#v", got, want)
		}

		_, cont := runBashCompletion(t, compFile, "_cd_search_alias",
			`src my\ cool\ o`, `src 'my\ cool\ o'`, 1, aliasSetup)
		wantCont := []string{`my\ cool\ other\ project/`}
		if !slices.Equal(cont, wantCont) {
			t.Fatalf("backslash-escaped continuation got %#v, want %#v", cont, wantCont)
		}
	})

	t.Run("double-quoted completion keeps spaces unescaped and drills on closed quotes", func(t *testing.T) {
		_, got := runBashCompletion(t, compFile, "_cd_search_alias",
			`src "my`, `src '"my'`, 1, aliasSetup)
		slices.Sort(got)
		want := []string{"my cool other project/", "my cool project/"}
		if !slices.Equal(got, want) {
			t.Fatalf("double-quoted partial got %#v, want %#v", got, want)
		}

		_, cont := runBashCompletion(t, compFile, "_cd_search_alias",
			`src "my cool p`, `src '"my cool p'`, 1, aliasSetup)
		wantCont := []string{"my cool project/"}
		if !slices.Equal(cont, wantCont) {
			t.Fatalf("double-quoted continuation got %#v, want %#v", cont, wantCont)
		}

		_, drill := runBashCompletion(t, compFile, "_cd_search_alias",
			`src "my cool project/"`, `src '"my cool project/"'`, 1, aliasSetup)
		wantDrill := []string{`"my cool project/sub dir/"`}
		if !slices.Equal(drill, wantDrill) {
			t.Fatalf("closed double-quoted drill got %#v, want %#v", drill, wantDrill)
		}
	})

	t.Run("single-quoted completion keeps spaces unescaped and drills on closed quotes", func(t *testing.T) {
		_, got := runBashCompletion(t, compFile, "_cd_search_alias",
			`src 'my`, `src "'my"`, 1, aliasSetup)
		slices.Sort(got)
		want := []string{"my cool other project/", "my cool project/"}
		if !slices.Equal(got, want) {
			t.Fatalf("single-quoted partial got %#v, want %#v", got, want)
		}

		_, drill := runBashCompletion(t, compFile, "_cd_search_alias",
			`src 'my cool project/'`, `src "'my cool project/'"`, 1, aliasSetup)
		wantDrill := []string{`'my cool project/sub dir/'`}
		if !slices.Equal(drill, wantDrill) {
			t.Fatalf("closed single-quoted drill got %#v, want %#v", drill, wantDrill)
		}
	})

	t.Run("quoted root with spaces and quoted absolute first arg", func(t *testing.T) {
		_, got := runBashCompletion(t, compFile, "_cd_search_completion",
			fmt.Sprintf(`cd-search "%s" sp`, spacedRoot),
			fmt.Sprintf(`cd-search '"%s"' sp`, spacedRoot), 2, "")
		want := []string{`space\ root\ project/`}
		if !slices.Equal(got, want) {
			t.Fatalf("quoted root completion got %#v, want %#v", got, want)
		}

		prefix := filepath.Join(baseDir, "my")
		_, absGot := runBashCompletion(t, compFile, "_cd_search_completion",
			fmt.Sprintf(`cd-search "%s`, prefix),
			fmt.Sprintf(`cd-search '"%s'`, prefix), 1, "")
		wantAbs := []string{spacedRoot + "/"}
		if !slices.Equal(absGot, wantAbs) {
			t.Fatalf("quoted absolute first arg got %#v, want %#v", absGot, wantAbs)
		}
	})
}

func TestCdSearch_RuntimeBehavior(t *testing.T) {
	_, root1, root2, missingRoot := setupCdSearchFixture(t)
	script := cdSearchScriptPath()

	runBash := func(cmdBody string) (string, error) {
		cmd := exec.Command("bash", "--norc", "--noprofile", "-c", cmdBody)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}

	t.Run("searches roots in order and cds into first matching sub-path", func(t *testing.T) {
		out, err := runBash(fmt.Sprintf(`
source %q
cd-search %q %q %q t-l3/sh-gen
pwd
`, script, root1, missingRoot, root2))
		if err != nil {
			t.Fatalf("cd-search failed: %v\n%s", err, out)
		}
		want := filepath.Join(root2, "t-l3", "sh-gen")
		if out != want {
			t.Fatalf("got pwd %q, want %q", out, want)
		}
	})

	t.Run("no sub-path cds into first existing root", func(t *testing.T) {
		out, err := runBash(fmt.Sprintf(`
source %q
cd-search %q %q %q
pwd
`, script, missingRoot, root1, root2))
		if err != nil {
			t.Fatalf("cd-search failed: %v\n%s", err, out)
		}
		if out != root1 {
			t.Fatalf("got pwd %q, want %q", out, root1)
		}
	})

	t.Run("works via alias", func(t *testing.T) {
		out, err := runBash(fmt.Sprintf(`
shopt -s expand_aliases
source %q
alias src="cd-search %s %s"
src t-l3/sh-gen
pwd
`, script, root1, root2))
		if err != nil {
			t.Fatalf("aliased cd-search failed: %v\n%s", err, out)
		}
		want := filepath.Join(root2, "t-l3", "sh-gen")
		if out != want {
			t.Fatalf("got pwd %q, want %q", out, want)
		}
	})

	t.Run("missing sub-path returns error", func(t *testing.T) {
		out, err := runBash(fmt.Sprintf(`
source %q
cd-search %q %q does-not-exist
`, script, root1, root2))
		if err == nil {
			t.Fatalf("expected error for missing target, got: %q", out)
		}
	})
}
