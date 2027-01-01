//! `candor-approve`: the side of the person who approves a plan of another program or of another computer.

use crate::completion::{self, SHELLS};
use crate::flags::{self, Flag, Kind, Values};
use crate::waiting::{Desk, TICK};
use crate::{version, Place};
use candor::json::{indent, map, Value};
use candor::text::{parse_duration, MINUTE};
use candor::{clean, files, hash, short, Approval, Confirmer, Ctx, End, Error, Plan, PlanOptions, PrivateKey, Result, Time};
use std::io::{Read, Write};
use std::path::Path;

const USAGE: &str = "candor-approve: approve a plan with a signature

  candor-approve new <key file> [--json]
      make a private key, and print its public key
  candor-approve sign <plan file, or -> --key <key file> --as <name> [--for 10m]
      show the plan, ask in the terminal, and print the signed approval
  candor-approve wait --key <key file> --as <name>
      show each plan that a program gives to candor-confirm, ask in the terminal, and send the signed answer
  candor-approve completion <shell>
      print the script that completes commands and flags in bash, zsh or fish
  candor-approve version [--json]
      print the version, the commit and the system

candor-approve <command> --help shows one command with an example. Exit status: 0 success, 1 failure or no approval,
2 wrong command line.
";

/// How long the answer of `wait` works. The other side takes it at once.
const ANSWER_LIFE: i64 = MINUTE;

/// What the program takes from outside.
pub struct Env<'a> {
    pub ctx: Ctx,
    pub input: Box<dyn Read + 'a>,
    pub out: Box<dyn Write + 'a>,
    pub err: Box<dyn Write + 'a>,
    /// Asks the person.
    pub ask: &'a dyn Confirmer,
    pub place: Result<Place>,
}

struct Command {
    name: &'static str,
    args: &'static str,
    text: &'static str,
    example: &'static str,
    count: usize,
    flags: &'static [Flag],
    run: fn(&mut Env, &Values) -> Run,
}

type Run = std::result::Result<(), Fault>;

/// Why a command ends without success.
enum Fault {
    /// The command line is wrong. The text says how.
    Usage(String),
    Failed(Error),
    /// The interrupt key.
    Stopped,
}

impl From<Error> for Fault {
    fn from(e: Error) -> Fault {
        Fault::Failed(e)
    }
}

const JSON: Flag = Flag { name: "json", kind: Kind::Switch, word: "", help: "print JSON" };
const KEY: Flag = Flag { name: "key", kind: Kind::Text, word: "file", help: "file with the private key" };
const AS: Flag = Flag { name: "as", kind: Kind::Text, word: "name", help: "name of the person, as in the settings file" };

const COMMANDS: [Command; 5] = [
    Command {
        name: "new",
        args: "<key file>",
        text: "Make a private key in a new file, and print its public key. The public key goes into the settings file of the\nprogram that applies the plan, or into the one of candor-confirm.",
        example: "ana.key",
        count: 1,
        flags: &[Flag { help: "print the public key as JSON", ..JSON }],
        run: new_key,
    },
    Command {
        name: "sign",
        args: "<plan file, or -> --key <key file> --as <name>",
        text: "Show the plan, ask in the terminal, and print the signed approval. The plan is the output of a plan command with\n--json. The approval ends with the plan, or after the time of --for.",
        example: "plan.json --key ana.key --as ana --for 10m",
        count: 1,
        flags: &[
            AS,
            Flag { name: "for", kind: Kind::Time, word: "duration", help: "how long the approval works; without it, until the plan ends" },
            Flag { help: "print JSON; an approval has no other form", ..JSON },
            KEY,
        ],
        run: sign,
    },
    Command {
        name: "wait",
        args: "--key <key file> --as <name>",
        text: "Wait for the plans that programs give to candor-confirm. Show each one, ask in the terminal, and send the signed\nanswer. The interrupt key (Ctrl-C) ends it.",
        example: "--key ana.key --as ana",
        count: 0,
        flags: &[AS, KEY],
        run: wait,
    },
    Command {
        name: "completion",
        args: "<shell>",
        text: "Print the script that completes commands, flags and file names in bash, zsh or fish. Its first lines say how to load it.",
        example: "bash",
        count: 1,
        flags: &[],
        run: print_completion,
    },
    Command { name: "version", args: "", text: "Print the version, the commit and the system.", example: "", count: 0, flags: &[JSON], run: print_version },
];

/// Runs the program and returns the exit status.
pub fn run(args: &[String], mut env: Env) -> i32 {
    let (text, exit) = match start(args, &mut env) {
        Ok(()) => return 0,
        Err(Fault::Stopped) => return 128 + libc::SIGINT,
        Err(Fault::Usage(e)) => (e, 2),
        Err(Fault::Failed(e)) => (e.to_string(), 1),
    };
    let _ = writeln!(env.err, "candor-approve: {}", clean(&text));
    exit
}

fn start(args: &[String], env: &mut Env) -> Run {
    if args.iter().any(|a| a.chars().any(char::is_control)) {
        return Err(Fault::Usage("an argument holds a line break or another control character".into()));
    }
    let words = args.iter().take_while(|a| matches!(a.as_str(), "help" | "--help" | "-h")).count();
    let (asked, args) = (words > 0, &args[words..]);
    let Some((name, rest)) = args.split_first() else {
        return Ok(print(env, USAGE)?);
    };
    let wrong = |cause: String, about: &str| Fault::Usage(format!("{cause}; see {about} --help"));
    let known = COMMANDS.iter().find(|c| c.name == name || name == "--version" && c.name == "version");
    let Some(c) = known else { return Err(wrong(format!("there is no command {name}"), "candor-approve")) };
    let about = format!("candor-approve {}", c.name);
    let help = [Flag { name: "help", ..JSON }, Flag { name: "h", ..JSON }];
    let v = Values::parse(&[c.flags, &help].concat(), rest).map_err(|e| wrong(e, &about))?;
    if asked || v.on("help") || v.on("h") {
        return Ok(print(env, &c.help(&about))?);
    }
    if v.args.len() != c.count {
        return Err(wrong(format!("the form of the command is: {}", format!("{about} {}", c.args).trim()), &about));
    }
    (c.run)(env, &v)
}

impl Command {
    fn help(&self, about: &str) -> String {
        let line = |rest: &str| format!("{about} {rest}").trim().to_string();
        let flags = if self.flags.is_empty() { String::new() } else { format!("flags:\n{}\n", flags::help(self.flags)) };
        format!("usage: {}\n\n{}\n\n{flags}example:\n  {}\n", line(self.args), self.text, line(self.example))
    }
}

fn print(env: &mut Env, text: &str) -> Result<()> {
    env.out.write_all(text.as_bytes()).and_then(|()| env.out.flush()).map_err(|e| Error::Other(format!("write the output: {}", files::words(&e))))
}

fn print_json(env: &mut Env, v: &Value) -> Result<()> {
    print(env, &(indent(&v.encode()) + "\n"))
}

fn print_version(env: &mut Env, v: &Values) -> Run {
    Ok(if v.on("json") { print_json(env, &version::json()) } else { print(env, &version::text("candor-approve")) }?)
}

fn print_completion(env: &mut Env, v: &Values) -> Run {
    let help = Flag { name: "help", help: "print the help", ..JSON };
    let commands = COMMANDS.map(|c| completion::Command {
        name: c.name,
        help: c.text.split_once('.').map_or(c.text, |(first, _)| first).replace('\n', " "),
        flags: [c.flags, &[help]].concat(),
        words: if c.name == "completion" { &SHELLS } else { &[] },
        file: c.args.contains("file") && c.count > 0,
    });
    let script = completion::script(&v.args[0], &commands).map_err(|e| Fault::Usage(format!("{e}; see candor-approve completion --help")))?;
    Ok(print(env, &script)?)
}

fn new_key(env: &mut Env, v: &Values) -> Run {
    let (key, file) = (PrivateKey::generate(), Path::new(&v.args[0]));
    // It never writes over a key that exists.
    let mut f = files::create_new(file).map_err(|e| files::fault("open", file, &e))?;
    f.write_all(key.to_pem().as_bytes()).and_then(|()| f.sync_all()).map_err(|e| files::fault("write", file, &e))?;
    let public = hash::to_base64(&key.public());
    Ok(if v.on("json") { print_json(env, &map([("public_key", public.into())])) } else { print(env, &format!("{public}\n")) }?)
}

/// The key and the name of the flags.
fn signer(v: &Values, command: &str) -> std::result::Result<(PrivateKey, String), Fault> {
    let (file, name) = (v.get("key"), v.get("as"));
    if file.is_empty() || name.is_empty() {
        return Err(Fault::Usage(format!("--key and --as are needed; see candor-approve {command} --help")));
    }
    let text = files::read_private(Path::new(file))?;
    let key = PrivateKey::from_pem(&String::from_utf8_lossy(&text)).map_err(|e| Error::Other(format!("{file} {e}")))?;
    Ok((key, name.into()))
}

fn sign(env: &mut Env, v: &Values) -> Run {
    let (key, name) = signer(v, "sign")?;
    let file = &v.args[0];
    let raw = if file == "-" {
        let mut raw = vec![];
        env.input.read_to_end(&mut raw).map_err(|e| Error::Other(format!("read the plan: {}", files::words(&e))))?;
        raw
    } else {
        files::read(file)?
    };
    let text = String::from_utf8(raw).map_err(|_| Error::other("this is not a plan in JSON: it is not valid UTF-8"))?;
    let plan = Plan::from_json(&text).map_err(|e| Error::Other(format!("this is not a plan in JSON: {e}")))?;
    // The hash is checked before the person reads the plan, and the signature checks it again.
    plan.verify(Time::now())?;
    let answer = env.ask.confirm(&env.ctx, &plan).map_err(|e| stopped(&env.ctx, e))?;
    if !answer.yes {
        return Err(Error::Other(format!("not approved: {}", answer.reason)).into());
    }
    let options = PlanOptions { life: parse_duration(v.get("for")).unwrap_or(0), ..PlanOptions::default() };
    Ok(print_json(env, &Approval::sign(&options, &plan, &name, &key)?.to_json())?)
}

/// The interrupt key is no failure that needs a text.
fn stopped(ctx: &Ctx, e: Error) -> Fault {
    if ctx.end() == Some(End::Cancelled) {
        Fault::Stopped
    } else {
        Fault::Failed(e)
    }
}

fn wait(env: &mut Env, v: &Values) -> Run {
    let (key, name) = signer(v, "wait")?;
    let place = env.place.clone()?;
    // A key that candor-confirm does not know would give a yes that never counts, so the person learns it now.
    if place.approvers()?.get(&name) != Some(&key.public()) {
        return Err(Error::Other(format!("{} does not hold the public key of this private key under the name {name}", place.settings.display())).into());
    }
    let desk = Desk::open(&place.waiting)?;
    let mut say = |text: &str| {
        let _ = writeln!(env.out, "{text}").and_then(|()| env.out.flush());
    };
    say("waiting for plans; Ctrl-C ends it");
    loop {
        for q in desk.questions(Time::now())? {
            let sent = match env.ask.confirm(&env.ctx, &q.plan) {
                Ok(a) if a.yes => {
                    let options = PlanOptions { life: ANSWER_LIFE, ..PlanOptions::default() };
                    match Approval::sign(&options, &q.plan, &name, &key) {
                        Ok(a) => q.yes(&a)?,
                        Err(e) => {
                            say(&format!("not approved: {}", clean(e.cause())));
                            continue;
                        }
                    }
                }
                Ok(a) => q.no(&a.reason)?,
                // Nobody can answer here, so the other side must not wait.
                Err(e) => {
                    let _ = q.no(&e.to_string());
                    return Err(stopped(&env.ctx, e));
                }
            };
            say(&if sent { format!("answered: {}", short(&q.plan.hash)) } else { format!("nobody waits for the plan {} any more", short(&q.plan.hash)) });
        }
        if env.ctx.check().is_err() {
            return Err(Fault::Stopped);
        }
        std::thread::sleep(TICK);
    }
}

#[cfg(test)]
mod tests;
