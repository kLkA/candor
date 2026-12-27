//! Plans, a clock and folders for tests.

use crate::{files, hash, json, Account, Change, Clock, Plan, PlanOptions, Time};
use std::path::PathBuf;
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
