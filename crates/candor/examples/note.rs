//! A small tool that writes a line into a file. The "service" is the file `note.txt` in this folder.
//!
//! Run `cargo run --example note -- "buy bread"`.

use candor::{apply, files, json, refuse, Account, Change, Code, ConfirmTerminal, Ctx, Guard, Plan, PlanOptions, Result, Store, Target};
use std::collections::BTreeMap;

const FILE: &str = "note.txt";

fn text() -> Result<String> {
    Ok(String::from_utf8_lossy(&files::read_if_there(FILE)?.unwrap_or_default()).into_owned())
}

fn me() -> Account {
    Account { id: "local".into(), name: "this folder".into(), kind: String::new(), site: FILE.into() }
}

/// The same function gives the values for the plan and for the check before the write, so they cannot differ.
fn basis() -> Result<BTreeMap<String, String>> {
    Ok([("text".to_string(), text()?)].into())
}

/// The write of one plan.
struct Note<'a> {
    me: Account,
    plan: &'a Plan,
    new: String,
}

impl<'a> Note<'a> {
    fn of(plan: &'a Plan) -> Result<Note<'a>> {
        Ok(Note { me: me(), plan, new: json::parse(&plan.payload)?.text().into() })
    }
}

impl Target for Note<'_> {
    fn service(&self) -> &str {
        "note"
    }
    fn account(&self) -> &Account {
        &self.me
    }
    fn basis(&mut self, _: &Ctx) -> Result<BTreeMap<String, String>> {
        // The person saw the changes and not the payload, so both must say the same.
        if self.plan.target != FILE || self.plan.changes.len() != 1 || self.plan.changes[0].to != self.new {
            return Err(refuse(Code::PlanUnusable, "write the note", "the plan does not show what it would write", "make a new plan").into());
        }
        basis()
    }
    fn write(&mut self, _: &Ctx) -> Result<()> {
        files::replace(FILE.as_ref(), self.new.as_bytes())
    }
}

fn change(new: &str) -> Result<()> {
    if new.is_empty() {
        return Err(refuse(Code::InvalidInput, "write the note", "there is no text", "give the text as an argument").into());
    }
    let draft = Plan { service: "note".into(), account: me(), action: "write".into(), target: FILE.into(), changes: vec![Change::new("text", text()?, new)], basis: basis()?, ..Plan::default() };
    let plan = draft.seal(&PlanOptions::default(), &new.into())?;
    let (ask, ledger) = (ConfirmTerminal::default(), Store::new(".note-plans"));
    let guard = Guard { confirm: Some(&ask), ledger: &ledger, now: None };
    apply(&Ctx::of_program(), &plan, &mut Note::of(&plan)?, &guard)
}

fn main() {
    let new = std::env::args().nth(1).unwrap_or_default();
    match change(&new) {
        Ok(()) => println!("done"),
        Err(e) => {
            eprint!("{}", e.refusal().map_or_else(|| format!("{e}\n"), |r| r.text()));
            std::process::exit(e.code().map_or(1, |c| c.exit()));
        }
    }
}
