---
name: shgen_produce
description: >-
  Review an existing CLI (via its source code, --help output, man pages, or
  docs) and produce a separate standalone .txt file with valid @shgen
  annotations reflecting its structure, usage, and simple validations—without
  modifying the CLI's source code—plus a maintainer regeneration script and
  brief sh-gen documentation. Use when a user wants standalone sh-gen
  annotations in a separate text file rather than inline code comments.
---

# shgen_produce — Produce a Standalone `sh-gen` Annotation File

Inspect an existing CLI and author a clean, standalone `.txt` file containing
`@shgen` annotations so maintainers and users can generate rich, contextual Bash
completion scripts using [`sh-gen`](https://github.com/t-l3/sh-gen) **without
touching the CLI's source code**.

---

## Non-Negotiable Principles

1. **Zero source-code intrusion**:
   - Do **not** modify the CLI's source files. All `@shgen` annotations belong
     in a dedicated, human-readable `.txt` file (for example,
     `completions/<cli>.shgen.txt` or `<cli>.shgen.txt`).
2. **Minimal, non-impactful repository footprint**:
   - Assume the repository belongs to other developers/maintainers. Only create
     the agreed annotation `.txt` file, a small regeneration script, brief
     documentation (and the generated completion script if requested). Never
     alter build systems, runtime dependencies, CI workflows, or unrelated files.
3. **Simple, pragmatic validations — never over-engineer**:
   - Validation scripts should be short, readable, and easy to maintain.
   - A simple static list like `echo -e "option1\noption2\noption3"` (or
     `echo -e "json\nyaml\ntable"`) is completely acceptable and preferred for
     flags/arguments with a small set of fixed choices.
   - For dynamic completions, stick to simple one-liners using the CLI itself or
     standard utilities shipped with most Linux distributions (`jq`, `awk`,
     `sed`, `cut`, `grep`, `ls`, `sort`).
   - Do **not** write complex mini-programs, brittle scrapers, or niche tool
     dependencies when `complete=file`, `complete=none`, or a small static list
     does the job cleanly.
4. **Always plan and ask for user go-ahead before creating/editing files**:
   - Review the CLI, assess any non-obvious trade-offs, present a clear summary
     of the plan, and wait for the user's go-ahead (and any steering
     preferences) *before* writing any files.

---

## Workflow

### Phase 1: Inspect the Existing CLI

Gather an accurate picture of the CLI's current structure and usage using
whatever sources are available (preferring the most authoritative source):

1. **Source code (read-only)** if available in the workspace (CLI parser,
   subcommand registrations, flag definitions, enums/constants).
2. **CLI help output / docs** if working from an installed binary or external
   tool:
   - Run read-only help invocations such as `<cli> --help` and
     `<cli> <subcommand> --help` (and nested subcommands), or read man pages /
     local docs.
   - **Safety**: Never execute state-changing or destructive subcommands while
     inspecting a CLI—only invoke `--help` / `-h` / `help` or read static
     files/docs.
3. Map the complete user-facing CLI structure:
   - Program/binary name and concise description.
   - Module/subcommand hierarchy (identifying any shared subcommand names across
     branches that require `/`-qualified `parent=` paths like
     `parent=secret/list`).
   - Global and per-command flags: long name, short/alternate (`alternate=`),
     boolean (omit `complete=`) vs. value-taking (`complete=file|none|<val>`),
     and repeatability (`repeatable=true`).
   - Positional arguments: 1-based `position=N`, clear name, repeatability, and
     completion mode.
   - Wrapper/passthrough behavior if the CLI wraps another command (e.g.
     `kubectl`, `docker`, `git`) → candidate for `wildcard` + `masquerade=`.
4. Identify simple validation opportunities:
   - Small fixed sets of values (formats, levels, actions, environments) →
     static `validation` (`echo -e "..."`).
   - File or directory arguments → built-in `complete=file`.
   - Free-form text, secrets, arbitrary IDs, URLs, numeric inputs → built-in
     `complete=none` (essential so `sh-gen` treats the flag as consuming a
     value).
   - Dynamic resources easily retrieved via the CLI or standard Linux tools
     (`jq`, `awk`, `sed`, `cut`, `ls`) → simple dynamic `validation`.

### Phase 2: Assess Best Approach & Trade-Offs

Identify any decisions without a single obvious answer so the user can guide
them:

- **Annotation `.txt` file path**: e.g. `completions/<cli>.shgen.txt`,
  `docs/completions/<cli>.shgen.txt`, or `<cli>.shgen.txt` matching repo
  conventions.
- **Validation depth & dependencies**: Call out any dynamic validations that
  invoke the CLI at `<TAB>` time or assume tools like `jq`, offering static
  lists or `complete=none` if the user wants zero external dependencies or
  strictly offline completion.
- **Command coverage**: Full CLI surface vs. primary user-facing commands
  (excluding internal/debug/deprecated commands).
- **Output artifacts & grouping**:
  - Whether to commit a generated standalone Bash script (e.g.
    `completions/<cli>.bash`) alongside the `.txt` file or generate/install on
    demand.
  - Whether to enable `--grouped` (`-g`) to group modules/commands/arguments in
    the interactive legend.
- **Regeneration script & docs location**: Where maintainers expect helper
  scripts (`scripts/`, `completions/`) and where to document `sh-gen` usage
  (`README.md`, `completions/README.md`, etc.).

### Phase 3: Present Plan & Request Go-Ahead (STOP Gate)

Present a concise, scannable plan to the user **before creating or modifying
any files**:

1. **CLI summary**: Program name, sources reviewed (codebase / `--help` /
   docs), and an outline of discovered modules, commands, flags, and
   positionals.
2. **Files to create / touch** (confirming zero changes to CLI source code):
   - Standalone `.txt` annotation file path.
   - Regeneration script path and exact `sh-gen` invocation.
   - Documentation location (referencing `https://github.com/t-l3/sh-gen`).
   - Generated completion script path (if committing one).
3. **Planned validations**: Short table showing each validation name, static vs.
   dynamic command, and any tool assumed (e.g. `jq`).
4. **Open decisions / steering options**: Any trade-offs from Phase 2 where the
   user can steer the design, with your recommended default marked.

**Stop and wait for explicit user approval** before creating or editing any
files.

### Phase 4: Write the Standalone `.txt` Annotation File

Once approved, create the `.txt` file cleanly organized with `#` section
headers so future maintainers can scan and update it effortlessly:

1. **Header comment**: CLI name, brief purpose, link to
   `https://github.com/t-l3/sh-gen`, and one-line command to regenerate/test.
2. **Root module**: `@shgen module <cli> <description>`.
3. **Validations (and externals, if any)**: Grouped together at the top with a
   one-line comment explaining each validation so they can be reused cleanly
   across commands.
4. **Global / root-level arguments**: Attached to `parent=<cli>`.
5. **Sub-modules and commands**: Grouped logically with clear divider comments,
   each followed immediately by its arguments/positionals.

Example structure:

```text
# <cli-name>.shgen.txt — sh-gen Bash completion annotations for <cli-name>
# Powered by sh-gen: https://github.com/t-l3/sh-gen
#
# Regenerate:
#   ./scripts/generate-completions.sh
# Or directly:
#   sh-gen -n <cli-name> -g -o completions/<cli-name>.bash completions/<cli-name>.shgen.txt

# -----------------------------------------------------------------------------
# Root module
# -----------------------------------------------------------------------------
# @shgen module <cli-name> Short description of the CLI

# -----------------------------------------------------------------------------
# Validations
# -----------------------------------------------------------------------------
# @shgen validation output-formats echo -e "json\nyaml\ntable"
# @shgen validation log-levels     echo -e "debug\ninfo\nwarn\nerror"

# -----------------------------------------------------------------------------
# Global arguments
# -----------------------------------------------------------------------------
# @shgen argument parent=<cli-name> alternate=-o complete=output-formats --output  Output format
# @shgen argument parent=<cli-name> alternate=-c complete=file           --config  Path to config file
# @shgen argument parent=<cli-name> alternate=-v                         --verbose Enable verbose output

# -----------------------------------------------------------------------------
# Commands
# -----------------------------------------------------------------------------
# @shgen command  parent=<cli-name>                      deploy    Deploy a service
# @shgen argument parent=deploy complete=file            --values  Values file path
# @shgen argument parent=deploy                          --dry-run Preview changes without applying
```

### Phase 5: Add Regeneration Script & `sh-gen` Documentation

1. **Create an executable maintainer regeneration script** (e.g.
   `scripts/generate-completions.sh` or `completions/generate.sh`) so
   maintainers/developers can update the `.txt` file and regenerate completions
   **without needing an agent**:
   - Point `sh-gen` directly at the `.txt` annotation file.
   - Check whether `sh-gen` is on `PATH`; if missing, print clear install and
     Docker instructions linking to `https://github.com/t-l3/sh-gen`.

   Example template (adapt paths, program name, and flags to the target repo):

   ```bash
   #!/usr/bin/env bash
   # Regenerate Bash completions for <cli-name> from its sh-gen annotation file.
   # Powered by sh-gen: https://github.com/t-l3/sh-gen
   set -euo pipefail

   REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
   SPEC_FILE="$REPO_ROOT/completions/<cli-name>.shgen.txt"
   OUT_FILE="${1:-$REPO_ROOT/completions/<cli-name>.bash}"

   if ! command -v sh-gen >/dev/null 2>&1; then
     cat >&2 <<'EOF'
   error: sh-gen is not installed or not on PATH.

   Install sh-gen (https://github.com/t-l3/sh-gen):
     go install github.com/t-l3/sh-gen@latest

   Or run via Docker:
     docker run --rm -v "$PWD:/work" -w /work ghcr.io/t-l3/sh-gen:latest \
       -n <cli-name> -g -o completions/<cli-name>.bash completions/<cli-name>.shgen.txt
   EOF
     exit 1
   fi

   mkdir -p "$(dirname "$OUT_FILE")"
   sh-gen -n <cli-name> -g -o "$OUT_FILE" "$SPEC_FILE"
   echo "Generated Bash completion: $OUT_FILE"
   ```

   *(If the user prefers local `--install`, adjust the script to support
   `sh-gen -i -n <cli-name> -g "$SPEC_FILE"`.)*

2. **Add brief, non-intrusive documentation** in the agreed location (e.g. a
   short "Bash Completion" section in `README.md` or `completions/README.md`)
   that:
   - Links to [`sh-gen`](https://github.com/t-l3/sh-gen) and notes the location
     of the standalone `.txt` annotation file.
   - Shows end users how to source or install the generated completion script.
   - Shows maintainers how to edit the `.txt` file when CLI options change and
     run the regeneration script to rebuild completions.

### Phase 6: Verify

1. **If `sh-gen` is installed locally**:
   - Run the regeneration script and confirm exit code `0`.
   - Run `sh-gen -l -g <spec-file>` and inspect the top-level legend to confirm
     the root description, modules, commands, and global flags match the CLI.
   - Check generated Bash syntax and `set -u` cleanliness:
     ```bash
     bash -n <generated-script>
     bash --norc --noprofile -u -c 'source "<generated-script>"'
     ```
2. **If `sh-gen` is not installed locally**:
   - State this clearly to the user—do not claim generation was tested.
   - Manually audit every `@shgen` line in the `.txt` file against the syntax
     rules below and provide the exact command (native or Docker) to run.
3. Confirm via `git status` / `git diff` that no existing CLI source files were
   modified.

---

## Validation Authoring Guidelines

Keep validations tiny, safe, and easy for any maintainer to read at a glance:

- **Fixed option sets (small enums)** — plain `echo -e` or `printf` is ideal:
  ```bash
  # @shgen validation output-formats  echo -e "json\nyaml\ntable"
  # @shgen validation regions         echo -e "us-east-1\nus-west-2\neu-west-1"
  ```
- **Dynamic lists via CLI or standard Linux tools (`jq`, `awk`, `sed`, `cut`, `ls`, `sort`)**:
  ```bash
  # @shgen validation workspaces  mycli workspace list --json 2>/dev/null | jq -r '.[].name'
  # @shgen validation namespaces  kubectl get namespaces -o custom-columns=NAME:.metadata.name --no-headers 2>/dev/null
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
    strings, secrets, arbitrary IDs, numbers).
- **Wrapper CLIs** — delegate to the wrapped tool's own completion instead of
  duplicating all of its subcommands:
  ```bash
  # @shgen external _mywrap_kubectl() { type __start_kubectl &>/dev/null || source <(kubectl completion bash 2>/dev/null); __start_kubectl; }
  # @shgen validation kubectl-passthrough  _mywrap_kubectl
  # @shgen wildcard parent=mywrap complete=kubectl-passthrough masquerade=kubectl
  ```
- **What to avoid**:
  - Over-engineered bash scripts, heavy parsing pipelines, or exotic tools.
  - Running `eval` on untrusted command-line tokens.
  - Unsuppressed stderr noise or unset-variable failures under `set -u`.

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

- **Plain-text or `#`-commented lines**: `sh-gen` scans any line containing
  `@shgen`. Prefixing lines with `# ` in a `.txt` file keeps notes and
  annotations visually consistent and allows `\` multi-line continuations where
  leading `#` prefixes are automatically stripped.
- **Root module**: Omit `parent=` on the top-level `module` (its `<name>`
  becomes the default program name unless overridden with `sh-gen -n`).
- **Path-qualified `parent=`**: When multiple branches share a name (e.g.
  `secret list` and `node list`), disambiguate with `/`-separated paths:
  `parent=secret/list` and `parent=node/list`.
- **Short & long flags**: Pair them on one annotation via `alternate=-f --flag`
  rather than duplicating as two separate `argument` annotations.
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
