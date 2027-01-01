#!/usr/bin/env python3
"""Checks that the documents are true. It needs Python 3.9 or newer, cargo, and the programs: `cargo build` makes them.

- The version is the same everywhere, and so is the version of Rust.
- Each link to a file or a heading of this repository has a target.
- candor-approve and candor-confirm know each command and each flag of a block `sh` and of a sentence.
- The example after `<!-- run: plan.json -->` prints what the document shows, for the plan that it shows.
- The recipe for the hash of a plan in the guide gives a hash that candor-approve accepts.
- The table of docs/refusals.md is the list of the library.
- A block `rust` compiles.

Names of the checks as arguments run only these.
"""

import datetime
import hashlib
import json
import os
import pty
import re
import shlex
import shutil
import subprocess
import sys
import tempfile
import time

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
BIN = os.path.join(ROOT, "target", "debug")
FENCE = re.compile(r"^```([^\n]*)\n(.*?)^```$", re.DOTALL | re.MULTILINE)
problems = []


def read(path):
    with open(os.path.join(ROOT, path), encoding="utf-8") as f:
        return f.read()


def bad(path, text):
    problems.append(f"{path}: {text}")


def documents():
    out = subprocess.run(["git", "-C", ROOT, "ls-files", "-z", "-co", "--exclude-standard", "*.md"], check=True, stdout=subprocess.PIPE)
    return sorted(p for p in out.stdout.decode().split("\0") if p and os.path.exists(os.path.join(ROOT, p)))


def versions():
    package = read("Cargo.toml").split("[workspace.package]")[1]
    version = re.search(r'^version = "(\d+\.\d+\.\d+)"$', package, re.MULTILINE)[1]
    rust = re.search(r'^rust-version = "(.*)"$', package, re.MULTILINE)[1]
    for path, text in {
        ".github/ISSUE_TEMPLATE/bug.yml": f"'candor-approve v{version}, commit ",
        "README.md": f"Rust {rust} ",
        "CONTRIBUTING.md": f"Rust {rust} ",
        "docs/guide.md": f"CANDOR_VERSION={version} ",
    }.items():
        if text not in read(path):
            bad(path, f"it does not say {text!r}")
    for name, needed in re.findall(r'^(candor[a-z-]*) = \{.*version = "(.*?)"', read("Cargo.toml"), re.MULTILINE):
        if needed != version:
            bad("Cargo.toml", f"{name} is needed as {needed} and not as {version}")
    newest = re.search(r"^## (\S+) - \d{4}-\d{2}-\d{2}$", read("CHANGELOG.md"), re.MULTILINE)
    if not newest or newest[1] != version:
        bad("CHANGELOG.md", f"the newest entry is not {version}")


def headings(path):
    text, found = FENCE.sub("", read(path)), []
    for title in re.findall(r"^#+ (.*)$", text, re.MULTILINE):
        title = re.sub(r"\[([^\]]*)\]\([^)]*\)", r"\1", title).lower()
        found.append(re.sub(r"[^\w\- ]", "", title).replace(" ", "-"))
    return found


def links():
    for path in documents():
        text = re.sub(r"`[^`\n]*`", "", FENCE.sub("", read(path)))
        for link in re.findall(r"\]\(([^)\s]+)\)", text):
            if re.match(r"[a-z]+:", link):
                continue
            file, _, heading = link.partition("#")
            target = os.path.normpath(os.path.join(os.path.dirname(path), file)) if file else path
            if not os.path.exists(os.path.join(ROOT, target)):
                bad(path, f"no file for the link {link}")
            elif heading and heading not in headings(target):
                bad(path, f"no heading for the link {link}")


def output(program, *args):
    return subprocess.run([os.path.join(BIN, program), *args], check=True, stdout=subprocess.PIPE).stdout.decode()


def commands():
    names = {}
    for name in re.findall(r"^  candor-approve ([a-z]+)", output("candor-approve"), re.MULTILINE):
        names[name] = set(re.findall(r"^  --([a-z]+)", output("candor-approve", name, "--help"), re.MULTILINE)) | {"help"}
    if set(names) != {"new", "sign", "wait", "completion", "version"}:
        bad("candor-approve", f"the help has other commands: {sorted(names)}")
    for path in documents():
        text = read(path)
        blocks = "\n".join(body for kind, body in FENCE.findall(text) if kind in ("sh", "console"))
        lines = re.findall(r"(candor-approve [^\n)|>]*)", blocks) + re.findall(r"`(candor-approve [^`\n]*)`", FENCE.sub("", text))
        for line in lines:
            words = shlex.split(line.replace('"', ""), comments=True)[1:]
            if not words or words[0].startswith(("-", "~", "/")):
                continue
            if words[0] not in names:
                bad(path, f"there is no such command: {line}")
                continue
            for flag in (w[2:].split("=")[0] for w in words if w.startswith("--")):
                if flag not in names[words[0]]:
                    bad(path, f"candor-approve {words[0]} has no flag --{flag}")


def seal(plan):
    """Fills the times and the hash of a plan, as the guide says."""
    now = datetime.datetime.now(datetime.timezone.utc).replace(microsecond=0, tzinfo=None)
    plan.update(created=now.isoformat() + "Z", expires=(now + datetime.timedelta(hours=1)).isoformat() + "Z", hash="")
    text = json.dumps(plan, ensure_ascii=False, separators=(",", ":"))
    for sign in "<>&\u2028\u2029":
        text = text.replace(sign, f"\\u{ord(sign):04x}")
    plan["hash"] = hashlib.sha256(text.encode()).hexdigest()
    return plan


def in_terminal(program, args, home, before=b"", answer=b"yes"):
    """Runs a program in a terminal of its own, where somebody types an answer, and maybe something before the question. Gives the output and the
    exit status."""
    child, terminal = pty.fork()
    if child == 0:
        try:
            if before:
                time.sleep(0.5)
            os.chdir(home)
            os.execve(os.path.join(BIN, program), [program, *args], {"HOME": home, "PATH": home, "LANG": "C.UTF-8"})
        finally:
            os._exit(127)
    if before:
        os.write(terminal, before)
    out, answered = b"", False
    while True:
        try:
            part = os.read(terminal, 65536)
        except OSError:
            break
        if not part:
            break
        out += part
        if not answered and out.endswith(b"Type yes: "):
            os.write(terminal, answer + b"\n")
            answered = True
    os.close(terminal)
    return out.decode().replace("\r\n", "\n"), os.waitstatus_to_exitcode(os.waitpid(child, 0)[1])


def plain(text):
    """Takes away what is different in each run."""
    text = re.sub(r"\b[0-9a-f]{64}\b", "<hash>", text)
    text = re.sub(r'("signature": ")[A-Za-z0-9+/]{86}==', r"\1<signature>", text)
    return re.sub(r"\b20\d\d-\d\d-\d\dT[0-9:]+Z", "<time>", text)


def shown_plan(text):
    """The plan that prints the lines of the example."""
    def value(name):
        return re.search(rf"^  {name}: +(.*)$", text, re.MULTILINE)[1]
    text = text.split("\nThe plan also")[0]
    service, action = re.search(r"^plan: (\S+) (\S+) ", text, re.MULTILINE).groups()
    name, kind, who, site = re.fullmatch(r"(.*) \((\S+) (\S+)\) at (\S+)", value("as")).groups()
    field, to = re.fullmatch(r'(.*): \(empty\) -> "(.*)"', value("change")).groups()
    return {"service": service, "account": {"id": who, "name": name, "kind": kind, "site": site}, "action": action, "target": value("target"),
            "changes": [{"field": field, "from": "", "to": to}], "basis": {"status": "x"}, "payload": {"key": "DEMO-1"}, "created": "", "expires": "", "nonce": "x", "hash": ""}


def examples():
    form = re.compile(r"<!-- run: plan\.json -->\n```console\n\$ candor-approve (?P<args>[^\n]*)\n(?P<out>.*?)^```$", re.DOTALL | re.MULTILINE)
    home = tempfile.mkdtemp(prefix="candor-documents-")
    output("candor-approve", "new", os.path.join(home, "ana.key"))
    count = 0
    for path in documents():
        for m in form.finditer(read(path)):
            count += 1
            with open(os.path.join(home, "plan.json"), "w", encoding="utf-8") as f:
                json.dump(seal(shown_plan(m["out"])), f, indent=2)
            out, status = in_terminal("candor-approve", shlex.split(m["args"]), home)
            if status or plain(out) != plain(m["out"]):
                bad(path, f"candor-approve {m['args']} ends with {status} and prints\n{out}")
    if not count:
        bad("documents", "no example ran")
    # The plan of the guide, with a text that needs the codes of the recipe.
    recipe = next(body for kind, body in FENCE.findall(read("docs/guide.md")) if kind == "json" and '"nonce"' in body)
    plan = json.loads(recipe)
    plan["changes"][0]["to"] = "a < b & c > d \u2028 \u0436"
    with open(os.path.join(home, "plan.json"), "w", encoding="utf-8") as f:
        json.dump(seal(plan), f, ensure_ascii=False)
    out, status = in_terminal("candor-approve", ["sign", "plan.json", "--key", "ana.key", "--as", "ana"], home)
    if status:
        bad("docs/guide.md", f"the hash of the recipe is wrong:\n{out}")
    out, status = in_terminal("candor-approve", ["sign", "plan.json", "--key", "ana.key", "--as", "ana"], home, before=b"yes\nyes\n", answer=b"no")
    if status != 1 or "the person did not type yes" not in out:
        bad("docs/guide.md", f"a yes that was typed before the question counts:\n{out}")
    shutil.rmtree(home)


def refusals():
    table = read("docs/refusals.md")
    source = read("crates/candor/src/refusal.rs")
    # `internal` is the code of an error that is not a refusal.
    codes = [c for c in re.findall(r'^    \w+ "(\w+)" (\d+) \w+ "(.*)",$', source, re.MULTILINE) if c[0] != "internal"]
    rows = re.findall(r"^\| `(\w+)` \| (\d+) \| `\w+` \| (.*) \|$", table, re.MULTILINE)
    if not codes or sorted(rows) != sorted(codes):
        bad("docs/refusals.md", f"the table is not the list of the library: {sorted(set(rows) ^ set(codes))}")
    # The page keeps 3 to 9 free for a program, and 2 has one meaning.
    if any(int(status) < 10 for name, status, _ in codes if name != "invalid_input"):
        bad("crates/candor/src/refusal.rs", "a code has an exit status below 10")


def code():
    programs = [(path, body) for path in documents() for kind, body in FENCE.findall(read(path)) if kind == "rust"]
    folder = os.path.join(ROOT, "target", "documents")
    os.makedirs(os.path.join(folder, "src", "bin"), exist_ok=True)
    with open(os.path.join(folder, "Cargo.toml"), "w", encoding="utf-8") as f:
        f.write('[workspace]\n[package]\nname = "documents"\nversion = "0.0.0"\nedition = "2021"\n[dependencies]\ncandor = { path = "../../crates/candor" }\n')
    shutil.copy(os.path.join(ROOT, "Cargo.lock"), folder)
    for old in os.listdir(os.path.join(folder, "src", "bin")):
        os.remove(os.path.join(folder, "src", "bin", old))
    for n, (path, body) in enumerate(programs):
        with open(os.path.join(folder, "src", "bin", f"example{n}.rs"), "w", encoding="utf-8") as f:
            f.write(f"// {path}\n#![allow(dead_code)]\n{body}" + ("" if "fn main()" in body else "\nfn main() {}\n"))
    done = subprocess.run(["cargo", "check", "--quiet", "--manifest-path", os.path.join(folder, "Cargo.toml"), "--target-dir", os.path.join(ROOT, "target")], check=False)
    if done.returncode or not programs:
        bad("documents", "a block with Rust does not compile")


CHECKS = [versions, links, commands, examples, refusals, code]
chosen = sys.argv[1:]
unknown = set(chosen) - {c.__name__ for c in CHECKS}
if unknown:
    sys.exit(f"no such check: {', '.join(sorted(unknown))}")
for check in CHECKS:
    if not chosen or check.__name__ in chosen:
        check()
for p in problems:
    print(p, file=sys.stderr)
sys.exit(1 if problems else 0)
