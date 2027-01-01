//! `candor-confirm`: the program that another tool asks before a write. It gives the plan to the person who runs `candor-approve wait`.

use crate::waiting::ask;
use crate::{version, Place};
use candor::json::indent;
use candor::{line, Answer, Clock, Ctx, Error, Plan, Result};
use std::io::{Read, Write};

const USAGE: &str = "candor-confirm: ask the person who runs candor-approve wait about a plan

It reads a plan as JSON on the standard input, shows it there, and checks the signature of the answer. Name its full path
in the settings file of a tool that asks a program before it writes, such as docket:

  {\"program\": \"/home/ana/.local/bin/candor-confirm\"}

The public keys that count are in ~/.config/candor/settings.json, or in /etc/candor/settings.json when this file exists:

  {\"approvers\": {\"ana\": \"<the public key that candor-approve new printed>\"}}

Exit status: 0 yes, 1 no with the reason in the first line of the output, 2 wrong command line. candor-confirm version
prints the version, and with --json as an object.
";

/// Far more than a plan needs.
const MAX_PLAN: u64 = 64 << 20;

/// What the program takes from outside.
pub struct Env<'a> {
    pub ctx: Ctx,
    pub input: Box<dyn Read + 'a>,
    pub out: Box<dyn Write + 'a>,
    pub place: Result<Place>,
    /// Replaces the time in a test.
    pub now: Option<Clock>,
}

/// Runs the program and returns the exit status.
pub fn run(args: &[String], mut env: Env) -> i32 {
    let words: Vec<&str> = args.iter().map(String::as_str).collect();
    let (text, exit) = match words[..] {
        [] => match decide(&mut env) {
            Ok(a) if a.yes => return 0,
            Ok(a) => (a.reason, 1),
            // Every failure is a no, and the person at the other end must see its cause.
            Err(e) => (e.refusal().map_or_else(|| e.to_string(), |r| r.cause.clone()), 1),
        },
        ["version" | "--version"] => (version::text("candor-confirm"), 0),
        ["version" | "--version", "--json"] => (indent(&version::json().encode()) + "\n", 0),
        ["help" | "--help" | "-h"] | ["help", "version"] | ["version", "help" | "--help" | "-h"] => (USAGE.into(), 0),
        _ => ("candor-confirm takes no arguments; see candor-confirm --help".into(), 2),
    };
    let text = if exit == 0 { text } else { line(&text) + "\n" };
    let _ = env.out.write_all(text.as_bytes()).and_then(|()| env.out.flush());
    exit
}

fn decide(env: &mut Env) -> Result<Answer> {
    let mut text = String::new();
    let read = (&mut env.input).take(MAX_PLAN).read_to_string(&mut text);
    read.map_err(|_| Error::other("the input is not a plan in JSON: it is not valid UTF-8"))?;
    let plan = Plan::from_json(&text).map_err(|e| Error::Other(format!("the input is not a plan in JSON: {e}")))?;
    let place = env.place.clone()?;
    let approvers = place.approvers()?;
    ask(&env.ctx, &place.waiting, &plan, approvers, env.now.clone())
}
