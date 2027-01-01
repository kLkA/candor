//! Writes the script that completes the commands and flags of `candor-approve` in a shell. The script holds the whole list, so it never
//! starts the program.

use crate::flags::{Flag, Kind};
use candor::text::quote as quoted;

pub const SHELLS: [&str; 3] = ["bash", "zsh", "fish"];

/// One command with the words and flags that can follow it.
pub struct Command {
    pub name: &'static str,
    pub help: String,
    pub flags: Vec<Flag>,
    /// The values of the argument.
    pub words: &'static [&'static str],
    /// The argument is the name of a file.
    pub file: bool,
}

/// The script for a shell.
pub fn script(shell: &str, commands: &[Command]) -> Result<String, String> {
    match shell {
        "bash" => Ok(bash(commands)),
        "zsh" => Ok(zsh(commands)),
        "fish" => Ok(fish(commands)),
        _ => Err(format!("there is no completion for {}; use one of: {}", quoted(shell), SHELLS.join(", "))),
    }
}

fn joined<T>(all: impl IntoIterator<Item = T>, between: &str, text: impl Fn(T) -> String) -> String {
    all.into_iter().map(text).collect::<Vec<_>>().join(between)
}

/// Puts a text into single quotes.
fn quote(s: &str) -> String {
    format!("'{}'", s.replace('\'', r"'\''"))
}

fn fish_quote(s: &str) -> String {
    format!("'{}'", s.replace('\\', r"\\").replace('\'', r"\'"))
}

/// The flags with a value, each once. The word for the value says if it is a file.
fn values(commands: &[Command]) -> Vec<Flag> {
    let mut out: Vec<Flag> = vec![];
    for f in commands.iter().flat_map(|c| &c.flags) {
        if f.kind != Kind::Switch && !out.iter().any(|o| o.name == f.name) {
            out.push(*f);
        }
    }
    out
}

/// The loop that finds the command. bash and zsh differ only in the names of the words.
fn find(commands: &[Command], first: usize, words: &str, current: &str) -> String {
    format!(
        r#"    for ((i = {first}; i < {current}; i++)); do
        case ${{{words}[i]}} in
            {values}) ((i++)); [[ ${{{words}[i]}} == '=' ]] && ((i++)) ;;
            {names}) [[ -z $place ]] && place=${{{words}[i]}} ;;
        esac
    done
"#,
        values = joined(values(commands), "|", |f| format!("--{}", f.name)),
        names = joined(commands, "|", |c| c.name.into())
    )
}

fn bash(commands: &[Command]) -> String {
    let mut out = String::from(
        r#"# Completion of candor-approve for bash. For this shell:
#   eval "$(candor-approve completion bash)"
# For every shell, put that line into ~/.bashrc.
_candor_approve() {
    local place="" word i list="" flags="" files="" cur=${COMP_WORDS[COMP_CWORD]} prev=${COMP_WORDS[COMP_CWORD-1]}
    COMPREPLY=()
    if [[ $cur == '=' ]]; then
        cur=""
    elif [[ $prev == '=' && COMP_CWORD -gt 2 ]]; then
        prev=${COMP_WORDS[COMP_CWORD-2]}
    fi
"#,
    );
    out += &find(commands, 1, "COMP_WORDS", "COMP_CWORD");
    out += "    case $prev in\n";
    for f in values(commands) {
        out += &format!("        --{}) {} ;;\n", f.name, if f.word == "file" { "files=yes" } else { "return" });
    }
    out += "        *)\n            case $place in\n";
    out += &format!("                '') list='{} help' flags='--help --version' ;;\n", joined(commands, " ", |c| c.name.into()));
    for c in commands {
        let flags = joined(&c.flags, " ", |f| format!("--{}", f.name));
        out += &format!("                {}) list='{}' flags='{}'{} ;;\n", c.name, c.words.join(" "), flags, if c.file { " files=yes" } else { "" });
    }
    out + r#"            esac
            [[ $cur == -* ]] && list=$flags files=""
            ;;
    esac
    if [[ -n $files ]]; then
        compopt -o filenames 2>/dev/null
        while IFS= read -r word; do COMPREPLY+=("$word"); done < <(compgen -f -- "$cur")
        return
    fi
    while IFS= read -r word; do COMPREPLY+=("$word"); done < <(compgen -W "$list" -- "$cur")
}
complete -F _candor_approve candor-approve
"#
}

fn zsh(commands: &[Command]) -> String {
    let mut out = String::from(
        r#"#compdef candor-approve
# Completion of candor-approve for zsh. For this shell, after compinit:
#   source <(candor-approve completion zsh)
# For every shell, put that line into ~/.zshrc after compinit, or save the output as _candor-approve in a folder of $fpath.
_candor_approve() {
    local place="" files="" prev=${words[CURRENT-1]}
    local -i i
    local -a list flags
"#,
    );
    // A name, a colon and its text, as `_describe` reads them. No name here holds a colon.
    let item = |name: &str, help: &str| format!("\n                {}", quote(&format!("{name}:{help}")));
    out += &find(commands, 2, "words", "CURRENT");
    out += "    case $prev in\n";
    for f in values(commands) {
        out += &format!("        --{}) {}; return ;;\n", f.name, if f.word == "file" { "_files" } else { "_message value" });
    }
    out += "    esac\n    case $place in\n        '')\n            list=(";
    out += &joined(commands, "", |c| item(c.name, &c.help));
    out += &format!("{})\n            flags=({}{})\n            ;;\n", item("help", "explain a command"), item("--help", "print the help"), item("--version", "print the version"));
    for c in commands {
        let words = joined(c.words, "", |w| format!("\n                {w}"));
        let flags = joined(&c.flags, "", |f| item(&format!("--{}", f.name), f.help));
        out += &format!("        {})\n            list=({words})\n            flags=({flags})\n{}            ;;\n", c.name, if c.file { "            files=yes\n" } else { "" });
    }
    out + r#"    esac
    if [[ ${words[CURRENT]} == -* ]]; then
        _describe -o flag flags
        return
    fi
    (( ${#list} )) && _describe word list
    [[ -n $files ]] && _files
}
if [[ ${funcstack[1]} == _candor_approve || ${funcstack[1]} == _candor-approve ]]; then
    _candor_approve "$@"
else
    compdef _candor_approve candor-approve
fi
"#
}

fn fish(commands: &[Command]) -> String {
    let mut out = format!(
        r#"# Completion of candor-approve for fish. For this shell:
#   candor-approve completion fish | source
# For every shell: candor-approve completion fish > ~/.config/fish/completions/candor-approve.fish
function __candor_approve_place
    set -l tokens (commandline -opc)
    set -e tokens[1]
    set -l skip no
    for word in $tokens
        if test $skip = yes
            set skip no
            continue
        end
        switch $word
            case {values}
                set skip yes
            case {names}
                echo $word
                return
        end
    end
    echo ''
end
function __candor_approve_at
    test (__candor_approve_place) = "$argv[1]"
end
complete -c candor-approve -f
"#,
        values = joined(values(commands), " ", |f| format!("--{}", f.name)),
        names = joined(commands, " ", |c| c.name.into())
    );
    let at = |place: &str| format!("complete -c candor-approve -n \"__candor_approve_at '{place}'\"");
    for c in commands {
        out += &format!("{} -a {} -d {}\n", at(""), c.name, fish_quote(&c.help));
    }
    out += &format!("{} -a help -d 'explain a command'\n", at(""));
    out += &format!("{} -l help -d 'print the help'\n{} -l version -d 'print the version'\n", at(""), at(""));
    for c in commands {
        for w in c.words {
            out += &format!("{} -a {w}\n", at(c.name));
        }
        if c.file {
            out += &format!("{} -F\n", at(c.name));
        }
        for f in &c.flags {
            let value = match f.kind {
                Kind::Switch => "",
                _ if f.word == "file" => " -r -F",
                _ => " -x",
            };
            out += &format!("{} -l {}{value} -d {}\n", at(c.name), f.name, fish_quote(f.help));
        }
    }
    out
}
