// Package annotation scans source and script files for @shgen annotations.
//
// Supported annotations (each starts with @shgen on any line; trailing '\'
// continues an annotation onto the following line):
//   - module     [parent=P] [complete=M] [conditional=C]                                              <name> [description]
//   - command    [parent=P] [complete=M] [conditional=C]                                              <name> [description]
//   - argument   [parent=P] [complete=M] [alternate=A] [position=N] [repeatable=bool] [conditional=C] <name> [description]
//   - wildcard   [parent=P] [complete=V] [masquerade=CMD] [conditional=C]
//   - validation [option=nospace]                                                                     <name> <script>
//   - external                                                                                        <script>
//
// Option keys may optionally carry a leading '?' (e.g. ?parent=foo).
package annotation

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Kind identifies the type of a parsed @shgen annotation.
type Kind string

const (
	KindModule     Kind = "module"
	KindCommand    Kind = "command"
	KindArgument   Kind = "argument"
	KindValidation Kind = "validation"
	KindExternal   Kind = "external"
	KindWildcard   Kind = "wildcard"
)

// Annotation represents a single parsed @shgen directive.
type Annotation struct {
	Kind        Kind
	Name        string // module, command, argument, or validation name
	Parent      string // optional parent= (supports bare names or path/qualified names)
	Description string // human-readable description (module, command, argument)
	Complete    string // optional complete= (or legacy validate=): "file", "none", or validation name
	Alternate   string // optional alternate= (short/alternate flag name)
	Position    int    // optional position= (1-based positional argument index)
	Repeatable  bool   // optional repeatable= (argument; default false)
	Conditional string // optional conditional= (validation/external check; leading '!' negates)
	NoSpace     bool   // optional option=nospace (validation)
	Masquerade  string // optional masquerade= (wildcard)
	Script      string // shell script body (validation or external; may be multi-line)
	Source      string // source filename passed to Scan
	Line        int    // 1-based starting line number in Source
}

var (
	annotationRe = regexp.MustCompile(`^(.*?)@shgen\s+(.+)$`)
	optRegexes   = map[string]*regexp.Regexp{
		"parent":     optRe("parent"),
		"complete":   optRe("complete"),
		"validate":   optRe("validate"),
		"alternate":  optRe("alternate"),
		"position":    optRe("position"),
		"repeatable":  optRe("repeatable"),
		"conditional": optRe("conditional"),
		"masquerade":  optRe("masquerade"),
	}
	commentPrefixes = []string{"//", "/*", "--", "#", "*", ";"}
)

func optRe(key string) *regexp.Regexp {
	return regexp.MustCompile(`(?:^|\s)\??` + key + `=(\S+)`)
}

// Scan reads r line by line and returns all valid @shgen annotations found.
// Trailing '\' joins continuation lines (stripping a matching leading comment
// prefix on continued lines). Lines with an unrecognised kind or invalid syntax
// are silently skipped so @shgen may appear freely in docs or string literals.
func Scan(r io.Reader, sourceName string) ([]Annotation, error) {
	var annotations []Annotation
	scanner := bufio.NewScanner(r)
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		m := annotationRe.FindStringSubmatch(scanner.Text())
		if m == nil {
			continue
		}

		startLine := lineNum
		prefix := detectCommentPrefix(m[1])
		body, continued := stripContinuation(m[2])
		lines := []string{body}

		for continued && scanner.Scan() {
			lineNum++
			cont := stripCommentPrefix(scanner.Text(), prefix)
			var part string
			part, continued = stripContinuation(cont)
			lines = append(lines, part)
		}

		raw := strings.Join(lines, "\n")
		ann, err := parse(raw)
		if err != nil {
			continue
		}
		ann.Source = sourceName
		ann.Line = startLine
		annotations = append(annotations, ann)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return annotations, nil
}

func detectCommentPrefix(before string) string {
	trimmed := strings.TrimSpace(before)
	for _, p := range commentPrefixes {
		if trimmed == p {
			return p
		}
	}
	return ""
}

func stripCommentPrefix(line, prefix string) string {
	trimmed := strings.TrimLeft(line, " \t")
	if prefix != "" && strings.HasPrefix(trimmed, prefix) {
		return strings.TrimPrefix(trimmed, prefix)
	}
	return line
}

// stripContinuation checks whether s ends with an unescaped trailing '\'.
// If so, it removes the trailing '\' (and any trailing spaces/tabs) and returns true.
func stripContinuation(s string) (string, bool) {
	trimmed := strings.TrimRight(s, " \t\r")
	backslashes := 0
	for i := len(trimmed) - 1; i >= 0 && trimmed[i] == '\\'; i-- {
		backslashes++
	}
	if backslashes%2 == 1 {
		return strings.TrimRight(trimmed[:len(trimmed)-1], " \t"), true
	}
	return trimmed, false
}

func parse(raw string) (Annotation, error) {
	kindStr, rest := splitFirstToken(raw)
	if kindStr == "" {
		return Annotation{}, fmt.Errorf("empty @shgen annotation")
	}

	ann := Annotation{Kind: Kind(strings.ToLower(kindStr))}

	switch ann.Kind {
	case KindExternal:
		ann.Script = strings.TrimSpace(rest)
		return ann, nil

	case KindValidation:
		// Only consume leading option=... tokens so scripts containing '=' stay intact.
		for {
			tok, after := splitFirstToken(rest)
			trimmed := strings.TrimPrefix(tok, "?")
			if !strings.HasPrefix(trimmed, "option=") {
				break
			}
			if strings.EqualFold(strings.TrimPrefix(trimmed, "option="), "nospace") {
				ann.NoSpace = true
			}
			rest = after
		}
		ann.Name, ann.Script = splitFirstTokenPreserveNewlines(rest)
		if ann.Name == "" {
			return Annotation{}, fmt.Errorf("validation annotation requires a name")
		}
		return ann, nil

	case KindWildcard:
		rest = collapseWhitespaceLines(rest)
		ann.Parent, rest = extractOpt(rest, "parent")
		ann.Complete, rest = extractOpt(rest, "complete")
		ann.Masquerade, rest = extractOpt(rest, "masquerade")
		ann.Conditional, _ = extractOpt(rest, "conditional")
		if err := validateConditional(ann.Conditional); err != nil {
			return Annotation{}, err
		}
		return ann, nil

	case KindModule, KindCommand:
		rest = collapseWhitespaceLines(rest)
		ann.Parent, rest = extractOpt(rest, "parent")
		ann.Complete, rest = extractOpt(rest, "complete")
		ann.Conditional, rest = extractOpt(rest, "conditional")
		if err := validateConditional(ann.Conditional); err != nil {
			return Annotation{}, err
		}
		ann.Name, ann.Description = splitFirstToken(rest)
		if ann.Name == "" {
			return Annotation{}, fmt.Errorf("%s annotation requires a name", ann.Kind)
		}
		return ann, nil

	case KindArgument:
		rest = collapseWhitespaceLines(rest)
		ann.Parent, rest = extractOpt(rest, "parent")
		validate, rest := extractOpt(rest, "validate")
		complete, rest := extractOpt(rest, "complete")
		if complete != "" {
			ann.Complete = complete
		} else {
			ann.Complete = validate
		}
		ann.Alternate, rest = extractOpt(rest, "alternate")
		ann.Conditional, rest = extractOpt(rest, "conditional")
		if err := validateConditional(ann.Conditional); err != nil {
			return Annotation{}, err
		}

		if posStr, next := extractOpt(rest, "position"); posStr != "" {
			n, err := strconv.Atoi(posStr)
			if err != nil || n <= 0 {
				return Annotation{}, fmt.Errorf("invalid positional index %q", posStr)
			}
			ann.Position = n
			rest = next
		}

		if repStr, next := extractOpt(rest, "repeatable"); repStr != "" {
			val, err := parseBool(repStr)
			if err != nil {
				return Annotation{}, err
			}
			ann.Repeatable = val
			rest = next
		}

		ann.Name, ann.Description = splitFirstToken(rest)
		if ann.Name == "" {
			return Annotation{}, fmt.Errorf("argument annotation requires a name")
		}
		return ann, nil

	default:
		return Annotation{}, fmt.Errorf("unknown @shgen kind %q", ann.Kind)
	}
}

func collapseWhitespaceLines(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func extractOpt(raw, key string) (val, rest string) {
	re := optRegexes[key]
	m := re.FindStringSubmatchIndex(raw)
	if m == nil {
		return "", raw
	}
	val = raw[m[2]:m[3]]
	rest = strings.TrimSpace(raw[:m[0]] + " " + raw[m[1]:])
	return val, rest
}

func splitFirstToken(s string) (first, rest string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", ""
	}
	idx := strings.IndexFunc(s, unicode.IsSpace)
	if idx == -1 {
		return s, ""
	}
	return s[:idx], strings.TrimSpace(s[idx:])
}

func splitFirstTokenPreserveNewlines(s string) (first, rest string) {
	s = strings.TrimLeft(s, " \t\n\r")
	if s == "" {
		return "", ""
	}
	idx := strings.IndexFunc(s, unicode.IsSpace)
	if idx == -1 {
		return s, ""
	}
	return s[:idx], strings.Trim(s[idx:], " \t\n\r")
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "y", "on":
		return true, nil
	case "false", "0", "no", "n", "off":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean value %q", s)
	}
}

func validateConditional(cond string) error {
	if cond == "" {
		return nil
	}
	target := strings.TrimPrefix(cond, "!")
	if target == "" || strings.ContainsAny(target, ",|") {
		return fmt.Errorf("invalid conditional %q", cond)
	}
	return nil
}
