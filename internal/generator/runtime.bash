# --- Shared sh-gen runtime engine ---------------------------------------------

if ! declare -F _shgen_complete >/dev/null; then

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
    local r c idx
    for (( r = 0; r < row_count; r++ )); do
        for (( c = 0; c < col_count; c++ )); do
            idx=$((c * row_count + r))
            (( idx >= count )) && continue
            item="${items[idx]}"
            if (( c == col_count - 1 || idx + row_count >= count )); then
                printf '%s' "$item"
            else
                printf '%-*s' "$col_width" "$item"
            fi
        done
        printf '\n'
    done
}

# Print an optional section header followed by columnar display items.
_shgen_show_group() {
    local header="$1"
    shift
    (( $# == 0 )) && return 0
    if (( use_groups )) && [[ -n "$header" && -z "$cur" && $suppress_local -eq 0 ]]; then
        printf '\n%s\n' "$header"
        printed=1
    fi
    if (( !printed )); then
        printf '\n'
        printed=1
    fi
    _shgen_print_columns "$@"
}

# Match 'name|description' entries against $cur and display matching rows.
_shgen_match_items() {
    local header="$1"
    shift
    local -a display=()
    local entry name desc line
    for entry in "$@"; do
        IFS='|' read -r name desc <<< "$entry"
        if [[ "$name" == "$cur"* ]]; then
            matched+=("$name")
            printf -v line "%${max_opt_width}s\t(%s)" "$name" "$desc"
            display+=("$line")
        fi
    done
    _shgen_show_group "$header" "${display[@]}"
}

# Complete a value using "file", "none", or a validation function name.
_shgen_complete_value() {
    local mode="$1" opts="${2:-}"
    case "$mode" in
        file)
            compopt -o filenames 2>/dev/null
            mapfile -t COMPREPLY < <(compgen -f -- "$cur")
            ;;
        none)
            COMPREPLY=()
            ;;
        *)
            local vals
            vals="$("$mode" 2>/dev/null)"
            mapfile -t COMPREPLY < <(compgen -W "$vals" -- "$cur")
            [[ ",$opts," == *",nospace,"* ]] && compopt -o nospace 2>/dev/null
            ;;
    esac
}

# Print newly added wildcard completions in columns (values before flags).
_shgen_print_wildcard() {
    local pre_count="$1" allow_header="$2"
    local -a wc_values=() wc_options=()
    local i item
    for (( i = pre_count; i < ${#COMPREPLY[@]}; i++ )); do
        item="${COMPREPLY[i]}"
        [[ -z "$item" ]] && continue
        if [[ "$item" == -* || "$item" == \\-* ]]; then
            wc_options+=("$item")
        else
            wc_values+=("$item")
        fi
    done
    (( ${#wc_values[@]} + ${#wc_options[@]} == 0 )) && return 0
    if (( use_groups )) && [[ -z "$cur" && $allow_header -eq 1 ]]; then
        if [[ -n "$wc_masquerade" ]]; then
            printf '\nCompletion for %s:\n' "$wc_masquerade"
        else
            printf '\nAdditional completion:\n'
        fi
        printed=1
    fi
    if (( !printed )); then
        printf '\n'
        printed=1
    fi
    (( ${#wc_values[@]} > 0 )) && _shgen_print_columns "${wc_values[@]}"
    (( ${#wc_options[@]} > 0 )) && _shgen_print_columns "${wc_options[@]}"
}

# Delegate unknown subcommands via masquerade or wildcard validation.
_shgen_wildcard() {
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
            [[ -z "$cur" ]] && COMP_WORDS+=("")
            COMP_CWORD=$((orig_cword - skip_words + 1))
            COMP_LINE="${COMP_WORDS[*]}"
            [[ -z "$cur" ]] && COMP_LINE+=" "
            COMP_POINT=${#COMP_LINE}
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
# Usage: _shgen_complete <var_prefix> <use_groups> <max_opt_width> <node_fn> <known_paths...>
_shgen_complete() {
    local var_prefix="$1" use_groups="$2" max_opt_width="$3" node_fn="$4"
    shift 4
    local -a known_paths=("$@")

    local cur prev words cword
    local orig_wordbreaks="$COMP_WORDBREAKS"
    local printed=0

    COMPREPLY=()
    _get_comp_words_by_ref -n :- cur prev words cword 2>/dev/null || return
    [[ "$cur" == *$'\e['* ]] && return 0

    # Resolve the matched command/module path from words[1..cword-1].
    local context="" unrecognized=0 ctx_start=1
    local i p next_path found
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
    local node_name="" node_desc=""
    local mod_complete="" mod_opts=""
    local cmd_complete="" cmd_opts=""
    local wc_complete="" wc_masquerade=""
    local -a sub_modules=()   # 'name|description'
    local -a sub_commands=()  # 'name|description'
    local -a flags=()         # 'name|alt|complete|opts|description'
    local -a positionals=()   # 'pos|name|complete|opts|description'

    "$node_fn" "$context" || return 0

    local suppress_local=0
    if (( unrecognized )) && [[ -n "$wc_complete" || -n "$wc_masquerade" ]]; then
        suppress_local=1
    fi

    # Populate local context variables for validation scripts:
    #   <PREFIX>_COM_<NAME>  matched command/module path tokens
    #   <PREFIX>_ARG_<NAME>  parsed flag and named positional values
    #   <PREFIX>_COM_ARG<N>  positional values after the matched path
    local part key var pos_var word entry
    local flag_part val_part f_name f_alt f_comp f_opts f_desc matched_flag
    local p_idx p_name p_comp p_opts
    local expect_value=0 expect_target="" pos_index=0

    for part in $context; do
        key="${part^^}"; key="${key//[^a-zA-Z0-9_]/_}"
        var="${var_prefix}_COM_${key}"
        local "$var"
        printf -v "$var" '%s' "$part"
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
                IFS='|' read -r f_name f_alt f_comp _ _ <<< "$entry"
                [[ -z "$f_comp" ]] && continue
                if [[ "$flag_part" == "$f_name" || ( -n "$f_alt" && "$flag_part" == "$f_alt" ) ]]; then
                    key="${f_name:-$f_alt}"; key="${key#--}"; key="${key#-}"
                    key="${key^^}"; key="${key//[^a-zA-Z0-9_]/_}"
                    if [[ -n "$key" ]]; then
                        var="${var_prefix}_ARG_${key}"
                        local "$var"
                        printf -v "$var" '%s' "$val_part"
                    fi
                    break
                fi
            done
            continue
        fi

        matched_flag=0
        for entry in "${flags[@]}"; do
            IFS='|' read -r f_name f_alt f_comp _ _ <<< "$entry"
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
        for entry in "${positionals[@]}"; do
            IFS='|' read -r p_idx p_name _ _ _ <<< "$entry"
            if [[ "$p_idx" == "$pos_index" && -n "$p_name" ]]; then
                key="${p_name#--}"; key="${key#-}"
                key="${key^^}"; key="${key//[^a-zA-Z0-9_]/_}"
                if [[ -n "$key" ]]; then
                    var="${var_prefix}_ARG_${key}"
                    local "$var"
                    printf -v "$var" '%s' "$word"
                fi
            fi
        done
    done

    if (( ! ${_SHGEN_LEGEND_ONLY:-0} )); then
        # 1. Flag value completion for $prev.
        for entry in "${flags[@]}"; do
            IFS='|' read -r f_name f_alt f_comp f_opts _ <<< "$entry"
            [[ -z "$f_comp" ]] && continue
            if [[ ( -n "$f_name" && "$prev" == "$f_name" ) || ( -n "$f_alt" && "$prev" == "$f_alt" ) ]]; then
                _shgen_complete_value "$f_comp" "$f_opts"
                return 0
            fi
        done

        # 2. Positional argument completion.
        local target_pos=$((pos_index + 1)) pos_match
        for entry in "${positionals[@]}"; do
            IFS='|' read -r p_idx p_name p_comp p_opts _ <<< "$entry"
            [[ -z "$p_comp" ]] && continue
            pos_match=0
            if [[ ",$p_opts," == *",repeat,"* ]]; then
                (( target_pos >= p_idx )) && pos_match=1
            else
                (( target_pos == p_idx )) && pos_match=1
            fi
            if (( !expect_value && pos_match )) && [[ "$cur" != -* ]]; then
                _shgen_complete_value "$p_comp" "$p_opts"
                return 0
            fi
        done

        # 3. Command value completion (before any positional value is provided).
        if [[ -n "$cmd_complete" && "$cur" != -* ]] && (( !expect_value && pos_index == 0 )); then
            _shgen_complete_value "$cmd_complete" "$cmd_opts"
            return 0
        fi

        # 4. Module first-positional completion.
        if [[ -n "$mod_complete" && $cword -eq $ctx_start && "$cur" != -* ]]; then
            _shgen_complete_value "$mod_complete" "$mod_opts"
            return 0
        fi
    fi

    # 5. Local help legend and candidate matching.
    local -a matched=()
    if (( !suppress_local )); then
        if [[ -z "$cur" && -n "$node_desc" ]]; then
            printf '\n%s - %s\n\n  [tab]\tShow contextual help\n' "$node_name" "$node_desc"
            printed=1
        fi

        (( ${#sub_modules[@]} > 0 )) && _shgen_match_items "Available modules:" "${sub_modules[@]}"
        (( ${#sub_commands[@]} > 0 )) && _shgen_match_items "Available commands:" "${sub_commands[@]}"

        if (( ${#flags[@]} > 0 )); then
            local -a display=()
            local seen_i seen_word allow_arg name_hit alt_hit label line
            for entry in "${flags[@]}"; do
                IFS='|' read -r f_name f_alt _ f_opts f_desc <<< "$entry"
                allow_arg=1
                if [[ ",$f_opts," != *",repeat,"* ]]; then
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

                name_hit=0; alt_hit=0
                [[ -n "$f_name" && "$f_name" == "$cur"* ]] && name_hit=1
                [[ -n "$f_alt" && "$f_alt" == "$cur"* ]] && alt_hit=1
                (( !name_hit && !alt_hit )) && continue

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

    if (( printed )) && [[ -n "$COMP_LINE" && -t 1 ]]; then
        bind '"\e[0n": redraw-current-line' 2>/dev/null
        printf '\e[5n'
    fi

    COMPREPLY+=("${matched[@]}")
}

fi

export _shgen_engine_loaded="$$"
