---
name: shgen_annotate
description: >-
  Review an existing CLI codebase and add minimal, non-intrusive @shgen comment
  annotations directly to its CLI handling code to generate rich Bash completion
  scripts (including simple validations) via sh-gen, plus a maintainer
  regeneration script and brief sh-gen documentation. Use when a user wants to
  annotate a CLI's source code in place for sh-gen Bash completions.
---

# shgen_annotate — Annotate CLI Source Code for `sh-gen`

Add minimal, comment-only `@shgen` annotations to an existing CLI codebase so
maintainers and users can generate rich, contextual Bash completion scripts
using [`sh-gen`](https://github.com/t-l3/sh-gen) without altering application
behavior.

---

## Non-Negotiable Principles

1. **Least intrusive possible**:
   - `@shgen` annotations live **strictly in comments**. Never refactor,
     reformat, rename, or alter executable code, control flow, exports,
     dependencies, or build/CI pipelines just to accommodate annotations.
   - Match each file's native comment syntax (`#`, `//`, `--`, `;`, `/* */`)
     and respect existing linters/formatters (e.g. don't break Go doc comments,
     JSDoc/TSDoc blocks, Python docstrings, or `shellcheck`).
2. **Respect external codebases**:
   - Assume the repository belongs to other developers/maintainers. Keep diffs
     tight, idiomatic, easy to review in a PR, and free of unrelated edits or
     leftover temporary files.
3. **Simple, pragmatic validations — never over-engineer**:
   - Validation scripts should be short, readable, and low-maintenance.
   - A tiny static list like `echo -e "json\nyaml\ntable"` (or
     `echo -e "option1\noption2\noption3"`) is completely acceptable and
     preferred for flags/arguments with a small set of fixed options.
   - For dynamic options, prefer simple one-liners using the CLI itself or
     standard tools shipped on most Linux distributions (`jq`, `awk`, `sed`,
     `cut`, `grep`, `ls`, `sort`).
   - Do **not** write complex multi-stage parsers, install niche tools, or
     introduce slow/brittle lookups when `complete=file`, `complete=none`, or a
     short static list is cleaner.
4. **Always plan and ask for user go-ahead before editing**:
   - Never modify or create files until you have reviewed the CLI code, surfaced
     any non-obvious trade-offs, presented a concise plan, and received the
     user's confirmation.

---

## Workflow

### Phase 1: Inspect the CLI Codebase

1. Locate the CLI entrypoint(s) and command/flag parsing code (e.g. Bash
   `case`/`getopts`, Go `flag`/`cobra`/`urfave/cli`, Python
   `argparse`/`click`/`typer`, Node/TS `commander`/`yargs`, Rust `clap`, etc.).
2. Map the full user-facing CLI surface:
   - Program/binary name(s) and brief top-level description.
   - Module/subcommand hierarchy (including any nested sub-modules and any
     duplicate subcommand names across branches that need `/`-qualified
     `parent=` paths).
   - Flags: long name, short/alternate name (`alternate=`), whether boolean
     (omit `complete=`) or value-taking (`complete=file|none|<validation>`),
     and whether repeatable (`repeatable=true`).
   - Positional arguments: 1-based `position=N`, meaningful name, optional
     `repeatable=true`, and completion mode.
   - Wrapper/passthrough behavior (if the CLI wraps another tool like `kubectl`,
     `docker`, or `git`, note it for `wildcard` + `masquerade=`).
3. Identify validation candidates for value-taking flags and positionals:
   - Fixed enums/choices defined in code → simple static `validation`.
   - File or directory paths → built-in `complete=file`.
   - Free-form text, secrets, arbitrary IDs, URLs, counts → built-in
     `complete=none` (critical so `sh-gen` knows the flag consumes a value).
   - Dynamic resources easily listed via the CLI or standard Linux tools (e.g.
     `jq`, `awk`, `sed`) → simple dynamic `validation`.
4. Check repository conventions:
   - Existing script locations (`scripts/`, `bin/`, `hack/`, `completions/`),
     documentation (`README.md`, `docs/`), and test/lint commands.
   - Check whether docs/tests contain literal `@shgen` text so the
     regeneration script targets specific source paths instead of `.`.

### Phase 2: Assess Best Approach & Trade-Offs

Before proposing changes, evaluate where more than one reasonable option exists
so the user can steer decisions:

- **Annotation placement**:
  - *Inline beside each command/flag handler* — best when definitions are
    readable and stable (e.g. Bash `case` blocks, Go `flag` registrations,
    dedicated command files), keeping annotations close to the code they
    describe.
  - *Compact header/section comment block per CLI file* — better when flags or
    commands are generated dynamically, table-driven, macro-heavy, or formatted
    in ways where inline comments would add visual clutter or fight linters.
- **Validation scope**:
  - Call out any dynamic validations that assume external utilities (like `jq`)
    or invoke the CLI/network at `<TAB>` time, offering static or
    `complete=none` alternatives if the user prefers zero runtime dependencies
    or offline completion.
- **Command coverage**:
  - Whether to include hidden, deprecated, or internal/debug commands or limit
    annotations to primary user-facing commands.
- **Generation & repository layout**:
  - Where to place the maintainer regeneration script (e.g.
    `scripts/generate-completions.sh` or `completions/regen.sh`).
  - Whether to commit a generated standalone `.bash` completion file (e.g.
    `completions/<cli>.bash`) or generate/install on demand via the script.
  - Whether to pass `--grouped` (`-g`) to group modules/commands/arguments in
    the interactive legend.
  - Where to document `sh-gen` usage (e.g. a short "Shell Completion" section
    in `README.md` or a dedicated `completions/README.md`).

### Phase 3: Present Plan & Request Go-Ahead (STOP Gate)

Present a concise, scannable summary to the user **before modifying or creating
any files**:

1. **CLI summary**: Program name, hierarchy overview (modules/commands/flags/
   positionals), and any wrapper/passthrough handling.
2. **Files to modify / create**:
   - Source files to receive comment-only `@shgen` annotations (and chosen
     placement style: inline vs. section block).
   - Regeneration script path and the exact `sh-gen` command it will run.
   - Documentation location (linking to `https://github.com/t-l3/sh-gen`).
   - Generated completion file path (if committing one).
3. **Planned validations**: Short table listing each validation name, static vs.
   dynamic command, and any tool it assumes (e.g. `jq`).
4. **Open decisions / steering options**: Any trade-offs from Phase 2 where you
   want the user's preference, with your recommended default clearly marked.

**Stop and wait for explicit user approval** (and incorporate any adjustments)
before making any edits.

### Phase 4: Apply Minimal `@shgen` Annotations

Once approved:

1. Add comment-only `@shgen` annotations to the agreed source files using each
   file's native comment style.
2. Do **not** modify executable lines, imports, signatures, or unrelated
   whitespace/formatting.
3. Keep descriptions concise (one short phrase, no trailing period needed) so
   `sh-gen`'s interactive legend stays clean and well-aligned.
4. Keep reusable `@shgen validation` definitions tidy (near the root CLI file or
   directly above the command that uses them) and avoid duplicating identical
   validations.

### Phase 5: Add Regeneration Script & `sh-gen` Documentation

1. **Create a maintainer regeneration script** (executable, e.g.
   `scripts/generate-completions.sh`) so maintainers and contributors can
   regenerate completion scripts after future CLI changes **without needing an
   agent**:
   - Pass explicit source file/directory paths to `sh-gen` (avoid `.` if docs,
     skills, or tests could accidentally contain `@shgen` examples).
   - Check if `sh-gen` is installed; if not, exit cleanly with clear install
     and Docker run instructions pointing to `https://github.com/t-l3/sh-gen`.
   - Support regenerating the output file (and optionally `--install` for local
     shell setup).

   Example template (adapt paths, program name, and flags to the target repo):

   ```bash
   #!/usr/bin/env bash
   # Regenerate Bash completions for <cli-name> from @shgen source annotations.
   # Powered by sh-gen: https://github.com/t-l3/sh-gen
   set -euo pipefail

   REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
   OUT_FILE="${1:-$REPO_ROOT/completions/<cli-name>.bash}"

   # Explicit source paths containing @shgen annotations (avoids scanning docs/tests).
   SOURCES=(
     "$REPO_ROOT/cmd"
   )

   if ! command -v sh-gen >/dev/null 2>&1; then
     cat >&2 <<'EOF'
   error: sh-gen is not installed or not on PATH.

   Install sh-gen (https://github.com/t-l3/sh-gen):
     go install github.com/t-l3/sh-gen@latest

   Or run via Docker:
     docker run --rm -v "$PWD:/work" -w /work ghcr.io/t-l3/sh-gen:latest \
       -n <cli-name> -g -o completions/<cli-name>.bash cmd
   EOF
     exit 1
   fi

   mkdir -p "$(dirname "$OUT_FILE")"
   sh-gen -n <cli-name> -g -o "$OUT_FILE" "${SOURCES[@]}"
   echo "Generated Bash completion: $OUT_FILE"
   ```

   *(If the user prefers local `--install` instead of a committed file, adjust
   the script to support `sh-gen -i -n <cli-name> -g "${SOURCES[@]}"`.)*

2. **Add brief, non-intrusive documentation** in the agreed location (e.g. a
   concise "Bash Completion" subsection in `README.md` or
   `completions/README.md`) covering:
   - That completions are generated from `@shgen` source annotations using
     [`sh-gen`](https://github.com/t-l3/sh-gen).
   - How end users load/enable the completion script (e.g.
     `source completions/<cli-name>.bash` or `sh-gen -i ...`).
   - How maintainers update annotations when changing CLI flags/subcommands and
     rerun the regeneration script.

### Phase 6: Verify

1. **If `sh-gen` is installed locally**:
   - Run the regeneration script and confirm it exits `0`.
   - Inspect the top-level legend (`sh-gen -l -g <sources...>`) to verify every
     expected module, command, flag, and description appears cleanly.
   - Validate generated Bash syntax and `set -u` safety:
     ```bash
     bash -n <generated-script>
     bash --norc --noprofile -u -c 'source "<generated-script>"'
     ```
2. **If `sh-gen` is not installed locally**:
   - State this clearly to the user—do not claim generation was tested.
   - Manually audit every `@shgen` line against the syntax rules below and give
     the user the exact command (native or Docker) to run and verify.
3. **Verify zero codebase regression**:
   - Run the target repo's existing test suite, build, or linter (when fast and
     available) and confirm no functional or lint regressions were introduced.
   - Review `git diff` to verify all edits to existing source files are strictly
     comment-only and minimal.

---

## Validation Authoring Guidelines

Keep validations tiny, safe, and easy for any maintainer to read at a glance:

- **Fixed option sets (small enums)** — plain `echo -e` or `printf` is ideal:
  ```bash
  # @shgen validation output-formats  echo -e "json\nyaml\ntable"
  # @shgen validation log-levels      echo -e "debug\ninfo\nwarn\nerror"
  ```
- **Dynamic lists via CLI or standard Linux tools (`jq`, `awk`, `sed`, `cut`, `ls`, `sort`)**:
  ```bash
  # @shgen validation profiles   jq -r '.profiles | keys[]' "$HOME/.mycli/config.json" 2>/dev/null
  # @shgen validation contexts   mycli context list --plain 2>/dev/null
  ```
- **Path/prefix completions** — add `option=nospace` (before the validation name)
  so Bash does not append a space after trailing `/` or prefixes; escape spaces
  with `sed 's/ /\\ /g'` if candidates can contain spaces:
  ```bash
  # @shgen validation option=nospace repo-dirs  ls -1d "$HOME/src/$cur"*/ 2>/dev/null | sed 's#^.*/##; s/ /\\ /g'
  ```
- **Context-dependent validations** — use `sh-gen`'s `local` context variables
  safely under `set -u` (`${VAR:-}`):
  ```bash
  # @shgen validation secret-keys \
  #   local ns_args=(); \
  #   [[ -n "${_MYCLI_ARG_NAMESPACE:-}" ]] && ns_args=(-n "$_MYCLI_ARG_NAMESPACE"); \
  #   mycli get secret "${ns_args[@]}" "${_MYCLI_COM_ARG1:-}" -o json 2>/dev/null | jq -r '.data | keys[]'
  ```
- **Built-in modes instead of custom scripts**:
  - Omit `complete=` → **boolean flag** (does not consume the next word).
  - `complete=file` → Bash filename/directory completion.
  - `complete=none` → **value-taking flag** with no suggestions (free-form
    strings, passwords, arbitrary IDs, numbers).
- **Wrapper CLIs** — delegate to the wrapped tool's own completion instead of
  re-annotating all of its commands:
  ```bash
  # @shgen external _mywrap_kubectl() { type __start_kubectl &>/dev/null || source <(kubectl completion bash 2>/dev/null); __start_kubectl; }
  # @shgen validation kubectl-passthrough  _mywrap_kubectl
  # @shgen wildcard parent=mywrap complete=kubectl-passthrough masquerade=kubectl
  ```
- **What to avoid**:
  - Over-engineered multi-function parsers or fragile scraping scripts.
  - Non-standard tools unlikely to exist on typical Linux systems.
  - Running `eval` on untrusted command-line tokens.
  - Unsuppressed errors on stderr or unset-variable failures under `set -u`.

---

## `@shgen` Annotation Quick Reference

```text
@shgen module     [parent=P] [complete=M] [conditional=C]                                              <name> [description]
@shgen command    [parent=P] [complete=M] [conditional=C]                                              <name> [description]
@shgen argument   [parent=P] [complete=M] [alternate=A] [position=N] [repeatable=bool] [conditional=C] <name> [description]
@shgen wildcard   [parent=P] complete=<validation> [masquerade=<command>] [conditional=C]
@shgen validation [option=nospace]                                                                     <name> <script>
@shgen external                                                                                        <script>
```

### Key Rules & Gotchas

- **Comment prefixes & continuations**: Any line containing `@shgen` is scanned.
  End a line with `\` to continue onto the next line; matching leading comment
  prefixes (`#`, `//`, `--`, `;`, `/*`, `*`) are automatically stripped on
  continuation lines.
- **Root module**: Omit `parent=` on the top-level `module` (its `<name>`
  becomes the default program name unless overridden with `sh-gen -n`).
- **Path-qualified `parent=`**: When multiple branches share a name (e.g.
  `secret list` and `node list`), disambiguate with `/`-separated paths:
  `parent=secret/list` and `parent=node/list`.
- **Short & long flags**: Pair them on one annotation via `alternate=-f --flag`
  rather than creating two separate `argument` annotations.
- **Boolean vs. value-taking flags**: Omitting `complete=` = boolean flag.
  Setting `complete=file`, `complete=none`, or `complete=<validation>` =
  value-taking flag.
- **Positional arguments**: Use 1-based `position=1`, `position=2`, ... with a
  descriptive `<name>`. Set `repeatable=true` if repeatable. (Setting
  `complete=` directly on a `module` or `command` is a shorthand for completing
  its first positional argument.)
- **Conditional completions**: Add `conditional=<script>` (or
  `conditional=!<script>` to invert) on `module`, `command`, `argument`, or
  `wildcard` to hide/show items dynamically based on the exit status (`0` =
  show, non-zero = hide) of a `validation` or `external` function/command.
  Conditional checks run in a subshell with access to context variables and are
  cached per completion invocation.
- **Validation runtime variables**:
  - `$cur`, `$prev`, `$words`, `$cword` — standard Bash completion state.
  - `_<PROG>_COM_<NAME>` — matched module/command token (`<PROG>` is the
    uppercased, sanitized program name, e.g. `my-tool` → `_MY_TOOL_`).
  - `_<PROG>_ARG_<NAME>` — resolved value of a named flag or positional
    (e.g. `--namespace` → `_MY_TOOL_ARG_NAMESPACE`).
  - `_<PROG>_COM_ARG1`, `_<PROG>_COM_ARG2`, ... — positional values after the
    matched node path.
- **Candidates**: `sh-gen` feeds validation stdout into `compgen -W`, so output
  newline-separated single-token candidates (escape internal spaces with
  `sed 's/ /\\ /g'` if needed).
- **`sh-gen` CLI flags**:
  `-o/--output <file>`, `-i/--install`, `-n/--name <name>`, `-g/--grouped`,
  `-l/--legend`, `-q/--quiet`, `-s/--silent`.
- **Project & full docs**: https://github.com/t-l3/sh-gen
