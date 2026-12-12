# fish completion for phone-status
set -l commands stats services updates update serve config version completion help

complete -c phone-status -f
complete -c phone-status -n "not __fish_seen_subcommand_from $commands" -a "$commands"
complete -c phone-status -n "__fish_seen_subcommand_from completion" -a "bash zsh fish"
complete -c phone-status -l config -r -d "Config file"
complete -c phone-status -l format -x -a "text json" -d "Output format"
complete -c phone-status -l json -d "Shorthand for --format json"
complete -c phone-status -s q -l quiet -d "Quiet output"
complete -c phone-status -s v -l verbose -d "Verbose output"
complete -c phone-status -l debug -d "Debug output"
complete -c phone-status -l no-color -d "Disable colors"
complete -c phone-status -l no-update-check -d "Skip the startup update check"
complete -c phone-status -s h -l help -d "Show help"
complete -c phone-status -s V -l version -d "Print version"
