package serve

import "strings"

// Completion candidates are shared by the Bash and Zsh script templates.
var completionCommands = []string{"status", "reload", "restart", "restore", "stop", "watch", "completion"}
var completionOptions = []string{"--help", "-h", "--port", "-p", "--exit-on-close", "--idle-timeout", "--no-open", "--web", "--json", "-j", "--grep", "-g", "--as", "--keep-path", "--id", "--only", "--ignore", "--html", "--md", "--markdown", "--csv", "--txt", "--log", "--exclude"}
var completionFormats = []string{"html", "md", "json", "csv", "txt", "log"}
var completionShells = []string{"bash", "zsh"}
var completionWatchCommands = []string{"status", "edit"}
var completionFormatOptions = []string{"--only", "--ignore", "--exclude"}
var completionValueOptions = []string{"--port", "-p", "--idle-timeout", "--grep", "-g", "--as", "--id", "--restore"}
var completionNoArgsCommands = []string{"status", "stop", "reload", "restart", "restore"}

// renderCompletion substitutes shared candidate lists into a shell template.
func renderCompletion(template string, separator string) string {
	replacer := strings.NewReplacer(
		"@COMMANDS@", strings.Join(completionCommands, " "),
		"@OPTIONS@", strings.Join(completionOptions, " "),
		"@FORMATS@", strings.Join(completionFormats, " "),
		"@SHELLS@", strings.Join(completionShells, " "),
		"@WATCH_COMMANDS@", strings.Join(completionWatchCommands, " "),
		"@FORMAT_OPTIONS@", strings.Join(completionFormatOptions, separator),
		"@VALUE_OPTIONS@", strings.Join(completionValueOptions, separator),
		"@NO_ARGS_COMMANDS@", strings.Join(completionNoArgsCommands, separator),
		"@COMMAND_PATTERNS@", strings.Join(completionCommands, separator),
	)
	return replacer.Replace(template)
}

// bashCompletion returns the Bash script to source for serve completion.
func bashCompletion() string { return renderCompletion(bashCompletionTemplate, "|") }

const bashCompletionTemplate = `# Bash completion for serve. Load with: source <(serve completion bash)
_serve_completion() {
    local cur prev word command="" i
    COMPREPLY=()
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"

    for ((i=1; i<COMP_CWORD; i++)); do
        word="${COMP_WORDS[i]}"
        case "$word" in
            @COMMAND_PATTERNS@)
                if [[ -z "$command" ]]; then command="$word"; fi ;;
        esac
    done

    case "$prev" in
        @FORMAT_OPTIONS@)
            COMPREPLY=( $(compgen -W '@FORMATS@' -- "$cur") )
            return ;;
        @VALUE_OPTIONS@)
            return ;;
    esac

    if [[ "$cur" == -* ]]; then
        local options='@OPTIONS@'
        COMPREPLY=( $(compgen -W "$options" -- "$cur") )
        return
    fi

    case "$command" in
        completion)
            COMPREPLY=( $(compgen -W '@SHELLS@' -- "$cur") ) ;;
        watch)
            if [[ "$COMP_CWORD" -eq 2 ]]; then
                COMPREPLY=( $(compgen -W '@WATCH_COMMANDS@' -- "$cur") )
            fi ;;
        @NO_ARGS_COMMANDS@)
            return ;;
        *)
            if [[ "$COMP_CWORD" -eq 1 ]]; then
                COMPREPLY=( $(compgen -W '@COMMANDS@' -- "$cur") )
            fi
            COMPREPLY+=( $(compgen -f -- "$cur") )
            compopt -o filenames 2>/dev/null || true ;;
    esac
}
complete -o bashdefault -o default -F _serve_completion serve
`

// zshCompletion returns the Zsh script to source for serve completion.
func zshCompletion() string { return renderCompletion(zshCompletionTemplate, "|") }

const zshCompletionTemplate = `# Zsh completion for serve. Load with: source <(serve completion zsh)
(( $+functions[compdef] )) || { autoload -Uz compinit; compinit; }
_serve_completion() {
    local command='' word prev i
    local -a commands options formats
    commands=(@COMMANDS@)
    options=(@OPTIONS@)
    formats=(@FORMATS@)
    prev="${words[CURRENT-1]}"

    for ((i=2; i<CURRENT; i++)); do
        word="${words[i]}"
        if (( ${commands[(Ie)$word]} )) && [[ -z "$command" ]]; then
            command="$word"
        fi
    done

    case "$prev" in
        @FORMAT_OPTIONS@) compadd -- "${formats[@]}"; return ;;
        @VALUE_OPTIONS@) return ;;
    esac

    if [[ "${words[CURRENT]}" == -* ]]; then
        compadd -- "${options[@]}"
        return
    fi

    case "$command" in
        completion) compadd -- @SHELLS@ ;;
        watch)
            if (( CURRENT == 3 )); then compadd -- @WATCH_COMMANDS@; fi ;;
        @NO_ARGS_COMMANDS@) return ;;
        *)
            if (( CURRENT == 2 )); then compadd -- "${commands[@]}"; fi
            _files ;;
    esac
}
compdef _serve_completion serve
`
