//! Plans, a clock, folders and a terminal for tests.

use crate::{files, hash, json, Account, Change, Clock, Plan, PlanOptions, Time};
use std::fs::File;
use std::io::Read;
use std::os::fd::FromRawFd;
use std::path::PathBuf;
use std::ptr::null_mut;
use std::sync::Arc;

/// 2030-01-02T12:00:00Z
pub const NOON: Time = Time { seconds: 1_893_585_600, nanos: 0 };

pub fn clock(at: Time) -> Option<Clock> {
    Some(Arc::new(move || at))
}

pub fn alice() -> Account {
    Account { id: "u1".into(), name: "Alice".into(), kind: String::new(), site: "https://example.com".into() }
}

pub fn draft() -> Plan {
    Plan { service: "s".into(), account: alice(), action: "set".into(), target: "x".into(), changes: vec![Change::new("f", "a", "b")], basis: [("rev".into(), "1".into())].into(), ..Plan::default() }
}

/// A plan of [`NOON`] that works for an hour.
pub fn plan() -> Plan {
    draft().seal(&PlanOptions { now: clock(NOON), ..PlanOptions::default() }, &json::map([("text", "a < b & c".into())])).expect("a plan")
}

/// A new folder for one test.
pub fn folder() -> PathBuf {
    let path = std::env::temp_dir().join(format!("candor-test-{}", hash::random_text()));
    files::make_folder(&path).expect("a new folder");
    path
}

/// A terminal for a test: the side of the person, and the side of the program.
pub fn pty() -> (File, File) {
    let (mut person, mut program) = (0, 0);
    // SAFETY: the two numbers live longer than the call, and each new descriptor gets one owner.
    unsafe {
        assert_eq!(libc::openpty(&mut person, &mut program, null_mut(), null_mut(), null_mut()), 0);
        (File::from_raw_fd(person), File::from_raw_fd(program))
    }
}

/// Reads what a terminal shows until a text stands at its end.
pub fn read_to(person: &mut File, end: &str) -> String {
    let mut shown = vec![];
    while !shown.ends_with(end.as_bytes()) {
        let mut one = [0];
        person.read_exact(&mut one).expect("the terminal shows the text");
        shown.push(one[0]);
    }
    String::from_utf8_lossy(&shown).into_owned()
}
