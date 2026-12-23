// Package generator stages parsed @shgen annotations directly into a
// bash completion script backed by the shared sh-gen runtime engine.
package generator

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"io"
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"text/template"
	"unicode/utf8"

	"github.com/t-l3/sh-gen/internal/annotation"
)

// SpecVersion is the declarative script-to-runtime ABI schema version emitted
// in generated completion scripts via `_shgen_complete --spec=<N>`.
//
//   - v1 (implicit, no --spec flag): sub_modules/sub_commands are 'name|description'
//   - v2 (--spec=2):                 sub_modules/sub_commands are 'name|opts|description'
//
// In all versions, `flags` ('name|alt|complete|opts|description') and
// `positionals` ('pos|name|complete|opts|description') keep `opts` as a
// comma-separated extensible token list and `description` as the final field so
// free-form descriptions containing '|' remain intact.
const SpecVersion = 2

// Version is the semantic version of sh-gen (e.g. "v1.0.1"), optionally
// injected at build time via:
//
//	-ldflags="-X github.com/t-l3/sh-gen/internal/generator.Version=v1.0.1"
//
// When left as "dev" (or empty), RuntimeVersion falls back to a clean module
// release version from Go build info if present, or "dev+<short-hash>" derived
// from the embedded runtime script.
var Version = "dev"

var cleanSemverRe = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// RuntimeVersion returns the version identifier stamped into the generated
// bash runtime guard.
func RuntimeVersion() string {
	v := strings.TrimSpace(Version)
	if v != "" && v != "dev" {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok && cleanSemverRe.MatchString(info.Main.Version) {
		return info.Main.Version
	}
	sum := sha256.Sum256([]byte(runtimeEngine))
	return fmt.Sprintf("dev+%x", sum[:4])
}

// IsVersionSatisfied reports whether an already-loaded runtime version in a
// shell satisfies target without requiring a reload.
//
// Rules match the bash guard in runtime.bash:
//   - empty loaded version (pre-versioned runtime) is never satisfied
//   - exact match is always satisfied
//   - mismatched dev+ builds (or dev vs release) are never satisfied
//   - for semantic versions, loaded >= target is satisfied (prevents downgrades)
func IsVersionSatisfied(loaded, target string) bool {
	loaded = strings.TrimSpace(loaded)
	target = strings.TrimSpace(target)
	if loaded == "" {
		return false
	}
	if loaded == target {
		return true
	}
	if strings.HasPrefix(loaded, "dev+") || strings.HasPrefix(target, "dev+") {
		return false
	}
	lmaj, lmin, lpat, okL := parseSemver(loaded)
	tmaj, tmin, tpat, okT := parseSemver(target)
	if !okL || !okT {
		return false
	}
	if lmaj != tmaj {
		return lmaj > tmaj
	}
	if lmin != tmin {
		return lmin > tmin
	}
	return lpat >= tpat
}

func parseSemver(v string) (major, minor, patch int, ok bool) {
	v = strings.TrimPrefix(v, "v")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	patchStr := parts[2]
	if idx := strings.IndexAny(patchStr, "-+"); idx >= 0 {
		patchStr = patchStr[:idx]
	}
	if parts[0] == "" || parts[1] == "" || patchStr == "" {
		return 0, 0, 0, false
	}
	var err error
	if major, err = strconv.Atoi(parts[0]); err != nil || major < 0 {
		return 0, 0, 0, false
	}
	if minor, err = strconv.Atoi(parts[1]); err != nil || minor < 0 {
		return 0, 0, 0, false
	}
	if patch, err = strconv.Atoi(patchStr); err != nil || patch < 0 {
		return 0, 0, 0, false
	}
	return major, minor, patch, true
}

func renderedRuntimeEngine() string {
	return strings.ReplaceAll(strings.TrimSpace(runtimeEngine), "__SHGEN_RUNTIME_VERSION__", RuntimeVersion())
}

//go:embed runtime.bash
var runtimeEngine string

//go:embed template.bash
var bashTemplate string

// RuntimeMode controls how the shared sh-gen runtime engine is referenced
// in the generated completion script.
type RuntimeMode string

const (
	// RuntimeEmbed embeds the guarded runtime engine directly (standalone script).
	RuntimeEmbed RuntimeMode = "embed"
	// RuntimeSource emits a lazy `source <RuntimePath>` line for the shared runtime file.
	RuntimeSource RuntimeMode = "source"
	// RuntimeOmit omits the runtime engine (used when already loaded in the parent shell).
	RuntimeOmit RuntimeMode = "omit"
)

// Options controls completion script generation.
type Options struct {
	ProgramName       string
	UseSemanticGroups bool
	RuntimeMode       RuntimeMode // defaults to RuntimeEmbed when empty
	RuntimePath       string      // required when RuntimeMode == RuntimeSource
	LegendColumns     int         // optional terminal width for fallback legend rendering (defaults to 80)
}

// Result describes metadata about the generated completion script.
type Result struct {
	ProgramName    string
	FuncName       string
	CompletionFunc string
	TopLevelLegend string
}

// RuntimeScript returns the standalone shared sh-gen bash runtime script
// suitable for installing as sh-gen.runtime.sh.
func RuntimeScript() string {
	return "#!/usr/bin/env bash\n" +
		"# Shared sh-gen bash completion runtime engine (" + RuntimeVersion() + ") — generated by sh-gen.\n" +
		"# Do not edit manually.\n\n" +
		renderedRuntimeEngine() + "\n"
}

// scriptData is the single staging structure passed to template.bash.
type scriptData struct {
	ProgramName       string
	FuncName          string
	UpperFuncName     string
	RootDescription   string
	UseSemanticGroups bool
	MaxOptWidth       int
	SpecVersion       int
	RuntimeMode       RuntimeMode
	RuntimePath       string
	RuntimeVersion    string
	RuntimeScript     string
	Externals         []string
	Validations       []validationSpec
	KnownPaths        []string
	Nodes             []nodeSpec
}

type validationSpec struct {
	Name     string
	FuncName string
	Script   string
	NoSpace  bool
}

type itemSpec struct {
	Name        string
	Conditional string
	Opts        string
	Description string
}

type argSpec struct {
	Name        string
	Alternate   string
	Position    int
	Complete    string
	NoSpace     bool
	Repeatable  bool
	Conditional string
	Description string
}

type wildcardSpec struct {
	Complete    string
	Masquerade  string
	Conditional string
	Opts        string
}

type nodeSpec struct {
	Kind        annotation.Kind
	Name        string
	Path        string
	Description string
	Comment     string
	Conditional string
	NodeOpts    string
	ModComplete string
	ModNoSpace  bool
	CmdComplete string
	CmdNoSpace  bool
	SubModules  []itemSpec
	Commands    []itemSpec
	Flags       []argSpec
	Positionals []argSpec
	Wildcard    *wildcardSpec

	// Tree wiring fields used only during staging.
	parent   string
	relPath  string
	fullPath string
	children []*nodeSpec
	commands []*nodeSpec
}

// Generate stages annotations and writes a bash completion script to w.
func Generate(w io.Writer, annotations []annotation.Annotation, opts Options) (Result, error) {
	data, err := stage(annotations, opts)
	if err != nil {
		return Result{}, err
	}

	tmpl, err := template.New("bash").Funcs(templateFuncs).Parse(bashTemplate)
	if err != nil {
		return Result{}, err
	}

	if err := tmpl.Execute(w, data); err != nil {
		return Result{}, err
	}

	return Result{
		ProgramName:    data.ProgramName,
		FuncName:       data.FuncName,
		CompletionFunc: "_" + data.FuncName + "_completion",
		TopLevelLegend: renderTopLevelLegend(data, opts.LegendColumns),
	}, nil
}

func stage(annotations []annotation.Annotation, opts Options) (scriptData, error) {
	unscopedRoot := &nodeSpec{Kind: annotation.KindModule}
	var declaredModules []*nodeSpec
	declaredByKey := make(map[string]*nodeSpec)
	validations := make(map[string]annotation.Annotation)
	var externals []string
	var firstModuleName string

	// Pass 1: register declared modules, validations, and externals.
	for _, ann := range annotations {
		switch ann.Kind {
		case annotation.KindModule:
			if firstModuleName == "" && ann.Name != "" {
				firstModuleName = ann.Name
			}
			key := ann.Parent + "\x00" + ann.Name
			m, ok := declaredByKey[key]
			if !ok {
				m = &nodeSpec{Kind: annotation.KindModule, Name: ann.Name, parent: ann.Parent}
				declaredByKey[key] = m
				declaredModules = append(declaredModules, m)
			}
			m.Description = ann.Description
			m.ModComplete = ann.Complete
			m.Conditional = ann.Conditional

		case annotation.KindValidation:
			if ann.Name == "" {
				return scriptData{}, fmt.Errorf("validation annotation missing name")
			}
			validations[ann.Name] = ann

		case annotation.KindExternal:
			externals = append(externals, ann.Script)
		}
	}

	// Resolve module hierarchy and index by path (supporting path-qualified parents) and bare name.
	modulesByPath := make(map[string]*nodeSpec)
	modulesByName := make(map[string]*nodeSpec)
	wired := make(map[*nodeSpec]bool)

	indexModule := func(m *nodeSpec) {
		if m.relPath != "" {
			if _, ok := modulesByPath[m.relPath]; !ok {
				modulesByPath[m.relPath] = m
			}
		}
		if m.fullPath != "" {
			if _, ok := modulesByPath[m.fullPath]; !ok {
				modulesByPath[m.fullPath] = m
			}
		}
		if m.Name != "" {
			if _, ok := modulesByName[m.Name]; !ok {
				modulesByName[m.Name] = m
			}
		}
	}

	for _, m := range declaredModules {
		if m.parent == "" {
			m.relPath = ""
			m.fullPath = m.Name
			indexModule(m)
			wired[m] = true
		}
	}

	resolveModule := func(ref string, createIfMissing bool) *nodeSpec {
		if ref == "" {
			return unscopedRoot
		}
		if m := lookupByPathOrName(ref, modulesByPath, modulesByName); m != nil {
			return m
		}
		if !createIfMissing {
			return nil
		}
		m := &nodeSpec{Kind: annotation.KindModule, Name: ref, relPath: ref, fullPath: ref}
		indexModule(m)
		return m
	}

	// Wire child modules iteratively so child-before-parent declaration order works.
	for {
		progressed := false
		for _, m := range declaredModules {
			if wired[m] {
				continue
			}
			parent := resolveModule(m.parent, false)
			if parent == nil {
				continue
			}
			attachChildModule(parent, m)
			indexModule(m)
			wired[m] = true
			progressed = true
		}
		if !progressed {
			break
		}
	}
	for _, m := range declaredModules {
		if wired[m] {
			continue
		}
		parent := resolveModule(m.parent, true)
		attachChildModule(parent, m)
		indexModule(m)
		wired[m] = true
	}

	// Pass 2: register commands under their resolved parent modules.
	commandsByPath := make(map[string]*nodeSpec)
	commandsByName := make(map[string]*nodeSpec)

	for _, ann := range annotations {
		if ann.Kind != annotation.KindCommand {
			continue
		}
		parent := resolveModule(ann.Parent, true)
		cmd := &nodeSpec{
			Kind:        annotation.KindCommand,
			Name:        ann.Name,
			Description: ann.Description,
			CmdComplete: ann.Complete,
			Conditional: ann.Conditional,
			parent:      ann.Parent,
			relPath:     joinSlashPath(parent.relPath, ann.Name),
			fullPath:    joinSlashPath(parent.fullPath, ann.Name),
		}
		parent.commands = append(parent.commands, cmd)
		if cmd.relPath != "" {
			if _, ok := commandsByPath[cmd.relPath]; !ok {
				commandsByPath[cmd.relPath] = cmd
			}
		}
		if cmd.fullPath != "" {
			if _, ok := commandsByPath[cmd.fullPath]; !ok {
				commandsByPath[cmd.fullPath] = cmd
			}
		}
		if _, ok := commandsByName[cmd.Name]; !ok {
			commandsByName[cmd.Name] = cmd
		}
	}

	// Pass 3: attach arguments and wildcards using path-qualified or bare parent lookup.
	for _, ann := range annotations {
		switch ann.Kind {
		case annotation.KindArgument:
			arg := argSpec{
				Name:        ann.Name,
				Alternate:   ann.Alternate,
				Position:    ann.Position,
				Complete:    ann.Complete,
				Repeatable:  ann.Repeatable,
				Conditional: ann.Conditional,
				Description: ann.Description,
			}
			var target *nodeSpec
			if ann.Parent == "" {
				target = unscopedRoot
			} else if cmd := lookupByPathOrName(ann.Parent, commandsByPath, commandsByName); cmd != nil {
				target = cmd
			} else {
				target = resolveModule(ann.Parent, true)
			}
			if arg.Position > 0 {
				target.Positionals = append(target.Positionals, arg)
			} else if arg.Name != "" || arg.Alternate != "" {
				target.Flags = append(target.Flags, arg)
			}

		case annotation.KindWildcard:
			mod := resolveModule(ann.Parent, true)
			mod.Wildcard = &wildcardSpec{
				Complete:    ann.Complete,
				Masquerade:  ann.Masquerade,
				Conditional: ann.Conditional,
			}
		}
	}

	programName := resolveProgramName(opts.ProgramName, firstModuleName, declaredModules)
	funcName := sanitizeIdent(programName)

	resolveComplete := func(raw string) (mode string, noSpace bool) {
		raw = strings.TrimSpace(raw)
		switch raw {
		case "", "file", "none":
			return raw, false
		default:
			if v, ok := validations[raw]; ok {
				return "_" + funcName + "_val_" + sanitizeIdent(v.Name), v.NoSpace
			}
			return raw, false
		}
	}

	resolveConditional := func(raw string) (string, error) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return "", nil
		}
		negated := false
		if strings.HasPrefix(raw, "!") {
			negated = true
			raw = strings.TrimSpace(raw[1:])
		}
		if raw == "" || strings.ContainsAny(raw, ",|") {
			return "", fmt.Errorf("invalid conditional %q", raw)
		}
		resolved := raw
		if v, ok := validations[raw]; ok {
			resolved = "_" + funcName + "_val_" + sanitizeIdent(v.Name)
		}
		if negated {
			return "!" + resolved, nil
		}
		return resolved, nil
	}

	// Collect and merge nodes starting from unscoped root + primary root module.
	roots := []*nodeSpec{unscopedRoot}
	if rootMod := selectRootModule(programName, firstModuleName, declaredModules); rootMod != nil {
		roots = append(roots, rootMod)
	}

	nodesByPath := make(map[string]*nodeSpec)
	for _, root := range roots {
		collectNodes("", root, nodesByPath)
	}

	paths := make([]string, 0, len(nodesByPath))
	for p := range nodesByPath {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	runtimeMode := opts.RuntimeMode
	if runtimeMode == "" {
		runtimeMode = RuntimeEmbed
	}

	data := scriptData{
		ProgramName:       programName,
		FuncName:          funcName,
		UpperFuncName:     strings.ToUpper(funcName),
		UseSemanticGroups: opts.UseSemanticGroups,
		SpecVersion:       SpecVersion,
		RuntimeMode:       runtimeMode,
		RuntimePath:       opts.RuntimePath,
		RuntimeVersion:    RuntimeVersion(),
		RuntimeScript:     renderedRuntimeEngine(),
		Externals:         externals,
		KnownPaths:        paths,
	}

	// Sort validations deterministically.
	valNames := make([]string, 0, len(validations))
	for name := range validations {
		valNames = append(valNames, name)
	}
	sort.Strings(valNames)
	for _, name := range valNames {
		v := validations[name]
		data.Validations = append(data.Validations, validationSpec{
			Name:     v.Name,
			FuncName: "_" + funcName + "_val_" + sanitizeIdent(v.Name),
			Script:   v.Script,
			NoSpace:  v.NoSpace,
		})
	}

	// Finalize nodes: resolve completions and generate annotation comments.
	for _, p := range paths {
		n := nodesByPath[p]
		if n.Path == "" && n.Name == "" {
			n.Name = programName
		}
		if n.Path == "" && n.Description != "" {
			data.RootDescription = n.Description
		}
		n.Comment = nodeComment(n)

		if n.ModComplete != "" {
			n.ModComplete, n.ModNoSpace = resolveComplete(n.ModComplete)
		}
		if n.CmdComplete != "" {
			n.CmdComplete, n.CmdNoSpace = resolveComplete(n.CmdComplete)
		}
		if n.Conditional != "" {
			cond, err := resolveConditional(n.Conditional)
			if err != nil {
				return scriptData{}, err
			}
			n.Conditional = cond
			n.NodeOpts = packOpts(false, false, cond)
		}
		for i := range n.SubModules {
			if n.SubModules[i].Conditional != "" {
				cond, err := resolveConditional(n.SubModules[i].Conditional)
				if err != nil {
					return scriptData{}, err
				}
				n.SubModules[i].Conditional = cond
				n.SubModules[i].Opts = packOpts(false, false, cond)
			}
		}
		for i := range n.Commands {
			if n.Commands[i].Conditional != "" {
				cond, err := resolveConditional(n.Commands[i].Conditional)
				if err != nil {
					return scriptData{}, err
				}
				n.Commands[i].Conditional = cond
				n.Commands[i].Opts = packOpts(false, false, cond)
			}
		}
		for i := range n.Flags {
			if n.Flags[i].Complete != "" {
				n.Flags[i].Complete, n.Flags[i].NoSpace = resolveComplete(n.Flags[i].Complete)
			}
			if n.Flags[i].Conditional != "" {
				cond, err := resolveConditional(n.Flags[i].Conditional)
				if err != nil {
					return scriptData{}, err
				}
				n.Flags[i].Conditional = cond
			}
		}
		for i := range n.Positionals {
			if n.Positionals[i].Complete != "" {
				n.Positionals[i].Complete, n.Positionals[i].NoSpace = resolveComplete(n.Positionals[i].Complete)
			}
			if n.Positionals[i].Conditional != "" {
				cond, err := resolveConditional(n.Positionals[i].Conditional)
				if err != nil {
					return scriptData{}, err
				}
				n.Positionals[i].Conditional = cond
			}
		}
		if n.Wildcard != nil {
			n.Wildcard.Complete, _ = resolveComplete(n.Wildcard.Complete)
			if n.Wildcard.Conditional != "" {
				cond, err := resolveConditional(n.Wildcard.Conditional)
				if err != nil {
					return scriptData{}, err
				}
				n.Wildcard.Conditional = cond
				n.Wildcard.Opts = packOpts(false, false, cond)
			}
		}

		data.Nodes = append(data.Nodes, *n)
	}

	data.MaxOptWidth = calculateMaxOptWidth(data.Nodes)
	return data, nil
}

func attachChildModule(parent, child *nodeSpec) {
	child.relPath = joinSlashPath(parent.relPath, child.Name)
	child.fullPath = joinSlashPath(parent.fullPath, child.Name)
	for _, existing := range parent.children {
		if existing.Name == child.Name {
			return
		}
	}
	parent.children = append(parent.children, child)
}

func lookupByPathOrName(ref string, byPath, byName map[string]*nodeSpec) *nodeSpec {
	if n, ok := byPath[ref]; ok {
		return n
	}
	if strings.Contains(ref, "/") {
		suffix := "/" + ref
		var matches []string
		for p := range byPath {
			if strings.HasSuffix(p, suffix) {
				matches = append(matches, p)
			}
		}
		if len(matches) > 0 {
			sort.Strings(matches)
			return byPath[matches[0]]
		}
	}
	return byName[ref]
}

func joinSlashPath(parent, child string) string {
	if parent == "" {
		return child
	}
	if child == "" {
		return parent
	}
	return parent + "/" + child
}

func resolveProgramName(override, firstModule string, declared []*nodeSpec) string {
	if override != "" {
		return override
	}
	if strings.TrimSpace(firstModule) != "" {
		return strings.TrimSpace(firstModule)
	}
	var rootNames []string
	for _, m := range declared {
		if m.parent == "" && m.Name != "" {
			rootNames = append(rootNames, m.Name)
		}
	}
	if len(rootNames) > 0 {
		sort.Strings(rootNames)
		return rootNames[0]
	}
	return "program"
}

func selectRootModule(programName, firstModule string, declared []*nodeSpec) *nodeSpec {
	for _, m := range declared {
		if m.parent == "" && m.Name == programName {
			return m
		}
	}
	if firstModule != "" {
		for _, m := range declared {
			if m.parent == "" && m.Name == firstModule {
				return m
			}
		}
	}
	var roots []*nodeSpec
	for _, m := range declared {
		if m.parent == "" && m.Name != "" {
			roots = append(roots, m)
		}
	}
	if len(roots) > 0 {
		sort.Slice(roots, func(i, j int) bool { return roots[i].Name < roots[j].Name })
		return roots[0]
	}
	return nil
}

func collectNodes(path string, m *nodeSpec, out map[string]*nodeSpec) {
	n := &nodeSpec{
		Kind:        m.Kind,
		Name:        m.Name,
		Path:        path,
		Description: m.Description,
		Conditional: m.Conditional,
		ModComplete: m.ModComplete,
		CmdComplete: m.CmdComplete,
		Flags:       append([]argSpec(nil), m.Flags...),
		Positionals: append([]argSpec(nil), m.Positionals...),
	}
	if m.Wildcard != nil {
		wc := *m.Wildcard
		n.Wildcard = &wc
	}
	for _, sm := range m.children {
		n.SubModules = append(n.SubModules, itemSpec{Name: sm.Name, Conditional: sm.Conditional, Description: sm.Description})
	}
	for _, cmd := range m.commands {
		n.Commands = append(n.Commands, itemSpec{Name: cmd.Name, Conditional: cmd.Conditional, Description: cmd.Description})
	}

	if existing, ok := out[path]; ok {
		existing.SubModules = append(existing.SubModules, n.SubModules...)
		existing.Commands = append(existing.Commands, n.Commands...)
		existing.Flags = append(existing.Flags, n.Flags...)
		existing.Positionals = append(existing.Positionals, n.Positionals...)
		if n.Conditional != "" {
			existing.Conditional = n.Conditional
		}
		if n.ModComplete != "" {
			existing.ModComplete = n.ModComplete
		}
		if n.CmdComplete != "" {
			existing.CmdComplete = n.CmdComplete
		}
		if n.Wildcard != nil {
			existing.Wildcard = n.Wildcard
		}
		if n.Description != "" {
			existing.Description = n.Description
		}
		if n.Name != "" {
			existing.Name = n.Name
		}
	} else {
		out[path] = n
	}

	prefix := path
	if prefix != "" {
		prefix += " "
	}
	for _, sm := range m.children {
		collectNodes(prefix+sm.Name, sm, out)
	}
	for _, cmd := range m.commands {
		collectNodes(prefix+cmd.Name, cmd, out)
	}
}

func nodeComment(n *nodeSpec) string {
	var kindLabel, target string
	switch {
	case n.Path == "":
		kindLabel = "Root"
		target = n.Name
	case n.Kind == annotation.KindCommand:
		kindLabel = "Command"
		target = n.Path
	default:
		kindLabel = "Module"
		target = n.Path
	}
	if n.Description != "" {
		return fmt.Sprintf("%s: %s — %s", kindLabel, target, strings.ReplaceAll(n.Description, "\n", " "))
	}
	return fmt.Sprintf("%s: %s", kindLabel, target)
}

func calculateMaxOptWidth(nodes []nodeSpec) int {
	maxWidth := 1
	for _, n := range nodes {
		for _, sm := range n.SubModules {
			if len(sm.Name) > maxWidth {
				maxWidth = len(sm.Name)
			}
		}
		for _, cmd := range n.Commands {
			if len(cmd.Name) > maxWidth {
				maxWidth = len(cmd.Name)
			}
		}
		for _, a := range n.Flags {
			if l := len(argDisplayLabel(a)); l > maxWidth {
				maxWidth = l
			}
		}
		for _, a := range n.Positionals {
			if l := len(argDisplayLabel(a)); l > maxWidth {
				maxWidth = l
			}
		}
	}
	return maxWidth + 2
}

func argDisplayLabel(a argSpec) string {
	label := strings.TrimSpace(a.Name)
	alt := strings.TrimSpace(a.Alternate)
	if label == "" && alt == "" && a.Position > 0 {
		return "(" + strconv.Itoa(a.Position) + ")"
	}
	if alt != "" {
		if label == "" {
			return alt
		}
		return label + ", " + alt
	}
	return label
}

func sanitizeIdent(s string) string {
	var b bytes.Buffer
	for i, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			if i == 0 && r >= '0' && r <= '9' {
				b.WriteRune('_')
			}
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

var templateFuncs = template.FuncMap{
	"bashQuote": func(s string) string {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	},
	"packItem": func(it itemSpec) string {
		return strings.Join([]string{it.Name, it.Opts, it.Description}, "|")
	},
	"packFlag": func(a argSpec) string {
		return strings.Join([]string{a.Name, a.Alternate, a.Complete, packOpts(a.Repeatable, a.NoSpace, a.Conditional), a.Description}, "|")
	},
	"packPositional": func(a argSpec) string {
		return strings.Join([]string{strconv.Itoa(a.Position), a.Name, a.Complete, packOpts(a.Repeatable, a.NoSpace, a.Conditional), a.Description}, "|")
	},
	"indentScript": func(s string) string {
		lines := strings.Split(s, "\n")
		for i, l := range lines {
			lines[i] = "    " + l
		}
		return strings.Join(lines, "\n")
	},
}

func packOpts(repeatable, noSpace bool, cond string) string {
	var opts []string
	if repeatable {
		opts = append(opts, "repeat")
	}
	if noSpace {
		opts = append(opts, "nospace")
	}
	if cond != "" {
		opts = append(opts, "cond="+cond)
	}
	return strings.Join(opts, ",")
}

// renderTopLevelLegend renders the root node's help legend in pure Go using the
// same layout as runtime.bash, serving as a fallback when bash is unavailable.
func renderTopLevelLegend(data scriptData, cols int) string {
	var root *nodeSpec
	for i := range data.Nodes {
		if data.Nodes[i].Path == "" {
			root = &data.Nodes[i]
			break
		}
	}
	if root == nil {
		return ""
	}

	var b strings.Builder
	printed := false

	if root.Description != "" {
		fmt.Fprintf(&b, "\n%s - %s\n\n  [tab]\tShow contextual help\n", root.Name, root.Description)
		printed = true
	}

	showGroup := func(header string, display []string) {
		if len(display) == 0 {
			return
		}
		if data.UseSemanticGroups && header != "" {
			fmt.Fprintf(&b, "\n%s\n", header)
			printed = true
		}
		if !printed {
			b.WriteByte('\n')
			printed = true
		}
		printColumns(&b, display, cols)
	}

	if len(root.SubModules) > 0 {
		display := make([]string, 0, len(root.SubModules))
		for _, m := range root.SubModules {
			display = append(display, fmt.Sprintf("%*s\t(%s)", data.MaxOptWidth, m.Name, m.Description))
		}
		showGroup("Available modules:", display)
	}

	if len(root.Commands) > 0 {
		display := make([]string, 0, len(root.Commands))
		for _, c := range root.Commands {
			display = append(display, fmt.Sprintf("%*s\t(%s)", data.MaxOptWidth, c.Name, c.Description))
		}
		showGroup("Available commands:", display)
	}

	if len(root.Flags) > 0 {
		display := make([]string, 0, len(root.Flags))
		for _, f := range root.Flags {
			label := f.Name
			if f.Name != "" && f.Alternate != "" {
				label = f.Name + ", " + f.Alternate
			} else if label == "" {
				label = f.Alternate
			}
			display = append(display, fmt.Sprintf("%*s\t(%s)", data.MaxOptWidth, label, f.Description))
		}
		showGroup("Available arguments:", display)
	}

	return b.String()
}

func printColumns(b *strings.Builder, items []string, cols int) {
	if cols <= 0 {
		cols = 80
	}

	maxLen := 0
	for _, item := range items {
		if n := utf8.RuneCountInString(item); n > maxLen {
			maxLen = n
		}
	}
	if maxLen == 0 {
		return
	}

	colWidth := maxLen + 2
	colCount := cols / colWidth
	if colCount < 1 {
		colCount = 1
	}

	count := len(items)
	rowCount := (count + colCount - 1) / colCount
	for r := 0; r < rowCount; r++ {
		for c := 0; c < colCount; c++ {
			idx := c*rowCount + r
			if idx >= count {
				continue
			}
			item := items[idx]
			b.WriteString(item)
			if c < colCount-1 && idx+rowCount < count {
				if pad := colWidth - utf8.RuneCountInString(item); pad > 0 {
					b.WriteString(strings.Repeat(" ", pad))
				}
			}
		}
		b.WriteByte('\n')
	}
}
