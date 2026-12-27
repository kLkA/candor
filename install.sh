#!/bin/sh
# Installs candor, or updates it, from the releases of https://github.com/kLkA/candor.
#
#   curl -fsSL https://raw.githubusercontent.com/kLkA/candor/main/install.sh | sh
#
# CANDOR_VERSION=0.0.2     take this version instead of the newest one
# CANDOR_INSTALL_DIR=/bin  put the programs here instead of ~/.local/bin
#
# It writes two files, the programs candor-approve and candor-confirm. It does not use sudo and does not change the files of your shell.

# Everything is inside one function that the last line calls, so a download that breaks off runs nothing.
main() {
    set -eu

    say() { printf '%s\n' "$*"; }
    fail() {
        printf 'candor was not installed: %s\n' "$*" >&2
        exit 1
    }
    has() { command -v "$1" >/dev/null 2>&1; }

    tmp='' staged=''
    programs='candor-approve candor-confirm'
    clean() {
        [ -z "$staged" ] || {
            for program in $programs; do rm -f "$staged/$program"; done
            rmdir "$staged"
        }
        [ -z "$tmp" ] || {
            rm -f "$tmp/archive" "$tmp/checksums" "$tmp/log"
            rmdir "$tmp"
        }
    }
    trap clean EXIT
    trap 'exit 129' HUP
    trap 'exit 130' INT
    trap 'exit 143' TERM

    releases=https://github.com/kLkA/candor/releases
    scheme=https
    # Only for tests/install.py. It can only point to this computer.
    if [ -n "${CANDOR_TEST_ONLY_RELEASES:-}" ]; then
        case $CANDOR_TEST_ONLY_RELEASES in
            http://127.0.0.1:[0-9]*) ;;
            *) fail "CANDOR_TEST_ONLY_RELEASES is only for tests and must start with http://127.0.0.1:" ;;
        esac
        case ${CANDOR_TEST_ONLY_RELEASES#http://} in
            *@*) fail "CANDOR_TEST_ONLY_RELEASES must not have an @" ;;
        esac
        releases=$CANDOR_TEST_ONLY_RELEASES
        scheme=http
    fi

    # fetch ADDRESS FILE saves the file and prints the address after all redirects.
    fetch() {
        if has curl; then
            curl --proto "=$scheme" --tlsv1.2 --connect-timeout 30 -fsSL -o "$2" -w '%{url_effective}' "$1"
            return
        fi
        # wget cannot be told to stay on https, so the redirects are read from its log.
        wget -S -T 30 -O "$2" "$1" 2>"$tmp/log" || {
            tail -n 2 "$tmp/log" >&2
            return 1
        }
        last=$1
        for to in $(sed -n 's/^ *[Ll]ocation: *\([^ ]*\).*/\1/p' "$tmp/log" | tr -d '\r'); do
            case $to in
                "$scheme"://*) last=$to ;;
                /*) ;;
                *)
                    printf 'refused a redirect to %s\n' "$to" >&2
                    return 1
                    ;;
            esac
        done
        printf '%s' "$last"
    }

    sha256() {
        if has sha256sum; then
            sum=$(sha256sum <"$1")
        elif has shasum; then
            sum=$(shasum -a 256 <"$1")
        else
            sum=$(openssl dgst -sha256 -r <"$1")
        fi
        printf '%s' "${sum%% *}"
    }

    system=$(uname -s) machine=$(uname -m)
    # Under Rosetta a Mac with Apple silicon calls itself x86_64.
    if [ "$system $machine" = 'Darwin x86_64' ] &&
        [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || true)" = 1 ]; then
        machine=arm64
    fi
    case "$system $machine" in
        'Darwin arm64') target=aarch64-apple-darwin ;;
        'Darwin x86_64') target=x86_64-apple-darwin ;;
        'Linux x86_64' | 'Linux amd64') target=x86_64-unknown-linux-musl ;;
        'Linux aarch64' | 'Linux arm64') target=aarch64-unknown-linux-musl ;;
        *) fail "there are no ready programs for $system on $machine. With Rust you can build them:
  cargo install --git https://github.com/kLkA/candor candor-approve" ;;
    esac

    has curl || has wget || fail 'it needs curl or wget.'
    has sha256sum || has shasum || has openssl ||
        fail 'it needs sha256sum, shasum or openssl to check the download.'

    dir=${CANDOR_INSTALL_DIR:-}
    if [ -z "$dir" ]; then
        [ -n "${HOME:-}" ] || fail 'HOME is not set. Name a folder with CANDOR_INSTALL_DIR.'
        dir=$HOME/.local/bin
    fi
    case $dir in
        /*) ;;
        *) dir=$PWD/$dir ;;
    esac
    dir=${dir%/}
    for program in $programs; do
        [ ! -d "$dir/$program" ] || fail "$dir/$program is a folder."
    done

    tmp=$(mktemp -d "${TMPDIR:-/tmp}/candor.XXXXXX") || fail 'cannot make a temporary folder.'

    version=${CANDOR_VERSION:-}
    version=${version#v}
    if [ -z "$version" ]; then
        # GitHub answers with a redirect to .../releases/tag/v0.0.2.
        page=$(fetch "$releases/latest" /dev/null) || fail "cannot read $releases/latest"
        case $page in
            */releases/tag/v*) version=${page##*/releases/tag/v} ;;
            *) fail "there is no release at $releases" ;;
        esac
    fi
    case $version in
        *[!0-9A-Za-z.+-]*) fail "\"$version\" is not a version such as 0.0.2." ;;
        [0-9]*.[0-9]*.[0-9]*) ;;
        *) fail "\"$version\" is not a version such as 0.0.2." ;;
    esac

    name=candor-$version-$target
    from=$releases/download/v$version
    fetch "$from/checksums.txt" "$tmp/checksums" >/dev/null ||
        fail "cannot download $from/checksums.txt. Is $version a released version?"
    fetch "$from/$name.tar.gz" "$tmp/archive" >/dev/null ||
        fail "cannot download $from/$name.tar.gz"

    want=''
    while read -r sum file; do
        [ "${file#\*}" != "$name.tar.gz" ] || want=$sum
    done <"$tmp/checksums"
    [ -n "$want" ] || fail "checksums.txt of $version does not name $name.tar.gz."
    got=$(sha256 "$tmp/archive") || fail 'cannot compute the checksum of the download.'
    [ "$got" = "$want" ] || fail "the checksum of $name.tar.gz is wrong.
  expected $want
  received $got"

    # The new programs are written into a folder beside the old ones, because a move inside one disk is a single step.
    mkdir -p "$dir/" || fail "cannot make the folder $dir"
    staged=$(mktemp -d "$dir/.candor.XXXXXX") || fail "cannot write to $dir"
    for program in $programs; do
        tar -xzOf "$tmp/archive" "$name/$program" >"$staged/$program" || fail "cannot unpack $name.tar.gz"
        [ -s "$staged/$program" ] || fail "$name.tar.gz has no program $program."
        chmod 755 "$staged/$program" || fail "cannot make $staged/$program executable"
    done
    for program in $programs; do
        mv -f "$staged/$program" "$dir/$program" || fail "cannot write $dir/$program"
    done
    rmdir "$staged"
    staged=''

    say "candor $version is installed: $dir/candor-approve and $dir/candor-confirm"
    case ":${PATH:-}:" in
        *":$dir:"* | *":$dir/:"*) ;;
        *)
            say "This folder is not in your PATH. Add this line to the start file of your shell, such as ~/.zshrc or ~/.bashrc:"
            say "  export PATH=\"$dir:\$PATH\""
            ;;
    esac
    say "To update, run the installer again. To remove it: rm \"$dir/candor-approve\" \"$dir/candor-confirm\""
}

main
