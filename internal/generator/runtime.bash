# --- Shared sh-gen runtime engine ---------------------------------------------

_shgen_runtime_ver='__SHGEN_RUNTIME_VERSION__'
_shgen_need_load=0
if ! declare -F _shgen_complete >/dev/null || [[ -z "${_shgen_engine_version:-}" ]]; then
    _shgen_need_load=1
elif [[ "$_shgen_engine_version" != "$_shgen_runtime_ver" ]]; then
    if [[ "$_shgen_runtime_ver" == dev+* || "$_shgen_engine_version" == dev+* ]]; then
        _shgen_need_load=1
    else
        IFS=. read -r _shgen_lmaj _shgen_lmin _shgen_lpat <<< "${_shgen_engine_version#v}"
        IFS=. read -r _shgen_rmaj _shgen_rmin _shgen_rpat <<< "${_shgen_runtime_ver#v}"
        _shgen_lpat="${_shgen_lpat%%[-+]*}"
        _shgen_rpat="${_shgen_rpat%%[-+]*}"
        if [[ "$_shgen_lmaj$_shgen_lmin$_shgen_lpat$_shgen_rmaj$_shgen_rmin$_shgen_rpat" != *[^0-9]* ]] && \
           [[ -n "$_shgen_lmaj" && -n "$_shgen_lmin" && -n "$_shgen_lpat" && -n "$_shgen_rmaj" && -n "$_shgen_rmin" && -n "$_shgen_rpat" ]]; then
            if (( 10#$_shgen_rmaj > 10#$_shgen_lmaj )) || \
               (( 10#$_shgen_rmaj == 10#$_shgen_lmaj && 10#$_shgen_rmin > 10#$_shgen_lmin )) || \
               (( 10#$_shgen_rmaj == 10#$_shgen_lmaj && 10#$_shgen_rmin == 10#$_shgen_lmin && 10#$_shgen_rpat > 10#$_shgen_lpat )); then
                _shgen_need_load=1
            fi
        else
            _shgen_need_load=1
        fi
    fi
fi

if (( _shgen_need_load )); then

# Append to interactive legend buffer or write directly to stdout.
_shgen_emit() {
    if (( ${interactive_tty:-0} )); then
        legend_buf+="$1"
    else
        printf '%s' "$1"
    fi
}

# Compute visual column width of $1 (expanding 8-column tab stops) into $2.
_shgen_line_width() {
    local _s="$1" _out_var="$2"
    if [[ "$_s" != *$'\t'* ]]; then
        printf -v "$_out_var" '%d' "${#_s}"
        return 0
    fi
    local _w=0 _seg _rest="$_s"
    while [[ "$_rest" == *$'\t'* ]]; do
        _seg="${_rest%%$'\t'*}"
        (( _w += ${#_seg} ))
        (( _w = (_w / 8 + 1) * 8 ))
        _rest="${_rest#*$'\t'}"
    done
    (( _w += ${#_rest} ))
    printf -v "$_out_var" '%d' "$_w"
}

# Helper to restore $? and unset temporary status variable in PROMPT_COMMAND.
_shgen_return_rc() {
    local _r="$1"
    unset _shgen_rc
    return "$_r"
}

# Clear any previously drawn below-prompt legend without leaving the prompt line.
_shgen_clear_legend_inline() {
    unset _shgen_trunc_key
    if (( ${_shgen_legend_active:-0} )); then
        [[ -t 1 ]] && printf '\e7\e[1B\r\e[J\e8'
        _shgen_legend_active=0
    fi
}

# Temporary DEBUG trap: clear any below-prompt legend right before a user
# command executes (ignoring internal completion commands while COMP_LINE is set).
_shgen_debug_clear() {
    local _shgen_dbg_rc=$?
    [[ -n "${COMP_LINE:-}" ]] && return $_shgen_dbg_rc
    if (( ${_shgen_legend_active:-0} )); then
        printf '\e[J'
        _shgen_legend_active=0
    fi
    return $_shgen_dbg_rc
}

# Temporarily attach a DEBUG trap (clears on Enter before command output) and a
# self-reverting PROMPT_COMMAND hook (clears on Ctrl-C / empty Enter and reverts
# PROMPT_COMMAND, DEBUG trap, and all temporary variables back to their exact
# original state). Never touches PS0.
_shgen_install_clear_hooks() {
    if (( ! ${_shgen_hooks_installed:-0} )); then
        local _pc_hook='_shgen_rc=$?; if (( ${_shgen_legend_active:-0} )); then printf "\e[J"; fi; if [[ -n "${_shgen_orig_debug_trap:-}" ]]; then eval "$_shgen_orig_debug_trap"; elif [[ "$(trap -p DEBUG)" == *"'\''_shgen_debug_clear'\''"* ]]; then trap - DEBUG; fi; case "${_shgen_orig_pc_kind:-unset}" in unset) unset PROMPT_COMMAND ;; string) PROMPT_COMMAND="$_shgen_orig_pc_str" ;; array) PROMPT_COMMAND=("${_shgen_orig_pc_arr[@]}") ;; esac; unset _shgen_hooks_installed _shgen_orig_pc_kind _shgen_orig_pc_str _shgen_orig_pc_arr _shgen_orig_debug_trap _shgen_legend_active _shgen_trunc_key; _shgen_return_rc "$_shgen_rc"'
        local _pc_decl
        _pc_decl=$(declare -p PROMPT_COMMAND 2>/dev/null || true)
        if [[ -z "$_pc_decl" ]]; then
            _shgen_orig_pc_kind=unset
            PROMPT_COMMAND="$_pc_hook"
        elif [[ "$_pc_decl" == "declare -a "* ]]; then
            _shgen_orig_pc_kind=array
            _shgen_orig_pc_arr=("${PROMPT_COMMAND[@]}")
            PROMPT_COMMAND=("$_pc_hook" "${PROMPT_COMMAND[@]}")
        else
            _shgen_orig_pc_kind=string
            _shgen_orig_pc_str="$PROMPT_COMMAND"
            if [[ -n "$PROMPT_COMMAND" ]]; then
                PROMPT_COMMAND="${_pc_hook}; ${PROMPT_COMMAND}"
            else
                PROMPT_COMMAND="$_pc_hook"
            fi
        fi
        _shgen_orig_debug_trap=$(trap -p DEBUG)
        _shgen_hooks_installed=1
    fi
    trap '_shgen_debug_clear' DEBUG
}

# Flush buffered interactive legend below the prompt line when it fits in the
# terminal viewport, returning the cursor to the prompt line above. When
# SHGEN_LEGEND_PADDING=1 (or true) and spare vertical space is available, leaves
# one blank buffer row below the prompt so a single wrapped command line does
# not overwrite the legend. When taller than the terminal, truncates inline on
# the first <TAB> (using all available rows) and expands to normal scrollable
# print-and-redraw-below on a repeated <TAB> at the same position.
_shgen_flush_legend() {
    local cols="${COLUMNS:-}"
    [[ -z "$cols" || $cols -le 0 ]] && cols=$(tput cols 2>/dev/null)
    [[ -z "$cols" || $cols -le 0 ]] && cols=80

    local rows="${LINES:-}"
    [[ -z "$rows" || $rows -le 0 ]] && rows=$(tput lines 2>/dev/null)
    [[ -z "$rows" || $rows -le 0 ]] && rows=24

    local body="$legend_buf"
    [[ "$body" == $'\n'* ]] && body="${body#$'\n'}"
    [[ "$body" == *$'\n' ]] && body="${body%$'\n'}"
    if [[ -z "$body" ]]; then
        _shgen_clear_legend_inline
        return 0
    fi

    local -a lines=() line_row_counts=()
    mapfile -t lines <<< "$body"
    local total_rows=0 line w lrows
    for line in "${lines[@]}"; do
        _shgen_line_width "$line" w
        if (( w == 0 )); then
            lrows=1
        else
            lrows=$(( (w + cols - 1) / cols ))
        fi
        line_row_counts+=("$lrows")
        (( total_rows += lrows ))
    done

    local max_rows=$(( rows - 2 ))
    local trunc_key="${COMP_LINE}:${COMP_POINT}"

    if (( total_rows > 0 && total_rows <= max_rows )); then
        unset _shgen_trunc_key
        local pad_rows=0 _pad_opt="${SHGEN_LEGEND_PADDING:-0}"
        if [[ "$_pad_opt" == 1 || "${_pad_opt,,}" == true ]] && (( total_rows < max_rows )); then
            pad_rows=1
            printf '\n\e[J\n'
        else
            printf '\n\e[J'
        fi
        local idx last=$(( ${#lines[@]} - 1 ))
        for (( idx = 0; idx <= last; idx++ )); do
            if (( idx < last )); then
                printf '%s\n' "${lines[idx]}"
            else
                printf '%s' "${lines[idx]}"
            fi
        done
        printf '\e[%dA\r' $(( total_rows + pad_rows ))
        _shgen_legend_active=1
        bind '"\e[0n": redraw-current-line' 2>/dev/null
        printf '\e[5n'
        _shgen_install_clear_hooks
    elif (( max_rows >= 2 )) && [[ "${_shgen_trunc_key:-}" != "$trunc_key" ]]; then
        local content_budget=$(( max_rows - 1 ))
        local -a shown_lines=()
        local idx used_rows=0
        for (( idx = 0; idx < ${#lines[@]}; idx++ )); do
            lrows="${line_row_counts[idx]}"
            if (( used_rows + lrows <= content_budget )); then
                shown_lines+=("${lines[idx]}")
                (( used_rows += lrows ))
            else
                break
            fi
        done
        local remaining_rows=$(( total_rows - used_rows ))
        local footer="... (+${remaining_rows} more lines — press [tab] again for full output)"
        local fw
        _shgen_line_width "$footer" fw
        if (( fw > cols )); then
            footer="... (+${remaining_rows} more, [tab] for full)"
            _shgen_line_width "$footer" fw
            (( fw > cols )) && footer="${footer:0:cols}"
        fi
        shown_lines+=("$footer")
        local shown_rows=$(( used_rows + 1 ))

        printf '\n\e[J'
        local last=$(( ${#shown_lines[@]} - 1 ))
        for (( idx = 0; idx <= last; idx++ )); do
            if (( idx < last )); then
                printf '%s\n' "${shown_lines[idx]}"
            else
                printf '%s' "${shown_lines[idx]}"
            fi
        done
        printf '\e[%dA\r' "$shown_rows"
        _shgen_legend_active=1
        _shgen_trunc_key="$trunc_key"
        bind '"\e[0n": redraw-current-line' 2>/dev/null
        printf '\e[5n'
        _shgen_install_clear_hooks
    else
        _shgen_clear_legend_inline
        printf '%s' "$legend_buf"
        _shgen_legend_active=0
        bind '"\e[0n": redraw-current-line' 2>/dev/null
        printf '\e[5n'
    fi
}

# Finalize interactive legend output (flush new legend or clear stale one).
# Suppresses below-prompt output when Readline is completing a single unique match.
_shgen_finish_interactive() {
    if (( interactive_tty )); then
        if (( printed && ${#COMPREPLY[@]} != 1 )); then
            _shgen_flush_legend
        else
            _shgen_clear_legend_inline
        fi
    fi
}

# Format items into terminal-width-aware columns.
_shgen_print_columns() {
    local -a items=("$@")
    local cols="${COLUMNS:-}"
    [[ -z "$cols" || $cols -le 0 ]] && cols=$(tput cols 2>/dev/null)
    [[ -z "$cols" || $cols -le 0 ]] && cols=80

    local max_len=0 item len
    for item in "${items[@]}"; do
        len=${#item}
        (( len > max_len )) && max_len=$len
    done
    (( max_len == 0 )) && return 0

    local col_width=$((max_len + 2))
    local col_count=$((cols / col_width))
    (( col_count < 1 )) && col_count=1

    local count=${#items[@]}
    local row_count=$(((count + col_count - 1) / col_count))
    local r c idx chunk
    for (( r = 0; r < row_count; r++ )); do
        for (( c = 0; c < col_count; c++ )); do
            idx=$((c * row_count + r))
            (( idx >= count )) && continue
            item="${items[idx]}"
            if (( c == col_count - 1 || idx + row_count >= count )); then
                _shgen_emit "$item"
            else
                printf -v chunk '%-*s' "$col_width" "$item"
                _shgen_emit "$chunk"
            fi
        done
        _shgen_emit $'\n'
    done
}

# Print an optional section header followed by columnar display items.
_shgen_show_group() {
    local header="$1"
    shift
    (( $# == 0 )) && return 0
    if (( use_groups )) && [[ -n "$header" && -z "$cur_raw" && $suppress_local -eq 0 ]]; then
        _shgen_emit $'\n'"$header"$'\n'
        printed=1
    fi
    if (( !printed )); then
        _shgen_emit $'\n'
        printed=1
    fi
    _shgen_print_columns "$@"
}

# Check whether a comma-separated opts field contains a boolean token ($2).
_shgen_has_opt() {
    [[ ",$1," == *",$2,"* ]]
}

# Extract the value of a key=value token ($2) from a comma-separated opts field
# ($1) into variable $3. Returns 0 if present, 1 otherwise.
_shgen_get_opt() {
    local _csv=",$1," _key="$2" _out_var="$3" _rest
    if [[ "$_csv" == *",${_key}="* ]]; then
        _rest="${_csv#*,"${_key}"=}"
        printf -v "$_out_var" '%s' "${_rest%%,*}"
        return 0
    fi
    printf -v "$_out_var" '%s' ""
    return 1
}

# Evaluate a conditional check (function/command name, optionally prefixed with '!').
# Runs in a subshell with output suppressed so exit/cd/variable assignments cannot
# affect the active shell. Returns 0 if the item is allowed, 1 if hidden.
_shgen_check_cond() {
    local _shgen_c_fn="$1"
    [[ -z "$_shgen_c_fn" ]] && return 0
    local _shgen_c_neg=0
    if [[ "$_shgen_c_fn" == '!'* ]]; then
        _shgen_c_neg=1
        _shgen_c_fn="${_shgen_c_fn#!}"
    fi
    [[ -z "$_shgen_c_fn" ]] && return 0
    local _shgen_c_rc=0 _shgen_c_cacheable=0
    if (( ${_shgen_cond_cache_ready:-0} )) && [[ "$_shgen_c_fn" =~ ^[a-zA-Z0-9_.:/-]+$ ]]; then
        _shgen_c_cacheable=1
    fi
    if (( _shgen_c_cacheable )) && [[ -n "${_shgen_cond_cache[$_shgen_c_fn]+x}" ]]; then
        _shgen_c_rc="${_shgen_cond_cache[$_shgen_c_fn]}"
    else
        ( "$_shgen_c_fn" ) >/dev/null 2>&1 || _shgen_c_rc=$?
        if (( _shgen_c_cacheable )); then
            _shgen_cond_cache[$_shgen_c_fn]="$_shgen_c_rc"
        fi
    fi
    if (( _shgen_c_neg )); then
        (( _shgen_c_rc != 0 ))
    else
        (( _shgen_c_rc == 0 ))
    fi
}

# Return 0 if an opts CSV has no cond=<fn> token or its conditional passes.
_shgen_opts_allowed() {
    local _shgen_o_cond=""
    _shgen_get_opt "$1" cond _shgen_o_cond || return 0
    _shgen_check_cond "$_shgen_o_cond"
}

# Check whether a node path's own node_opts conditional passes.
_shgen_check_single_node() {
    local _shgen_sn_path="$1"
    local node_name="" node_desc="" node_opts=""
    local mod_complete="" mod_opts="" cmd_complete="" cmd_opts=""
    local wc_complete="" wc_masquerade="" wc_opts=""
    local -a sub_modules=() sub_commands=() flags=() positionals=()
    "$node_fn" "$_shgen_sn_path" || return 0
    _shgen_opts_allowed "$node_opts"
}

# Decode a sub_modules / sub_commands record using the active spec version:
#   spec v1 (legacy): 'name|description'
#   spec v2+:         'name|opts|description'
# Uses parameter expansion so descriptions containing or ending with '|' stay intact.
_shgen_unpack_item() {
    local _rec="$1" _name_var="$2" _opts_var="$3" _desc_var="$4"
    local _name="" _opts="" _desc="" _rest=""
    if [[ "$_rec" == *'|'* ]]; then
        _name="${_rec%%|*}"
        _rest="${_rec#*|}"
        if (( ${spec_ver:-1} >= 2 )) && [[ "$_rest" == *'|'* ]]; then
            _opts="${_rest%%|*}"
            _desc="${_rest#*|}"
        else
            _desc="$_rest"
        fi
    else
        _name="$_rec"
    fi
    printf -v "$_name_var" '%s' "$_name"
    printf -v "$_opts_var" '%s' "$_opts"
    printf -v "$_desc_var" '%s' "$_desc"
}

# Decode a 5-field pipe-delimited record (flags: 'name|alt|complete|opts|description',
# positionals: 'pos|name|complete|opts|description') preserving any '|' in the final field.
_shgen_unpack_record5() {
    local _rec="$1" _v1="$2" _v2="$3" _v3="$4" _v4="$5" _v5="$6"
    local _f1="" _f2="" _f3="" _f4="" _f5="" _rest="$_rec"
    if [[ "$_rest" == *'|'* ]]; then _f1="${_rest%%|*}"; _rest="${_rest#*|}"; else _f1="$_rest"; _rest=""; fi
    if [[ "$_rest" == *'|'* ]]; then _f2="${_rest%%|*}"; _rest="${_rest#*|}"; else _f2="$_rest"; _rest=""; fi
    if [[ "$_rest" == *'|'* ]]; then _f3="${_rest%%|*}"; _rest="${_rest#*|}"; else _f3="$_rest"; _rest=""; fi
    if [[ "$_rest" == *'|'* ]]; then _f4="${_rest%%|*}"; _f5="${_rest#*|}"; else _f4="$_rest"; _f5=""; fi
    printf -v "$_v1" '%s' "$_f1"
    printf -v "$_v2" '%s' "$_f2"
    printf -v "$_v3" '%s' "$_f3"
    printf -v "$_v4" '%s' "$_f4"
    printf -v "$_v5" '%s' "$_f5"
}

# Match sub_modules / sub_commands entries against $cur and display matching rows.
_shgen_match_items() {
    local header="$1"
    shift
    local -a display=()
    local entry name item_opts desc line
    for entry in "$@"; do
        _shgen_unpack_item "$entry" name item_opts desc
        if [[ "$name" == "$cur"* ]]; then
            _shgen_opts_allowed "$item_opts" || continue
            matched+=("$name")
            printf -v line "%${max_opt_width}s\t(%s)" "$name" "$desc"
            display+=("$line")
        fi
    done
    _shgen_show_group "$header" "${display[@]}"
}

# Safely dequote a raw shell word (supporting incomplete quotes and escapes)
# without eval. Writes the dequoted string to $2 and optionally any unclosed
# quote character ('"' or "'") to $3.
_shgen_dequote() {
    local _raw="$1" _out_var="$2" _quote_var="${3:-}"
    if [[ "$_raw" != *[\'\"\\]* ]]; then
        printf -v "$_out_var" '%s' "$_raw"
        [[ -n "$_quote_var" ]] && printf -v "$_quote_var" '%s' ""
        return 0
    fi
    local _out="" _mode="" _ch _next _i _len=${#_raw}
    for (( _i = 0; _i < _len; _i++ )); do
        _ch="${_raw:_i:1}"
        if [[ -z "$_mode" ]]; then
            if [[ "$_ch" == "'" || "$_ch" == '"' ]]; then
                _mode="$_ch"
            elif [[ "$_ch" == '\' ]]; then
                if (( _i + 1 < _len )); then
                    (( _i++ ))
                    _out+="${_raw:_i:1}"
                fi
            else
                _out+="$_ch"
            fi
        elif [[ "$_mode" == "'" ]]; then
            if [[ "$_ch" == "'" ]]; then
                _mode=""
            else
                _out+="$_ch"
            fi
        else
            if [[ "$_ch" == '"' ]]; then
                _mode=""
            elif [[ "$_ch" == '\' ]]; then
                if (( _i + 1 < _len )); then
                    _next="${_raw:_i+1:1}"
                    case "$_next" in
                        '$'|'`'|'"'|'\'|$'\n')
                            (( _i++ ))
                            _out+="$_next"
                            ;;
                        *)
                            _out+='\'
                            ;;
                    esac
                fi
            else
                _out+="$_ch"
            fi
        fi
    done
    printf -v "$_out_var" '%s' "$_out"
    [[ -n "$_quote_var" ]] && printf -v "$_quote_var" '%s' "$_mode"
}

# Format a completion candidate to match the user's quote style on $cur_raw /
# $cur_quote, storing the result in $2.
_shgen_quote_reply() {
    local _val="$1" _out_var="$2" _esc=""
    if [[ "$cur_quote" == '"' && "$cur_raw" == \"* ]]; then
        _esc="${_val//\\/\\\\}"
        _esc="${_esc//\"/\\\"}"
        _esc="${_esc//\$/\\\$}"
        _esc="${_esc//\`/\\\`}"
        printf -v "$_out_var" '%s' "$_esc"
    elif [[ "$cur_quote" == "'" && "$cur_raw" == \'* ]]; then
        _esc="${_val//\'/\'\\\'\'}"
        printf -v "$_out_var" '%s' "$_esc"
    elif [[ -z "$cur_quote" && ${#cur_raw} -ge 2 && "$cur_raw" == \"*\" ]]; then
        _esc="${_val//\\/\\\\}"
        _esc="${_esc//\"/\\\"}"
        _esc="${_esc//\$/\\\$}"
        _esc="${_esc//\`/\\\`}"
        printf -v "$_out_var" '"%s"' "$_esc"
    elif [[ -z "$cur_quote" && ${#cur_raw} -ge 2 && "$cur_raw" == \'*\' ]]; then
        _esc="${_val//\'/\'\\\'\'}"
        printf -v "$_out_var" "'%s'" "$_esc"
    elif [[ -n "$_val" ]]; then
        printf -v "$_out_var" '%q' "$_val"
    else
        printf -v "$_out_var" '%s' ""
    fi
}

# Detect whether $1 ends with an unescaped shell variable reference in a context
# where Bash performs variable expansion (unquoted or inside double quotes,
# never inside single quotes or $'...' ANSI-C quotes). Supports $VAR, ${VAR,
# ${!VAR, and ${#VAR (including empty prefix right after '$' or '${').
# Writes:
#   $2 = raw prefix up to and including '$' / '${' / '${!' / '${#'
#   $3 = partial variable name after that prefix
#   $4 = 1 if braced (${...), 0 if unbraced ($...)
# Returns 0 if a completable variable reference is active, 1 otherwise.
_shgen_parse_var_cur() {
    local _raw="$1" _prefix_var="$2" _name_var="$3" _braced_var="$4"
    [[ "$_raw" != *'$'* ]] && return 1

    local _mode="" _in_var=0 _var_start=-1
    local _i _len=${#_raw} _ch _next
    for (( _i = 0; _i < _len; _i++ )); do
        _ch="${_raw:_i:1}"
        if [[ "$_mode" == "'" ]]; then
            _in_var=0
            [[ "$_ch" == "'" ]] && _mode=""
        elif [[ "$_mode" == '"' ]]; then
            if [[ "$_ch" == '\' ]]; then
                _in_var=0
                if (( _i + 1 < _len )); then
                    _next="${_raw:_i+1:1}"
                    case "$_next" in
                        '$'|'`'|'"'|'\'|$'\n') (( _i++ )) ;;
                    esac
                fi
            elif [[ "$_ch" == '"' ]]; then
                _mode=""
                _in_var=0
            elif [[ "$_ch" == '$' ]]; then
                if (( _i + 1 < _len )) && [[ "${_raw:_i+1:1}" == '{' ]]; then
                    _in_var=2
                    (( _i++ ))
                    if (( _i + 1 < _len )) && [[ "${_raw:_i+1:1}" == '!' || "${_raw:_i+1:1}" == '#' ]]; then
                        (( _i++ ))
                    fi
                    _var_start=$(( _i + 1 ))
                else
                    _in_var=1
                    _var_start=$(( _i + 1 ))
                fi
            elif (( _in_var )); then
                if (( _i == _var_start )); then
                    [[ "$_ch" == [a-zA-Z_] ]] || _in_var=0
                else
                    [[ "$_ch" == [a-zA-Z0-9_] ]] || _in_var=0
                fi
            fi
        else
            if [[ "$_ch" == '\' ]]; then
                _in_var=0
                (( _i + 1 < _len )) && (( _i++ ))
            elif [[ "$_ch" == "'" ]]; then
                _mode="'"
                _in_var=0
            elif [[ "$_ch" == '"' ]]; then
                _mode='"'
                _in_var=0
            elif [[ "$_ch" == '$' ]]; then
                if (( _i + 1 < _len )) && [[ "${_raw:_i+1:1}" == "'" ]]; then
                    _mode="'"
                    _in_var=0
                    (( _i++ ))
                elif (( _i + 1 < _len )) && [[ "${_raw:_i+1:1}" == '{' ]]; then
                    _in_var=2
                    (( _i++ ))
                    if (( _i + 1 < _len )) && [[ "${_raw:_i+1:1}" == '!' || "${_raw:_i+1:1}" == '#' ]]; then
                        (( _i++ ))
                    fi
                    _var_start=$(( _i + 1 ))
                else
                    _in_var=1
                    _var_start=$(( _i + 1 ))
                fi
            elif (( _in_var )); then
                if (( _i == _var_start )); then
                    [[ "$_ch" == [a-zA-Z_] ]] || _in_var=0
                else
                    [[ "$_ch" == [a-zA-Z0-9_] ]] || _in_var=0
                fi
            fi
        fi
    done

    (( ! _in_var )) && return 1
    printf -v "$_prefix_var" '%s' "${_raw:0:_var_start}"
    printf -v "$_name_var" '%s' "${_raw:_var_start}"
    printf -v "$_braced_var" '%d' "$(( _in_var == 2 ? 1 : 0 ))"
    return 0
}

# Complete shell variable names when $cur_raw ends in an unescaped expandable
# $VAR / ${VAR reference. Returns 0 if variable completion was handled, 1 if
# $cur_raw is not a variable reference.
_shgen_complete_var() {
    local _shgen_v_opts="${1:-}"
    local _shgen_v_prefix="" _shgen_v_name="" _shgen_v_braced=0
    _shgen_parse_var_cur "$cur_raw" _shgen_v_prefix _shgen_v_name _shgen_v_braced || return 1

    local -a _shgen_v_matches=()
    mapfile -t _shgen_v_matches < <(
        set -- "$_shgen_v_name"
        shopt -u localvar_unset 2>/dev/null || true
        unset "${!_shgen_@}" ${_shgen_ctx_vars[@]+"${_shgen_ctx_vars[@]}"} \
            spec_ver var_prefix use_groups max_opt_width node_fn known_paths \
            cur prev words cword orig_wordbreaks printed legend_buf interactive_tty \
            cur_raw cur_quote i deq_word context unrecognized ctx_start p next_path found \
            node_name node_desc node_opts mod_complete mod_opts cmd_complete cmd_opts \
            wc_complete wc_masquerade wc_opts sub_modules sub_commands flags positionals \
            suppress_local matched part key var pos_var word entry flag_part val_part \
            f_name f_alt f_comp f_opts f_desc matched_flag \
            p_idx p_name p_comp p_opts p_desc \
            expect_value expect_target pos_index target_pos pos_match \
            mode opts pre_count 2>/dev/null || true
        compgen -v -- "$1"
    )

    local _shgen_v_reply_prefix="$_shgen_v_prefix"
    local _shgen_v_suffix=""
    (( _shgen_v_braced )) && _shgen_v_suffix='}'

    if [[ "$cur_quote" == '"' && "$cur_raw" == \"* ]]; then
        _shgen_v_reply_prefix="${_shgen_v_reply_prefix#\"}"
    elif [[ "$orig_wordbreaks" == *:* && "$_shgen_v_reply_prefix" == *:* ]]; then
        _shgen_v_reply_prefix="${_shgen_v_reply_prefix##*:}"
    fi

    COMPREPLY=()
    local _shgen_v_item
    for _shgen_v_item in "${_shgen_v_matches[@]}"; do
        COMPREPLY+=("${_shgen_v_reply_prefix}${_shgen_v_item}${_shgen_v_suffix}")
    done

    if [[ "$cur_quote" == '"' || "$prev" == "=" ]] || \
       _shgen_has_opt "$_shgen_v_opts" nospace || \
       [[ "$_shgen_v_prefix" != '$' && "$_shgen_v_prefix" != '${' && "$_shgen_v_prefix" != '${!' && "$_shgen_v_prefix" != '${#' ]]; then
        compopt -o nospace 2>/dev/null
    fi

    if (( interactive_tty && ${#_shgen_v_matches[@]} > 1 )); then
        local -a _shgen_v_disp=()
        local _shgen_v_dp='$'
        if (( _shgen_v_braced )); then
            _shgen_v_dp='$'"${_shgen_v_prefix##*'$'}"
        fi
        for _shgen_v_item in "${_shgen_v_matches[@]}"; do
            _shgen_v_disp+=("${_shgen_v_dp}${_shgen_v_item}${_shgen_v_suffix}")
        done
        _shgen_emit $'\n'
        _shgen_print_columns "${_shgen_v_disp[@]}"
        printed=1
    fi
    return 0
}

# Complete a value using "file", "none", or a validation function name.
# Automatically completes shell variables when $cur_raw ends in an unescaped '$'.
_shgen_complete_value() {
    local mode="$1" opts="${2:-}"
    if _shgen_complete_var "$opts"; then
        return 0
    fi
    case "$mode" in
        file)
            compopt -o filenames 2>/dev/null
            mapfile -t COMPREPLY < <(compgen -f -- "$cur")
            if (( interactive_tty && ${#COMPREPLY[@]} > 1 )); then
                local -a display_items=()
                local f_item f_disp
                for f_item in "${COMPREPLY[@]}"; do
                    f_disp="${f_item##*/}"
                    [[ -d "$f_item" ]] && f_disp+="/"
                    display_items+=("$f_disp")
                done
                mapfile -t display_items < <(printf '%s\n' "${display_items[@]}" | sort)
                _shgen_emit $'\n'
                _shgen_print_columns "${display_items[@]}"
                printed=1
            fi
            ;;
        none)
            COMPREPLY=()
            ;;
        *)
            local vals
            vals="$("$mode" 2>/dev/null)"
            local -a raw_replies=()
            mapfile -t raw_replies < <(compgen -W "$vals" -- "$cur")
            COMPREPLY=()
            local reply quoted
            for reply in "${raw_replies[@]}"; do
                _shgen_quote_reply "$reply" quoted
                COMPREPLY+=("$quoted")
            done
            _shgen_has_opt "$opts" nospace && compopt -o nospace 2>/dev/null
            if (( interactive_tty && ${#raw_replies[@]} > 1 )); then
                _shgen_emit $'\n'
                _shgen_print_columns "${raw_replies[@]}"
                printed=1
            fi
            ;;
    esac
}

# Parse a wildcard/masquerade completion entry into name ($2) and optional
# description ($3). Recognises tab-separated entries ("name\tdesc" or
# "name\t(desc)") and Cobra-style space-padded descriptions ("name  (desc)").
_shgen_parse_wildcard_item() {
    local _item="$1" _name_var="$2" _desc_var="$3"
    local _name="$_item" _desc=""
    if [[ "$_item" == *$'\t'* ]]; then
        _name="${_item%%$'\t'*}"
        _desc="${_item#*$'\t'}"
        _name="${_name#"${_name%%[![:space:]]*}"}"
        _name="${_name%"${_name##*[![:space:]]}"}"
        _desc="${_desc#"${_desc%%[![:space:]]*}"}"
        _desc="${_desc%"${_desc##*[![:space:]]}"}"
        if [[ "$_desc" == \(*\) ]]; then
            _desc="${_desc#(}"
            _desc="${_desc%)}"
        fi
    else
        local _re='^([^[:space:]]+)[[:space:]]{2,}\((.+)\)$'
        if [[ "$_item" =~ $_re ]]; then
            _name="${BASH_REMATCH[1]}"
            _desc="${BASH_REMATCH[2]}"
        fi
    fi
    printf -v "$_name_var" '%s' "$_name"
    printf -v "$_desc_var" '%s' "$_desc"
}

# Emit a single wildcard entry aligned to $1 columns using sh-gen's legend layout.
_shgen_emit_aligned_wildcard() {
    local align_w="$1" name="$2" desc="$3" line
    if [[ -n "$desc" ]]; then
        printf -v line "%${align_w}s\t(%s)\n" "$name" "$desc"
    elif [[ -n "$wc_masquerade" ]]; then
        printf -v line "%${align_w}s\t(%s)\n" "$name" "$wc_masquerade"
    else
        printf -v line "%${align_w}s\n" "$name"
    fi
    _shgen_emit "$line"
}

# Print newly added wildcard completions (values before flags), aligning entries
# with sh-gen's legend layout whenever descriptions are present or when mixed
# with filtered local completions.
_shgen_print_wildcard() {
    local pre_count="$1" allow_header="$2"
    local -a wc_val_names=() wc_val_descs=() wc_opt_names=() wc_opt_descs=()
    local i item wc_name wc_desc has_desc=0 max_wc_len=0
    for (( i = pre_count; i < ${#COMPREPLY[@]}; i++ )); do
        item="${COMPREPLY[i]}"
        [[ -z "$item" ]] && continue
        _shgen_parse_wildcard_item "$item" wc_name wc_desc
        [[ -n "$wc_desc" ]] && has_desc=1
        (( ${#wc_name} > max_wc_len )) && max_wc_len=${#wc_name}
        if [[ "$wc_name" == -* || "$wc_name" == \\-* ]]; then
            wc_opt_names+=("$wc_name")
            wc_opt_descs+=("$wc_desc")
        else
            wc_val_names+=("$wc_name")
            wc_val_descs+=("$wc_desc")
        fi
    done
    (( ${#wc_val_names[@]} + ${#wc_opt_names[@]} == 0 )) && return 0

    local has_local=0
    (( ${#matched[@]} > 0 )) && has_local=1

    local use_aligned=0
    if (( has_desc )) || (( has_local && ${#cur_raw} > 0 )); then
        use_aligned=1
    fi

    if (( use_groups )) && [[ -z "$cur_raw" && $allow_header -eq 1 ]]; then
        if [[ -n "$wc_masquerade" ]]; then
            _shgen_emit $'\n'"Completion for ${wc_masquerade}:"$'\n'
        else
            _shgen_emit $'\nAdditional completion:\n'
        fi
        printed=1
    elif (( !use_aligned && has_local && printed )); then
        _shgen_emit $'\n'
    fi
    if (( !printed )); then
        _shgen_emit $'\n'
        printed=1
    fi

    if (( use_aligned )); then
        local align_w="$max_opt_width"
        if (( !has_local && max_wc_len + 2 > align_w )); then
            align_w=$(( max_wc_len + 2 ))
        fi
        for (( i = 0; i < ${#wc_val_names[@]}; i++ )); do
            _shgen_emit_aligned_wildcard "$align_w" "${wc_val_names[i]}" "${wc_val_descs[i]}"
        done
        for (( i = 0; i < ${#wc_opt_names[@]}; i++ )); do
            _shgen_emit_aligned_wildcard "$align_w" "${wc_opt_names[i]}" "${wc_opt_descs[i]}"
        done
    else
        (( ${#wc_val_names[@]} > 0 )) && _shgen_print_columns "${wc_val_names[@]}"
        (( ${#wc_opt_names[@]} > 0 )) && _shgen_print_columns "${wc_opt_names[@]}"
    fi
}

# Delegate unknown subcommands via masquerade or wildcard validation.
_shgen_wildcard() {
    if (( ! ${_SHGEN_LEGEND_ONLY:-0} )) && _shgen_complete_var; then
        return 0
    fi
    local pre_count=${#COMPREPLY[@]}

    # Prefer masqueraded completion first (e.g. kubectl) for deeper paths.
    if [[ -n "$wc_masquerade" ]]; then
        local masq_func
        masq_func=$(complete -p "$wc_masquerade" 2>/dev/null | awk '{print $(NF-1)}')
        if [[ -n "$masq_func" ]]; then
            local skip_words=1
            if [[ -n "$context" ]]; then
                local -a ctx_parts=($context)
                skip_words=$((${#ctx_parts[@]} + 1))
            fi

            local -a orig_words=("${COMP_WORDS[@]}")
            local orig_cword=$COMP_CWORD orig_line="$COMP_LINE" orig_point=$COMP_POINT

            COMP_WORDS=("$wc_masquerade" "${orig_words[@]:$skip_words}")
            COMP_CWORD=$((orig_cword - skip_words + 1))
            (( COMP_CWORD >= ${#COMP_WORDS[@]} )) && COMP_WORDS+=("")
            if [[ -n "$orig_line" ]]; then
                local rest_line="$orig_line" skipped_len w_idx w_tok
                for (( w_idx = 0; w_idx < skip_words && w_idx < ${#orig_words[@]}; w_idx++ )); do
                    w_tok="${orig_words[w_idx]}"
                    rest_line="${rest_line#"${rest_line%%[![:space:]]*}"}"
                    if [[ "$rest_line" == "$w_tok"* ]]; then
                        rest_line="${rest_line#"$w_tok"}"
                    fi
                done
                skipped_len=$((${#orig_line} - ${#rest_line}))
                COMP_LINE="${wc_masquerade}${rest_line}"
                COMP_POINT=$((orig_point - skipped_len + ${#wc_masquerade}))
                (( COMP_POINT < ${#wc_masquerade} )) && COMP_POINT=${#wc_masquerade}
                (( COMP_POINT > ${#COMP_LINE} )) && COMP_POINT=${#COMP_LINE}
            else
                COMP_LINE="${COMP_WORDS[*]}"
                [[ -z "$cur_raw" ]] && COMP_LINE+=" "
                COMP_POINT=${#COMP_LINE}
            fi
            COMP_WORDBREAKS="$orig_wordbreaks"

            "$masq_func"

            COMP_WORDS=("${orig_words[@]}")
            COMP_CWORD=$orig_cword
            COMP_LINE="$orig_line"
            COMP_POINT=$orig_point

            if (( ${#COMPREPLY[@]} > pre_count )); then
                _shgen_print_wildcard "$pre_count" $(( !suppress_local ))
            fi
        fi
    fi

    # Fall back to the wildcard validation when masquerade yielded nothing.
    if (( ${#COMPREPLY[@]} == pre_count )) && [[ -n "$wc_complete" ]]; then
        COMP_WORDBREAKS="$orig_wordbreaks"
        local wc_output wc_line
        wc_output="$("$wc_complete" 2>/dev/null)"
        if (( ${#COMPREPLY[@]} == pre_count )) && [[ -n "$wc_output" ]]; then
            while IFS= read -r wc_line; do
                [[ -n "$wc_line" ]] && COMPREPLY+=("$wc_line")
            done <<< "$wc_output"
        fi
        if (( ${#COMPREPLY[@]} > pre_count )); then
            _shgen_print_wildcard "$pre_count" 1
        fi
    fi
}

# Unified completion engine invoked by each program's _<prog>_completion().
# Usage: _shgen_complete [--spec=N] <var_prefix> <use_groups> <max_opt_width> <node_fn> <known_paths...>
# Legacy v1 scripts omit --spec=N and default to spec_ver=1.
_shgen_complete() {
    local spec_ver=1
    while [[ "${1:-}" == --* ]]; do
        case "$1" in
            --spec=*) spec_ver="${1#--spec=}" ;;
            --) shift; break ;;
        esac
        shift
    done
    local var_prefix="$1" use_groups="$2" max_opt_width="$3" node_fn="$4"
    shift 4
    local -a known_paths=("$@")

    local cur prev words cword
    local orig_wordbreaks="$COMP_WORDBREAKS"
    local printed=0 legend_buf="" interactive_tty=0
    if [[ -n "$COMP_LINE" && -t 1 ]] && (( ! ${_SHGEN_LEGEND_ONLY:-0} )); then
        interactive_tty=1
    fi

    COMPREPLY=()
    _get_comp_words_by_ref -n :- cur prev words cword 2>/dev/null || return
    [[ "$cur" == *$'\e['* ]] && return 0

    local cur_raw="$cur" cur_quote=""
    _shgen_dequote "$cur_raw" cur cur_quote

    local i deq_word
    for (( i = 1; i < cword; i++ )); do
        _shgen_dequote "${words[i]}" deq_word
        words[i]="$deq_word"
    done
    (( cword > 0 )) && words[cword]="$cur"
    (( cword > 0 )) && prev="${words[cword-1]}"

    # Resolve the matched command/module path from words[1..cword-1].
    local context="" unrecognized=0 ctx_start=1
    local p next_path found
    for (( i = 1; i < cword; i++ )); do
        case "${words[i]}" in
            ""|-*) continue ;;
        esac
        next_path="${context:+${context} }${words[i]}"
        found=0
        for p in "${known_paths[@]}"; do
            [[ "$p" == "$next_path" ]] && { found=1; break; }
        done
        if (( found )); then
            context="$next_path"
            ctx_start=$((i + 1))
        else
            unrecognized=1
            break
        fi
    done

    # Load declarative metadata for the matched node via the per-CLI callback.
    # All node-level variables must be declared with backwards-compatible defaults
    # here so older generated scripts that omit newer fields continue to work.
    local node_name="" node_desc="" node_opts=""
    local mod_complete="" mod_opts=""
    local cmd_complete="" cmd_opts=""
    local wc_complete="" wc_masquerade="" wc_opts=""
    local -a sub_modules=()   # v1: 'name|description'; v2+: 'name|opts|description'
    local -a sub_commands=()  # v1: 'name|description'; v2+: 'name|opts|description'
    local -a flags=()         # 'name|alt|complete|opts|description'
    local -a positionals=()   # 'pos|name|complete|opts|description'

    "$node_fn" "$context" || return 0

    # Populate local context variables for validation and conditional scripts:
    #   <PREFIX>_COM_<NAME>  matched command/module path tokens
    #   <PREFIX>_ARG_<NAME>  parsed flag and named positional values
    #   <PREFIX>_COM_ARG<N>  positional values after the matched path
    local part key var pos_var word entry
    local flag_part val_part f_name f_alt f_comp f_opts f_desc matched_flag
    local p_idx p_name p_comp p_opts p_desc
    local expect_value=0 expect_target="" pos_index=0
    local -a _shgen_ctx_vars=()

    for part in $context; do
        key="${part^^}"; key="${key//[^a-zA-Z0-9_]/_}"
        var="${var_prefix}_COM_${key}"
        local "$var"
        printf -v "$var" '%s' "$part"
        _shgen_ctx_vars+=("$var")
    done

    for (( i = ctx_start; i < cword; i++ )); do
        word="${words[i]}"
        if (( expect_value )); then
            expect_value=0
            if [[ -n "$expect_target" ]]; then
                key="${expect_target#--}"; key="${key#-}"
                key="${key^^}"; key="${key//[^a-zA-Z0-9_]/_}"
                if [[ -n "$key" ]]; then
                    var="${var_prefix}_ARG_${key}"
                    local "$var"
                    printf -v "$var" '%s' "$word"
                    _shgen_ctx_vars+=("$var")
                fi
            fi
            expect_target=""
            continue
        fi

        [[ -z "$word" ]] && continue

        if [[ "$word" == -*=* ]]; then
            flag_part="${word%%=*}"
            val_part="${word#*=}"
            for entry in "${flags[@]}"; do
                _shgen_unpack_record5 "$entry" f_name f_alt f_comp f_opts f_desc
                [[ -z "$f_comp" ]] && continue
                if [[ "$flag_part" == "$f_name" || ( -n "$f_alt" && "$flag_part" == "$f_alt" ) ]]; then
                    key="${f_name:-$f_alt}"; key="${key#--}"; key="${key#-}"
                    key="${key^^}"; key="${key//[^a-zA-Z0-9_]/_}"
                    if [[ -n "$key" ]]; then
                        var="${var_prefix}_ARG_${key}"
                        local "$var"
                        printf -v "$var" '%s' "$val_part"
                        _shgen_ctx_vars+=("$var")
                    fi
                    break
                fi
            done
            continue
        fi

        matched_flag=0
        for entry in "${flags[@]}"; do
            _shgen_unpack_record5 "$entry" f_name f_alt f_comp f_opts f_desc
            [[ -z "$f_comp" ]] && continue
            if [[ "$word" == "$f_name" || ( -n "$f_alt" && "$word" == "$f_alt" ) ]]; then
                expect_value=1
                expect_target="${f_name:-$f_alt}"
                matched_flag=1
                break
            fi
        done
        if (( matched_flag )) || [[ "$word" == -* ]]; then
            continue
        fi

        (( pos_index++ ))
        pos_var="${var_prefix}_COM_ARG${pos_index}"
        local "$pos_var"
        printf -v "$pos_var" '%s' "$word"
        _shgen_ctx_vars+=("$pos_var")
        for entry in "${positionals[@]}"; do
            _shgen_unpack_record5 "$entry" p_idx p_name p_comp p_opts p_desc
            if [[ "$p_idx" == "$pos_index" && -n "$p_name" ]]; then
                _shgen_opts_allowed "$p_opts" || continue
                key="${p_name#--}"; key="${key#-}"
                key="${key^^}"; key="${key//[^a-zA-Z0-9_]/_}"
                if [[ -n "$key" ]]; then
                    var="${var_prefix}_ARG_${key}"
                    local "$var"
                    printf -v "$var" '%s' "$word"
                    _shgen_ctx_vars+=("$var")
                fi
            fi
        done
    done

    # Context variables are now finalized; enable per-invocation conditional caching.
    local -A _shgen_cond_cache=()
    local _shgen_cond_cache_ready=1

    # Evaluate conditional checks along the matched node path (root -> ancestors -> current).
    # If a node along the path is hidden, suppress its completions (falling back to the
    # immediate passing parent's wildcard if one is active).
    local _shgen_fail_parent="" _shgen_node_hidden=0
    if [[ -n "$context" ]]; then
        if ! _shgen_check_single_node ""; then
            _shgen_node_hidden=1
        else
            local -a _shgen_ctx_parts=()
            IFS=' ' read -r -a _shgen_ctx_parts <<< "$context"
            local _shgen_anc="" _shgen_prev_anc="" _shgen_pi
            for (( _shgen_pi = 0; _shgen_pi < ${#_shgen_ctx_parts[@]} - 1; _shgen_pi++ )); do
                _shgen_prev_anc="$_shgen_anc"
                _shgen_anc="${_shgen_anc:+${_shgen_anc} }${_shgen_ctx_parts[_shgen_pi]}"
                if ! _shgen_check_single_node "$_shgen_anc"; then
                    _shgen_node_hidden=2
                    _shgen_fail_parent="$_shgen_prev_anc"
                    break
                fi
            done
            if (( !_shgen_node_hidden )) && ! _shgen_opts_allowed "$node_opts"; then
                _shgen_node_hidden=2
                _shgen_fail_parent="$_shgen_anc"
            fi
        fi
    else
        if ! _shgen_opts_allowed "$node_opts"; then
            _shgen_node_hidden=1
        fi
    fi

    if (( _shgen_node_hidden )); then
        if (( _shgen_node_hidden == 2 )); then
            node_name=""; node_desc=""; node_opts=""
            mod_complete=""; mod_opts=""; cmd_complete=""; cmd_opts=""
            wc_complete=""; wc_masquerade=""; wc_opts=""
            sub_modules=(); sub_commands=(); flags=(); positionals=()
            if "$node_fn" "$_shgen_fail_parent" && [[ -n "$wc_complete" || -n "$wc_masquerade" ]] && _shgen_opts_allowed "$wc_opts"; then
                context="$_shgen_fail_parent"
                local suppress_local=1
                local -a matched=()
                _shgen_wildcard
            fi
        fi
        _shgen_finish_interactive
        return 0
    fi

    if [[ -n "$wc_complete" || -n "$wc_masquerade" ]] && ! _shgen_opts_allowed "$wc_opts"; then
        wc_complete=""
        wc_masquerade=""
    fi

    local suppress_local=0
    if (( unrecognized )) && [[ -n "$wc_complete" || -n "$wc_masquerade" ]]; then
        suppress_local=1
    fi

    if (( ! ${_SHGEN_LEGEND_ONLY:-0} )); then
        # 1. Flag value completion for $prev (space-separated `--flag val`,
        #    wordbreak-split `--flag=val`, or single-word `--flag=val`).
        local _shgen_flag_tok="$prev" _shgen_flag_eq_single=0
        if [[ "$prev" == "=" && $cword -ge 2 ]]; then
            _shgen_flag_tok="${words[cword-2]}"
        elif [[ "$cur_raw" == -*=* ]]; then
            _shgen_flag_tok="${cur_raw%%=*}"
            _shgen_flag_eq_single=1
        fi
        for entry in "${flags[@]}"; do
            _shgen_unpack_record5 "$entry" f_name f_alt f_comp f_opts f_desc
            [[ -z "$f_comp" ]] && continue
            if [[ ( -n "$f_name" && "$_shgen_flag_tok" == "$f_name" ) || ( -n "$f_alt" && "$_shgen_flag_tok" == "$f_alt" ) ]]; then
                _shgen_opts_allowed "$f_opts" || continue
                if (( _shgen_flag_eq_single )); then
                    if _shgen_complete_var "$f_opts"; then
                        _shgen_finish_interactive
                        return 0
                    fi
                else
                    _shgen_complete_value "$f_comp" "$f_opts"
                    _shgen_finish_interactive
                    return 0
                fi
            fi
        done

        # 2. Positional argument completion.
        local target_pos=$((pos_index + 1)) pos_match
        for entry in "${positionals[@]}"; do
            _shgen_unpack_record5 "$entry" p_idx p_name p_comp p_opts p_desc
            pos_match=0
            if _shgen_has_opt "$p_opts" repeat; then
                (( target_pos >= p_idx )) && pos_match=1
            else
                (( target_pos == p_idx )) && pos_match=1
            fi
            if (( !expect_value && pos_match )) && [[ "$cur_raw" != -* ]]; then
                _shgen_opts_allowed "$p_opts" || continue
                if [[ -n "$p_comp" ]]; then
                    _shgen_complete_value "$p_comp" "$p_opts"
                    _shgen_finish_interactive
                    return 0
                elif _shgen_complete_var "$p_opts"; then
                    _shgen_finish_interactive
                    return 0
                fi
            fi
        done

        # 3. Command value completion (before any positional value is provided).
        if [[ -n "$cmd_complete" && "$cur_raw" != -* ]] && (( !expect_value && pos_index == 0 )); then
            _shgen_complete_value "$cmd_complete" "$cmd_opts"
            _shgen_finish_interactive
            return 0
        fi

        # 4. Module first-positional completion.
        if [[ -n "$mod_complete" && $cword -eq $ctx_start && "$cur_raw" != -* ]]; then
            _shgen_complete_value "$mod_complete" "$mod_opts"
            _shgen_finish_interactive
            return 0
        fi
    fi

    # 5. Local help legend and candidate matching.
    local -a matched=()
    if (( !suppress_local )); then
        if [[ -z "$cur_raw" && -n "$node_desc" ]]; then
            local desc_hdr
            printf -v desc_hdr '\n%s - %s\n\n  [tab]\tShow contextual help\n' "$node_name" "$node_desc"
            _shgen_emit "$desc_hdr"
            printed=1
        fi

        (( ${#sub_modules[@]} > 0 )) && _shgen_match_items "Available modules:" "${sub_modules[@]}"
        (( ${#sub_commands[@]} > 0 )) && _shgen_match_items "Available commands:" "${sub_commands[@]}"

        if (( ${#flags[@]} > 0 )); then
            local -a display=()
            local seen_i seen_word allow_arg name_hit alt_hit label line
            for entry in "${flags[@]}"; do
                _shgen_unpack_record5 "$entry" f_name f_alt f_comp f_opts f_desc
                name_hit=0; alt_hit=0
                [[ -n "$f_name" && "$f_name" == "$cur"* ]] && name_hit=1
                [[ -n "$f_alt" && "$f_alt" == "$cur"* ]] && alt_hit=1
                (( !name_hit && !alt_hit )) && continue

                allow_arg=1
                if ! _shgen_has_opt "$f_opts" repeat; then
                    for (( seen_i = ctx_start; seen_i < cword; seen_i++ )); do
                        seen_word="${words[seen_i]}"
                        if [[ -n "$f_name" && ( "$seen_word" == "$f_name" || "$seen_word" == "$f_name"=* ) ]]; then
                            allow_arg=0; break
                        fi
                        if [[ -n "$f_alt" && ( "$seen_word" == "$f_alt" || "$seen_word" == "$f_alt"=* ) ]]; then
                            allow_arg=0; break
                        fi
                    done
                fi
                (( !allow_arg )) && continue
                _shgen_opts_allowed "$f_opts" || continue

                (( name_hit )) && matched+=("$f_name")
                (( alt_hit )) && matched+=("$f_alt")

                if [[ -n "$f_name" && -n "$f_alt" ]]; then
                    label="${f_name}, ${f_alt}"
                else
                    label="${f_name:-$f_alt}"
                fi
                printf -v line "%${max_opt_width}s\t(%s)" "$label" "$f_desc"
                display+=("$line")
            done
            _shgen_show_group "Available arguments:" "${display[@]}"
        fi
    fi

    # 6. Wildcard passthrough / fallback completion.
    if [[ -n "$wc_complete" || -n "$wc_masquerade" ]]; then
        _shgen_wildcard
    fi

    COMPREPLY+=("${matched[@]}")
    _shgen_finish_interactive
}

export _shgen_engine_version="$_shgen_runtime_ver"

fi

unset _shgen_runtime_ver _shgen_need_load _shgen_lmaj _shgen_lmin _shgen_lpat _shgen_rmaj _shgen_rmin _shgen_rpat
export _shgen_engine_loaded="$$"
