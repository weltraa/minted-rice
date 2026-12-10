#!/bin/bash
# Minted Rice · MIT License.
set -euo pipefail

fail() {
    printf '✘ %s\n' "$1" >&2
    exit 1
}

(( EUID != 0 )) || fail "Run this installer as your desktop user."
[[ $(uname -s) == Linux && $(uname -m) == x86_64 ]] ||
    fail "The bundled wizard requires x86-64 Linux."
[[ ${HOME:-} == /* ]] || fail "HOME must be an absolute path."

desktop="$HOME/Desktop"
if command -v xdg-user-dir >/dev/null; then
    configured=$(xdg-user-dir DESKTOP) || configured=
    if [[ $configured == /* && $configured != "$HOME" ]]; then
        desktop=$configured
    fi
fi

if ! command -v git >/dev/null; then
    printf '==> Installing Git\n'
    sudo apt-get update
    sudo apt-get install -y git
fi

repo_url=https://github.com/weltraa/minted-rice.git
projects="$desktop/Projects"
checkout="$projects/minted-rice"
mkdir -p -- "$projects"
if [[ -e $checkout || -L $checkout ]]; then
    [[ -e $checkout/.git ]] || fail "Another item occupies $checkout."
    top=$(git -C "$checkout" rev-parse --show-toplevel) ||
        fail "Cannot read the existing checkout at $checkout."
    [[ $top -ef $checkout ]] || fail "Unexpected Git checkout at $checkout."
    origin=$(git -C "$checkout" config --local --get remote.origin.url) ||
        fail "The checkout at $checkout has no origin."
    case ${origin%.git} in
        https://github.com/weltraa/minted-rice | \
        git@github.com:weltraa/minted-rice | \
        ssh://git@github.com/weltraa/minted-rice)
            printf '==> Using existing checkout at %s\n' "$checkout" ;;
        *) fail "The checkout at $checkout belongs to another repository." ;;
    esac
else
    printf '==> Cloning Minted Rice into %s\n' "$checkout"
    git clone -- "$repo_url" "$checkout"
fi

cd -- "$checkout"
wizard=./bin/minted-rice-linux-amd64
[[ -f $wizard && -x $wizard ]] ||
    fail "Missing executable $wizard. Check that this checkout is up to date."

if (( $# )); then
    exec "$wizard" "$@"
fi

printf '✓ Done ✨\n  -> cd %q\n  -> %s list\n' "$checkout" "$wizard"
