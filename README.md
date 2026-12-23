# sh-gen

**sh-gen** is a bash completion generator that scans source files, scripts, or plain annotation files for `@shgen` annotations, and produces ready-to-source bash completion scripts from the CLI structure they describe.

![Demo of generating completion for a kubectl wrapper using sh-gen](.doc/sh-gen_k.gif)

## Usage

```
sh-gen [flags] <path> [path...]

Usage:

  [tab] Show contextual help

Available arguments:
   --output, -o (Write completion output to a file instead of stdout)
  --install, -i (Store completion output in ~/.config/t-l3/sh-gen/{sh-gen.runtime.sh,[name].comp.sh,[name].lazycomp.sh})
     --name, -n (Override the program name used in the generated completion script)
  --grouped, -g (Group completion output into completion types)
   --legend, -l (Print only the top-level help legend to stdout)
    --quiet, -q (Suppress top-level legend output to stderr)
   --silent, -s (Suppress all non-error output (script + top-level legend))
```

Inputs may be individual files or directories (directories are walked recursively, skipping hidden directories, `node_modules`, `vendor`, and binary files).

By default, `sh-gen` only writes the generated script to `stdout` when no TTY is detected (for example when redirecting to a file or sourcing via process substitution). When invoked directly in an interactive TTY without `--output` or `--legend`, `stdout` prints a commented usage hint instead of dumping the script, while the top-level legend is still printed to `stderr` (unless suppressed with `--quiet` or `--silent`).

Annotations can appear in any file — shell scripts, Go source, Python, plain text — anywhere a line contains `@shgen`. Lines that don't contain a recognised annotation are silently ignored. Any annotation can span multiple lines by ending lines with a trailing `\`; matching leading comment prefixes (`#`, `//`, `--`, `;`, `/*`, `*`) are automatically stripped on continuation lines.

## Annotations

Annotation arguments preceded with a `?` are optional:

```
@shgen module     ?parent=[parent]  ?complete=[mode]  ?conditional=[script]                                                      [name]  [description]
@shgen command    ?parent=[parent]  ?complete=[mode]  ?conditional=[script]                                                      [name]  [description]
@shgen argument   ?parent=[parent]  ?complete=[mode]  ?alternate=[name]  ?position=[index]  ?repeatable=[true|false]  ?conditional=[script]  [name]  [description]
@shgen wildcard   ?parent=[parent]  complete=[validation] ?masquerade=[command] ?conditional=[script]

@shgen validation ?option=nospace   [name]  [script]
@shgen external                     [script]
```

> **Path-qualified parents:** When multiple submodules share a command or submodule name (e.g. `secret list` and `node list`), disambiguate `parent=` with `/`-separated paths such as `parent=secret/list` or `parent=node/list`. Bare names (`parent=deploy`) continue to work whenever unambiguous.

### `module`

A module represents a named grouping of commands and arguments. It forms a node in the completion tree. The root module (no `parent`) becomes the top-level program name.

Modules can be nested using `parent=` to mirror layered CLI structures (e.g. `kubectl`, `docker`, `openssl`, etc.).

You can optionally set `complete=` on a module to provide completion for the module's **first positional argument** (the first token after that module path).

```
@shgen module my-tool    My CLI tool
@shgen module my-tool:deploy  parent=my-tool  Deploy subcommands
@shgen module complete=repos  src  A helper that accepts a repo name
```

See [`validation`](#validation) for info on usage of the `complete=` option, and [`Conditional completions`](#conditional-completions) for hiding modules dynamically with `conditional=`.

### `command`

A command is a subcommand of a module. Attach it to a module with `parent=`. Use `conditional=` to show or hide the command dynamically depending on context.

```
@shgen command parent=my-tool deploy  Build and deploy a service
```

### `argument`

An argument is a flag or positional parameter. It can be attached to a command or module with `parent=`. The argument `name` is required for both flag and positional arguments to uniquely identify the argument's value for [context variables](#validation-context-variables).

You can specify an alternate or short name for named flags using `alternate=`.

```
@shgen argument parent=deploy alternate=-t --tag  Image tag to deploy
```

For positional arguments, set `position=<index>` (1-based) to indicate which positional token the argument definition represents.

Arguments are non-repeatable by default: once a flag has already been used in the current command line, it will not be suggested again. Set `repeatable=true` to allow a flag to continue being suggested after first use.

Arguments support custom completion values ("validation") by setting the optional `complete=` option.
**Boolean vs. value-taking flags:** omitting `complete=` marks a flag as boolean (it does not consume the following word), whereas setting `complete=none`, `complete=file`, or `complete=<validation>` marks it as taking a value (consuming the next word for context variables).
See [`validation`](#validation) for info on usage of the `complete=` option.

Example arguments:

```
@shgen argument parent=deploy complete=image-tags  --tag     Image tag to deploy
@shgen argument parent=deploy complete=file        --values  Path to a values file
@shgen argument parent=deploy complete=none        --secret  A secret value (takes a free-form value, no completion)
@shgen argument parent=deploy                      --dry-run Print plan without deploying (boolean flag)
@shgen argument parent=deploy repeatable=true      --label   Label selector (can be provided multiple times)
@shgen argument parent=deploy position=1           service   Service name positional argument
```

### `validation`

Defines a named completion function. The `[script]` is a shell expression (single-line or multi-line using `\`) that prints newline- or whitespace-separated completion candidates to stdout. Reference it from `module`, `command`, or `argument` annotations using `complete=<name>`.

Add `option=nospace` to suppress bash's trailing space after completing a candidate (useful for path-like or prefix completions):

```
@shgen validation image-tags                  echo -e "latest\nstable\nv1.0.0"
@shgen validation namespaces                  kubectl get namespaces -o jsonpath='{.items[*].metadata.name}'
@shgen validation option=nospace repo-dirs    ls -1d "$HOME"/src/"$cur"*/ 2>/dev/null | sed 's#^.*/##'
```

In `validation` scripts, `cur` is already provided by the generated completion function, enabling reference to the relevant current word as shown below.

```
@shgen validation src-ls  ls -1d "$HOME"/src/"$cur"* 2>/dev/null | sed 's#^.*/##'
@shgen module complete=src-ls src A helper function to cd to src code repos
```

Supported validations:

| `complete=` value | Behaviour |
|--------------------|-----------|
| *(omitted)*        | Boolean / value-less flag; only the flag name is suggested |
| `file`             | Value-taking flag; delegates to bash's default filename completion |
| `none`             | Value-taking flag; suppresses completions after this flag (e.g. free-form strings, passwords) |
| `<validation-name>` | Value-taking flag; calls the named `validation` function to get dynamic candidates |

#### Validation context variables

Generated completion exposes parsed command/argument context to validation scripts as `local` variables (automatically cleaned up after completion returns). The variable prefix is derived from the uppercased, sanitized program name (`_<PROGRAM>_`, e.g. `_K_` for `k` or `_MY_TOOL_` for `my-tool`).

Available variable patterns:

- `_<PROGRAM>_COM_<NAME>`: matched command/module path tokens (e.g. `_K_COM_SECRET` for `k secret ...`)
- `_<PROGRAM>_ARG_<NAME>`: resolved value for known arguments in the current node (space-separated flags, `--flag=value` / `-f=value`, and positional arguments with `position=`)
  - For an `argument` annotation with name `--namespace` -> `_K_ARG_NAMESPACE`
  - For an `argument` annotation with `name=secret` and `position=1` -> `_K_ARG_SECRET`
- `_<PROGRAM>_COM_ARG1`, `_<PROGRAM>_COM_ARG2`, ...: positional values after the matched node path
  - For the secret name in `k secret my-secret ...` -> `_K_COM_ARG1`

Names are sanitized to shell-safe variable names at runtime (uppercased, non `[a-zA-Z0-9_]` converted to `_`).

See the annotations for the `secret` command in [.dev/k](.dev/k) for an example of using validation context variables

### `wildcard`

Defines catch-all completion behaviour for unknown first-level commands (useful for wrapper CLIs).

- `complete=` is required and must point to a `validation` that returns wildcard candidates.
- `parent=` should usually target your root module.
- `masquerade=` is optional; when set, completion is delegated to the registered completion handler for that command once a wildcard candidate is selected.
- `conditional=` is optional; when set, wildcard/masquerade completion is only enabled when the referenced check exits `0` (see [`Conditional completions`](#conditional-completions)).

Example for a kubectl wrapper:

```
@shgen validation kubectl-passthrough __start_kubectl
@shgen wildcard parent=my-kubectl-wrapper complete=kubectl-passthrough masquerade=kubectl
```

This enables:

1. Top-level wildcard command suggestions (e.g. `get`, `describe`, ...)
2. Full delegated completion after selecting one of those commands (e.g. resources, namespaces, flags)

### `external`

Injects a raw bash snippet verbatim into the generated completion script. The `[script]` can be any valid bash — a helper function definition, a variable assignment, or any other setup code that validation scripts or completion logic depends on.

```
@shgen external _my_helper() { some_command 2>/dev/null; }
```

A common use case is preparing helper functions consumed by wildcard validations. For example, a `kubectl` wrapper can provide kubectl's native completion entrypoint:

```
@shgen external _my_kubectl_passthrough() { \
    # Ensure kubectl's completion is loaded, then delegate to it. \
    type __start_kubectl &>/dev/null || source <(kubectl completion bash); \
    __start_kubectl; \
}
```

Then wire passthrough behaviour with `validation` + `wildcard`:

```
@shgen validation kubectl-passthrough  _my_kubectl_passthrough
@shgen wildcard  parent=my-kubectl-wrapper complete=kubectl-passthrough masquerade=kubectl
```

### Conditional completions

Any `module`, `command`, `argument` (flag or positional), or `wildcard` annotation accepts an optional `conditional=<script>` option to dynamically show or hide completion results based on the current environment or command-line context.

- `<script>` can reference either a named [`validation`](#validation) or an [`external`](#external) function / shell command (e.g. `conditional=_my_script` or `conditional=is-prod`).
- Standard shell exit-code test logic applies: **exit `0`** includes/enables the item, while any **non-zero** exit status hides/skips it.
- Prefix with `!` (e.g. `conditional=!is-prod` or `conditional=!_is_git_repo`) to invert the check (show when the script exits non-zero).
- Conditional scripts have full read access to [validation context variables](#validation-context-variables) (`_<PROGRAM>_COM_*`, `_<PROGRAM>_ARG_*`, `_<PROGRAM>_COM_ARG<N>`) as well as `$cur`, `$prev`, `$words`, and `$cword`.
- Each check runs in an isolated subshell with stdout/stderr suppressed (so `exit`, `cd`, or variable assignments inside a check cannot affect your shell) and is cached once per completion invocation.
- Hiding a `module` also hides completions under its descendant commands (falling back to the parent module's `wildcard` if one is active). Conditional checks are also evaluated in `--legend` mode.

```bash
# Using an @shgen external helper function:
# @shgen external _is_git_repo() { git rev-parse --is-inside-work-tree &>/dev/null; }
# @shgen command parent=my-tool conditional=_is_git_repo   commit  Commit changes in the current repo
# @shgen command parent=my-tool conditional=!_is_git_repo  init    Initialize a new repository

# Using an @shgen validation with context variables:
# @shgen validation is-prod [[ "${_MY_TOOL_ARG_ENV:-}" == "prod" ]]
# @shgen argument parent=deploy complete=envs --env         Target environment
# @shgen argument parent=deploy conditional=is-prod  --confirm    Require confirmation in prod
# @shgen argument parent=deploy conditional=!is-prod --hot-reload Enable dev hot reload

# Conditional wildcard passthrough (only when kubectl is installed):
# @shgen external _has_kubectl() { command -v kubectl &>/dev/null; }
# @shgen wildcard parent=my-tool complete=kubectl-passthrough masquerade=kubectl conditional=_has_kubectl
```

## Example

```bash
# @shgen module my-tool  A simple example CLI

# @shgen validation envs  echo -e "dev\nstaging\nprod"

# @shgen command parent=my-tool  deploy  Deploy a service to an environment
# @shgen argument parent=deploy  complete=envs   --env     Target environment
# @shgen argument parent=deploy  complete=file   --config  Path to config file
# @shgen argument parent=deploy                  --dry-run Print plan without deploying
```

Generate and source the completion script (the root legend is printed to `stderr` by default, so redirected/sourced `stdout` remains script-only and safe to evaluate; invoking `sh-gen` directly on a TTY prints a commented usage hint to `stdout` instead):

```bash
# Source directly in the current shell:
. <(sh-gen -n my-tool my-tool.sh)

# Or write to a file (via redirection or --output) and source it:
sh-gen -n my-tool my-tool.sh > my-tool.comp.sh
# or: sh-gen -n my-tool -o my-tool-completion.bash my-tool.sh
source my-tool.comp.sh
my-tool # <TAB><TAB>
```

Output control flags:

- `--legend` / `-l`: print only the top-level help legend to `stdout` (useful directly in a script's `--help` handler, e.g. `sh-gen -l -g "$0"`).
- `--quiet` / `-q`: suppress the root legend (`stderr`) while still emitting `stdout` output (the completion script when redirected/sourced, or the commented hint on a TTY) or the `--output` file.
- `--silent` / `-s`: suppress all non-error terminal output (both `stdout` script/hint output and `stderr` legend output).

### Shared Runtime Engine & `--install`

All `sh-gen` scripts share a single generic bash runtime engine (`_shgen_complete` and helpers). When loaded, the runtime exports `_shgen_engine_loaded="$$"` (the current bash shell PID) and `_shgen_engine_version` (the semantic version stamped at build time, or `dev+<hash>` for local builds). Sourcing a script generated by a newer `sh-gen` version automatically upgrades the runtime in place, while sourcing an older script will not downgrade a newer runtime already loaded in the shell. If you run `sh-gen` to `stdout` from a shell where an equal or newer runtime is already loaded, `sh-gen` omits re-printing the engine; files written via `--output` always remain standalone.

#### Runtime & Script Compatibility

Per-CLI completion scripts are versioned against the shared runtime via `_shgen_complete --spec=<N>` (scripts generated before spec versioning default implicitly to `v1`). All pipe-delimited record types (`sub_modules`, `sub_commands`, `flags`, and `positionals`) place an extensible comma-separated `opts` column before the final free-form `description` field, and node-level variables are initialized with safe defaults in `_shgen_complete`. As a result, older generated completion scripts continue to work unmodified when `sh-gen.runtime.sh` is upgraded in place, even as new annotation options and runtime features are added.

In interactive TTY shells, contextual help legends and multi-match file/value suggestions render inline below the active prompt line and return the cursor to the same prompt line above them (single unique completions complete directly inline without printing a lone suggestion below the prompt). Legends taller than the terminal viewport are truncated inline on the first `<TAB>` with a footer hint, and pressing `<TAB>` again at the same position expands the full legend in scrollable mode above the prompt. Inline output clears automatically on the next `<TAB>`, on `Enter` (via a temporary `DEBUG` trap), or on `Ctrl-C` / next prompt (via a self-reverting `PROMPT_COMMAND` hook that restores `PROMPT_COMMAND`, the `DEBUG` trap, and temporary runtime variables to their original state without modifying `PS0`). Setting `SHGEN_LEGEND_PADDING=1` adds an optional blank buffer row between the prompt and non-truncated inline legends when spare terminal height is available.

#### Shell Variable Completion

In any context where user data is expected — value-taking flag arguments (`complete=file`, `complete=none`, or `complete=<validation>`, both `--flag $VAR` and `--flag=$VAR`), positional arguments (including module/command `complete=` shorthands), and `wildcard` / `masquerade` completions — typing an unescaped `$` (or `${`, `${!`, `${#`) followed by legal Bash variable name characters automatically completes available variable names from your current shell. This works both unquoted and inside double quotes (`"$VAR`), supports compound expressions such as `k get pods -o custom-columns=$KCOL_NAME,$KCOL_NODE,$KCOL_VOL<TAB>`, and is skipped when `$` is backslash-escaped (`\$VAR`) or inside single quotes (`'$VAR`).

When using `--install` / `-i`, `sh-gen` writes three files under `~/.config/t-l3/sh-gen/`:

- `sh-gen.runtime.sh`: shared runtime engine sourced across all installed completions (auto-upgraded in place when a newer version is installed)
- `[name].comp.sh`: minimal declarative completion script for `[name]` (sources `sh-gen.runtime.sh` if not already loaded at that version)
- `[name].lazycomp.sh`: lightweight wrapper that checks whether the real completion function is loaded, sources `[name].comp.sh` if needed, then delegates to that function

See [`example.txt`](.dev/example.txt) for a comprehensive multi-command annotation file modelling a fictional `sh-gen-test` CLI, suitable for manual testing of completion behaviour.

See [my example kubectl wrapper - `k`](.dev/k) for an example of a wrapper script with its own bash completion, in addition to handling the wrapped application's completion too.

See [`cd-search.sh`](.dev/cd-search.sh) for a sourcable bash function example that searches across multiple root directories for a matching sub-path, with repeatable path/sub-path completion and alias completion support.

## Agent Skills

This repository includes two [Agent Skills](https://agentskills.io) under [`skills/`](skills/) that let coding agents generate `sh-gen` completions for existing CLIs with minimal, reviewable changes:

- **[`shgen_annotate`](skills/shgen_annotate/SKILL.md)** — Reviews an existing CLI codebase and adds minimal, comment-only `@shgen` annotations directly alongside its CLI handling code (without altering executable code).
- **[`shgen_produce`](skills/shgen_produce/SKILL.md)** — Reviews an existing CLI (via source code, `--help` output, man pages, or docs) and creates a standalone `.txt` file of `@shgen` annotations without touching the CLI's source files.

Both skills inspect the CLI first, propose simple validations and a summary plan for your approval before making any edits, document `sh-gen` usage, and add a maintainer regeneration script so completions can be rebuilt after future CLI changes without needing an agent.

### Installing the Skills

Using the [`skills`](https://skills.sh) CLI (automatically installs into supported agents such as Antigravity, Claude Code, Codex, Cursor, and Gemini CLI):

```bash
npx skills add t-l3/sh-gen
```

Or copy either skill directory manually into your agent's skills folder:

```bash
# Project-local (shared via git; discovered by Antigravity, Codex, Cursor, Gemini CLI, etc.)
cp -r skills/shgen_annotate skills/shgen_produce /path/to/your-repo/.agents/skills/

# Global / user-level
cp -r skills/shgen_annotate skills/shgen_produce ~/.agents/skills/
```

### Example Usage

Once installed, prompt your coding agent inside the target CLI repository (or workspace):

- *"Use `shgen_annotate` to add `sh-gen` completion annotations to this CLI."*
- *"Use `shgen_produce` to create a standalone `sh-gen` annotation file for `my-cli`."*
