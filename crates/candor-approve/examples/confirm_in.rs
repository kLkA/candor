//! candor-confirm with its files in the folder of the first argument, for the tests. The released program has no such argument.

use candor::Ctx;
use candor_approve::{confirm, Place};
use std::io::{stdin, stdout};

fn main() {
    let folder = std::env::args().nth(1).expect("a folder");
    let env = confirm::Env { ctx: Ctx::of_program(), input: Box::new(stdin()), out: Box::new(stdout()), place: Ok(Place::in_folder(folder.as_ref())), now: None };
    std::process::exit(confirm::run(&[], env));
}
