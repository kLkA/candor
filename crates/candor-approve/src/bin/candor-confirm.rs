use candor::Ctx;
use candor_approve::{arguments, confirm, Place};
use std::io::{stdin, stdout};

fn main() {
    let env = confirm::Env { ctx: Ctx::of_program(), input: Box::new(stdin()), out: Box::new(stdout()), place: Place::of_user(), now: None };
    std::process::exit(confirm::run(&arguments(), env));
}
