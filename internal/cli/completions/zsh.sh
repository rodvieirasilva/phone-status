#compdef phone-status
# zsh completion for phone-status

_phone_status() {
    local -a commands
    commands=(
        'stats:One-shot stats snapshot'
        'services:Check configured TCP services'
        'updates:Check configured apps for new releases'
        'update:Update phone-status itself'
        'serve:Serve stats over HTTP'
        'config:Show or create the config file'
        'version:Print version information'
        'completion:Print shell completion'
        'help:Show help'
    )

    if (( CURRENT == 2 )); then
        _describe 'command' commands
        return
    fi

    case ${words[2]} in
        completion)
            _values 'shell' bash zsh fish
            ;;
        *)
            _arguments \
                '--config[config file]:file:_files' \
                '--format[output format]:format:(text json)' \
                '--json[shorthand for --format json]' \
                '--quiet[quiet output]' \
                '--verbose[verbose output]' \
                '--debug[debug output]' \
                '--no-color[disable colors]' \
                '--no-update-check[skip the startup update check]' \
                '(-h --help)'{-h,--help}'[show help]' \
                '(-V --version)'{-V,--version}'[print version]'
            ;;
    esac
}

_phone_status "$@"
