#!/bin/sh
# Runs the steps "With docket" of docs/guide.md with the real programs and the invented tracker inside docket.
#
#   CANDOR_TEST_HOME_IS_MINE=yes sh tests/with-docket.sh
#
# candor-approve, candor-confirm and docket must be in the PATH, and it needs Python 3 for a terminal. It writes the settings of both tools
# into the home folder, so it runs only on a computer for tests, such as a container, and stops when a settings file is there.
set -eu

[ "${CANDOR_TEST_HOME_IS_MINE:-}" = yes ] || {
    echo 'read the first lines of this script' >&2
    exit 2
}
for file in ~/.config/candor/settings.json ~/.config/docket/settings.json /etc/candor/settings.json /etc/docket/settings.json; do
    [ ! -e "$file" ] || {
        echo "$file is there, and this test must not change it" >&2
        exit 2
    }
done
tmp=$(mktemp -d)
key=$HOME/.config/candor/ana.key

# in_terminal ANSWER COMMAND... runs a command in a terminal of its own, and types the answer to each question.
cat >"$tmp/terminal.py" <<'P'
import os, pty, sys
child, terminal = pty.fork()
if child == 0:
    os.execvp(sys.argv[2], sys.argv[2:])
last = b""
while True:
    try:
        part = os.read(terminal, 65536)
    except OSError:
        break
    if not part:
        break
    os.write(1, part)
    last = (last + part)[-100:]
    if last.endswith(b"Type yes: "):
        os.write(terminal, sys.argv[1].encode() + b"\n")
        last = b""
sys.exit(os.waitstatus_to_exitcode(os.waitpid(child, 0)[1]) & 255)
P
in_terminal() { python3 "$tmp/terminal.py" "$@"; }

# expect STATUS TEXT COMMAND... runs a command and checks both.
expect() {
    want=$1 text=$2 got=0
    shift 2
    "$@" >"$tmp/out" 2>&1 || got=$?
    if [ "$got" != "$want" ] || ! grep -qF -- "$text" "$tmp/out"; then
        printf 'not as expected (%s, not %s, with "%s"): %s\n' "$got" "$want" "$text" "$*" >&2
        cat "$tmp/out" >&2
        exit 1
    fi
}

plan() {
    docket --demo plan comment DEMO-1 --text "$1" --json >"$tmp/plan.json"
    hash=$(sed -n 's/^  "hash": "\([0-9a-f]*\)"$/\1/p' "$tmp/plan.json")
}

# Step 1 and 2.
mkdir -p ~/.config/candor ~/.config/docket
public=$(candor-approve new "$key")
echo "{\"approvers\": {\"ana\": \"$public\"}}" > ~/.config/candor/settings.json
echo "{\"program\": \"$(command -v candor-confirm)\"}" > ~/.config/docket/settings.json

plan 'The fix is in version 1.4.'
expect 22 'nobody waits for plans' docket --demo apply "$hash"

# Step 3 and 4.
for answer in no yes; do
    in_terminal "$answer" candor-approve wait --key "$key" --as ana >"$tmp/wait-$answer" 2>&1 &
    until grep -qs 'waiting for plans' "$tmp/wait-$answer"; do sleep 0.1; done
    if [ "$answer" = no ]; then
        expect 22 'the person did not type yes' docket --demo apply "$hash"
    else
        expect 0 'done: add_comment DEMO-1' docket --demo apply "$hash"
    fi
    grep -qF 'new comment: (empty) -> "The fix is in version 1.4."' "$tmp/wait-$answer"
    pkill -INT candor-approve
    wait || true
done
expect 24 already_applied docket --demo apply "$hash"

# An approval by hand.
echo "{\"program\": \"$(command -v candor-confirm)\", \"approvers\": {\"ana\": \"$public\"}}" > ~/.config/docket/settings.json
plan 'By hand.'
in_terminal yes sh -c "candor-approve sign '$tmp/plan.json' --key '$key' --as ana --for 10m >'$tmp/approval.json'" >/dev/null
expect 0 'done: add_comment DEMO-1' docket --demo apply "$hash" --approval "$tmp/approval.json"
expect 24 already_applied docket --demo apply "$hash" --approval "$tmp/approval.json"

# Only the lock of the person stays.
for file in ~/.local/state/candor/waiting/*; do
    [ "${file##*/}" = person.lock ]
done
echo 'candor and docket work together'
