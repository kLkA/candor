//! Flags of a command line. A flag can stand before, between and after the other arguments, with one or two hyphens.

use candor::text::{parse_duration, quote};
use std::collections::BTreeMap;

#[derive(Clone, Copy, PartialEq, Eq)]
pub enum Kind {
    Switch,
    Text,
    /// A time such as 30m.
    Time,
}

#[derive(Clone, Copy)]
pub struct Flag {
    pub name: &'static str,
    pub kind: Kind,
    /// The word for the value in the help.
    pub word: &'static str,
    pub help: &'static str,
}

/// The values of one run, and the other arguments.
#[derive(Default)]
pub struct Values {
    flags: BTreeMap<&'static str, String>,
    pub args: Vec<String>,
}

impl Values {
    pub fn get(&self, name: &str) -> &str {
        self.flags.get(name).map_or("", |v| v)
    }

    pub fn on(&self, name: &str) -> bool {
        self.get(name) == "true"
    }

    /// Reads a command line. `--` ends the flags.
    pub fn parse(flags: &[Flag], args: &[String]) -> Result<Values, String> {
        let mut out = Values::default();
        let mut args = args.iter();
        while let Some(arg) = args.next() {
            if arg == "--" {
                out.args.extend(args.cloned());
                break;
            }
            if arg.len() < 2 || !arg.starts_with('-') {
                out.args.push(arg.clone());
                continue;
            }
            let name = arg[1..].strip_prefix('-').unwrap_or(&arg[1..]);
            if name.starts_with(['-', '=']) {
                return Err(format!("bad flag syntax: {arg}"));
            }
            let (name, given) = name.split_once('=').map_or((name, None), |(n, v)| (n, Some(v.to_string())));
            let f = flags.iter().find(|f| f.name == name).ok_or_else(|| format!("flag provided but not defined: -{name}"))?;
            let wrong = |kind: &str, given: &str, flag: &str| format!("invalid {kind} {} for {flag}-{name}: parse error", quote(given));
            let value = match (f.kind, given) {
                (Kind::Switch, None) => "true".into(),
                (Kind::Switch, Some(v)) => match v.as_str() {
                    "1" | "t" | "T" | "true" | "TRUE" | "True" => "true".into(),
                    "0" | "f" | "F" | "false" | "FALSE" | "False" => "false".into(),
                    _ => return Err(wrong("boolean value", &v, "")),
                },
                (_, Some(v)) => v,
                (_, None) => args.next().cloned().ok_or_else(|| format!("flag needs an argument: -{name}"))?,
            };
            if f.kind == Kind::Time && parse_duration(&value).is_none() {
                return Err(wrong("value", &value, "flag "));
            }
            out.flags.insert(f.name, value);
        }
        Ok(out)
    }
}

/// A line for each flag: its name, the word for its value and its text.
pub fn help(flags: &[Flag]) -> String {
    let name = |f: &Flag| format!("--{} {}", f.name, f.word).trim().to_string();
    let width = flags.iter().map(|f| name(f).len()).max().unwrap_or(0);
    flags.iter().map(|f| format!("  {:<width$}  {}\n", name(f), f.help)).collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    const FLAGS: [Flag; 3] = [
        Flag { name: "json", kind: Kind::Switch, word: "", help: "" },
        Flag { name: "key", kind: Kind::Text, word: "file", help: "" },
        Flag { name: "for", kind: Kind::Time, word: "duration", help: "" },
    ];

    fn parse(line: &str) -> Result<Values, String> {
        Values::parse(&FLAGS, &line.split_whitespace().map(String::from).collect::<Vec<_>>())
    }

    #[test]
    fn flags_stand_everywhere() {
        let v = parse("a --key x -json - --for=10m b -- --key y").unwrap();
        assert_eq!((v.args.join(" "), v.on("json"), v.get("key"), v.get("for")), ("a - b --key y".into(), true, "x", "10m"));
        assert!(!parse("--json=false").unwrap().on("json"));
        for (line, want) in [
            ("--fast", "flag provided but not defined: -fast"),
            ("--key", "flag needs an argument: -key"),
            ("---x", "bad flag syntax: ---x"),
            ("--for soon", "invalid value \"soon\" for flag -for: parse error"),
            ("--json=x", "invalid boolean value \"x\" for -json: parse error"),
        ] {
            assert_eq!(parse(line).err().unwrap(), want);
        }
    }
}
