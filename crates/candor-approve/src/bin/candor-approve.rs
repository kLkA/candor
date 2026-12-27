use candor::{ConfirmTerminal, Ctx};
use candor_approve::{approve, arguments, Place};
use std::io::{stderr, stdin, stdout};

fn main() {
    let ask = ConfirmTerminal::default();
    let env = approve::Env { ctx: Ctx::of_program(), input: Box::new(stdin()), out: Box::new(stdout()), err: Box::new(stderr()), ask: &ask, place: Place::of_user() };
    std::process::exit(approve::run(&arguments(), env));
}
