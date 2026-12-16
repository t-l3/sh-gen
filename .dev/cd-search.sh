# cd-search — sourcable bash function that searches multiple root directories
# for a matching sub-path and changes into the first match.
#
# Usage:
#   source .dev/cd-search.sh
#   source <(sh-gen -q .dev/cd-search.sh)
#
#   cd-search /data/src "$HOME/src" t-l3/sh-gen
#
# Alias example:
#   alias src="cd-search /data/src $HOME/src"
#   alias game="cd-search /data/steam/steamapps/common $HOME/.local/share/Steam/steamapps/common"
#   complete -F _cd_search_alias src game

# Define the root CLI module and its single repeatable positional argument.
# @shgen module   cd-search Search multiple root directories and cd into a matching sub-path
# @shgen argument parent=cd-search position=1 repeatable=true complete=cd-search-paths path Search root directory (absolute path) or target sub-path

# Path/sub-path completion validation (option=nospace keeps the cursor right
# after a trailing '/' so you can keep pressing <TAB> to drill deeper):
#   - For the 1st argument ($cword == 1) or any word starting with '/', complete
#     absolute directories.
#   - Otherwise, if the previous argument was an absolute root path, aggregate
#     matching subdirectories across all preceding roots (${words[@]:1:cword-1}).
#   - Escape spaces with sed so compgen -W keeps multi-word directory names intact.
#
# @shgen validation option=nospace cd-search-paths \
#if [[ $cword -eq 1 || "$cur" == /* ]]; then \
#    ls -1d "${cur:-/}"*/ 2>/dev/null \
#elif [[ "${words[cword-1]}" == /* ]]; then \
#    for dir in "${words[@]:1:cword-1}"; do \
#        ( \
#            if cd "$dir" 2>/dev/null; then \
#                ls -1d "$cur"*/ 2>/dev/null \
#            fi \
#        ) \
#    done | sort -u \
#fi | sed 's/ /\\ /g'

# Alias completion shim: bash does not automatically expand aliases before
# running programmable completion. This helper looks up the alias in
# BASH_ALIASES, splices its expanded words into COMP_WORDS/COMP_CWORD/COMP_LINE,
# delegates to the sh-gen generated _cd_search_completion, then restores state.
#
# @shgen external _cd_search_alias() { \
#    local alias_def="${BASH_ALIASES[${COMP_WORDS[0]}]:-}" \
#    if [[ -z "$alias_def" ]]; then \
#        _cd_search_completion "$@" \
#        return \
#    fi \
# \
#    local -a orig_words=("${COMP_WORDS[@]}") alias_words=() \
#    local orig_cword=$COMP_CWORD \
#    local orig_line="$COMP_LINE" \
#    local orig_point=$COMP_POINT \
# \
#    eval "alias_words=($alias_def)" \
#    COMP_WORDS=("${alias_words[@]}" "${orig_words[@]:1}") \
#    COMP_CWORD=$((orig_cword + ${#alias_words[@]} - 1)) \
#    COMP_LINE="${alias_def}${orig_line#"${orig_words[0]}"}" \
#    COMP_POINT=$((orig_point + ${#alias_def} - ${#orig_words[0]})) \
# \
#    _cd_search_completion "$@" \
# \
#    COMP_WORDS=("${orig_words[@]}") \
#    COMP_CWORD=$orig_cword \
#    COMP_LINE="$orig_line" \
#    COMP_POINT=$orig_point \
#}

cd-search() {
    if (( $# == 0 )); then
        echo "Usage: cd-search <root-dir>... [sub-path]" >&2
        return 1
    fi

    # Extract the final positional argument. The space before -1 is required so
    # bash treats it as a negative slice offset rather than a default value.
    local target="${@: -1}"
    local dir

    # If the final argument is itself an absolute path (e.g. calling an alias
    # like `src` with no sub-path), cd into the first search root that exists.
    if [[ "$target" == /* ]]; then
        for dir in "$@"; do
            if [[ -d "$dir" ]]; then
                cd -- "$dir"
                return
            fi
        done
    else
        # "${@:1:$#-1}" expands to every argument except the final target.
        for dir in "${@:1:$#-1}"; do
            if [[ -d "$dir/$target" ]]; then
                cd -- "$dir/$target"
                return
            fi
        done
    fi

    echo "cd-search: '$target' not found" >&2
    return 1
}
