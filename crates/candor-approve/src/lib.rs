//! The two programs of the person who approves: `candor-approve` shows a plan and signs the yes, and `candor-confirm` is the program that
//! another tool asks. This library only holds what the two share. For a program of your own, take the crate `candor`.

pub mod approve;
mod completion;
pub mod confirm;
mod flags;
mod place;
mod version;
mod waiting;

pub use place::Place;

/// The words of the command line of this process.
pub fn arguments() -> Vec<String> {
    std::env::args_os().skip(1).map(|a| a.to_string_lossy().into_owned()).collect()
}
