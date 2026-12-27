use crate::clean::line;
use crate::ctx::Ctx;
use crate::plan::Plan;
use crate::program::{self, Failure};
use crate::refusal::{Error, Result};
use std::fs::OpenOptions;
use std::io::{BufRead, BufReader, Read, Write};
use std::os::fd::AsRawFd;
use std::sync::mpsc::channel;

/// The decision about one plan.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Answer {
    pub yes: bool,
    /// Explains a no.
    pub reason: String,
}

impl Answer {
    pub fn yes() -> Answer {
        Answer { yes: true, reason: String::new() }
    }

    pub fn no(reason: impl Into<String>) -> Answer {
        Answer { yes: false, reason: reason.into() }
    }
}

/// Decides about a plan. An error counts as a no. A program of a person can take this part; see [`ConfirmProgram`].
pub trait Confirmer: Send + Sync {
    fn confirm(&self, ctx: &Ctx, plan: &Plan) -> Result<Answer>;
}

impl<F: Fn(&Ctx, &Plan) -> Result<Answer> + Send + Sync> Confirmer for F {
    fn confirm(&self, ctx: &Ctx, plan: &Plan) -> Result<Answer> {
        self(ctx, plan)
    }
}

/// The two sides of a terminal.
pub type Terminal = (Box<dyn Read + Send>, Box<dyn Write + Send>);

/// The plan with what a person needs again before the answer. A long plan pushes its first lines off the screen, so the service, the account and
/// the target stand at the end too.
fn question(plan: &Plan) -> String {
    let brief = |text: String| {
        let text = line(&text);
        match text.char_indices().nth(150) {
            Some((end, _)) => format!("{}...", &text[..end]),
            None => text,
        }
    };
    let mut out = plan.text() + "\n";
    if !matches!(plan.payload.as_str(), "" | "null") {
        out += "The plan also holds data for the tool, and it is not shown here.\n";
    }
    let service = brief(format!("{}, {}", plan.service, plan.action));
    out + &format!("  service: {service}\n  as:      {}\n  target:  {}\n", brief(plan.account.to_string()), brief(plan.target.clone()))
}

/// Shows the plan and asks a person. Only the full word "yes" is a yes, and only when it is typed after the question.
#[derive(Default)]
pub struct ConfirmTerminal {
    /// Gives the terminal in a test. None opens /dev/tty, so text in a pipe cannot answer the question.
    pub open: Option<Box<dyn Fn() -> Option<Terminal> + Send + Sync>>,
}

fn terminal() -> Option<Terminal> {
    let tty = OpenOptions::new().read(true).write(true).open("/dev/tty").ok()?;
    // What a person typed before the question is no answer to it.
    // SAFETY: the descriptor belongs to the file, which is open.
    unsafe { libc::tcflush(tty.as_raw_fd(), libc::TCIFLUSH) };
    Some((Box::new(tty.try_clone().ok()?), Box::new(tty)))
}

impl Confirmer for ConfirmTerminal {
    fn confirm(&self, ctx: &Ctx, plan: &Plan) -> Result<Answer> {
        let Some((from, mut to)) = self.open.as_ref().map_or_else(terminal, |open| open()) else {
            return Err(Error::other("there is no terminal to ask in; a person must apply the plan in a terminal, or sign an approval"));
        };
        write!(to, "{}Apply this plan? Type yes: ", question(plan)).and_then(|()| to.flush()).map_err(|_| Error::other("the terminal does not show the plan"))?;
        let (send, answer) = channel();
        std::thread::spawn(move || {
            let mut raw = Vec::new();
            let _ = BufReader::new(from).read_until(b'\n', &mut raw);
            let _ = send.send(raw);
        });
        let raw = ctx.receive(&answer).map_err(|e| Error::Other(e.to_string()))?.unwrap_or_default();
        if raw.is_empty() {
            return Err(Error::other("the terminal closed before an answer"));
        }
        Ok(if String::from_utf8_lossy(&raw).trim() == "yes" { Answer::yes() } else { Answer::no("the person did not type yes") })
    }
}

/// Asks an external program. It gets the plan as JSON on standard input. Exit status 0 is a yes, and 1 is a no with the first line of its
/// output as the reason. Everything else is an error, so it is a no too. The JSON also holds the payload, the raw input of the write.
///
/// The end of the context stops the program and the processes that it started, but not a process that is left when the program ends by itself.
/// The program has no terminal, so it cannot ask in the one of its
/// caller; [`ConfirmTerminal`] does that.
pub struct ConfirmProgram {
    pub path: String,
    pub args: Vec<String>,
    /// The whole environment of the program.
    pub env: Vec<(String, String)>,
}

impl Confirmer for ConfirmProgram {
    fn confirm(&self, ctx: &Ctx, plan: &Plan) -> Result<Answer> {
        match program::run(ctx, &self.path, &self.args, Some(self.env.clone()), plan.to_json().encode().as_bytes()) {
            Ok(_) => Ok(Answer::yes()),
            Err(Failure::Status(status, out)) if status.code() == Some(1) => Ok(Answer::no(String::from_utf8_lossy(&out).trim().split('\n').next().unwrap_or(""))),
            Err(e) => Err(Error::Other(format!("the confirmation program: {e}"))),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testing::plan;
    use std::sync::{Arc, Mutex};
    use std::time::{Duration, Instant};

    fn sh(script: &str) -> ConfirmProgram {
        ConfirmProgram { path: "/bin/sh".into(), args: vec!["-c".into(), script.into()], env: vec![("PATH".into(), "/usr/bin:/bin".into())] }
    }

    #[test]
    fn a_program_answers() {
        std::env::set_var("CANDOR_TEST_SECRET", "x");
        let (ctx, p) = (Ctx::background(), plan());
        assert_eq!(sh(r#"grep -q '"action":"set"' && test -z "$CANDOR_TEST_SECRET""#).confirm(&ctx, &p).unwrap(), Answer::yes());
        assert_eq!(sh("echo not today; echo x; exit 1").confirm(&ctx, &p).unwrap(), Answer::no("not today"));
        for c in [sh("exit 2"), sh("kill -9 $$"), ConfirmProgram { path: "/no/such/program".into(), args: vec![], env: vec![] }] {
            assert!(c.confirm(&ctx, &p).is_err());
        }
        // The program has no terminal.
        assert_eq!(sh("read x </dev/tty && exit 0; exit 1").confirm(&ctx, &p).unwrap(), Answer::no(""));
    }

    #[test]
    fn a_child_that_stays_does_not_change_the_answer() {
        for (script, want) in [("sleep 8 & exit 0", Answer::yes()), ("echo no time; sleep 8 & exit 1", Answer::no("no time"))] {
            let start = Instant::now();
            assert_eq!(sh(script).confirm(&Ctx::background(), &plan()).unwrap(), want);
            assert!(start.elapsed() < Duration::from_secs(5));
        }
    }

    #[test]
    fn the_end_of_the_time_stops_the_whole_program() {
        let mark = crate::testing::folder().join("mark");
        let start = Instant::now();
        let script = format!("(sleep 1; echo x >'{}'; sleep 8) & wait", mark.display());
        assert!(sh(&script).confirm(&Ctx::background().with_timeout(Duration::from_millis(200)), &plan()).is_err());
        assert!(start.elapsed() < Duration::from_millis(900));
        std::thread::sleep(Duration::from_millis(1500));
        assert!(!mark.exists(), "the child of the program still runs");
    }

    #[derive(Clone, Default)]
    struct Screen(Arc<Mutex<Vec<u8>>>);

    impl Write for Screen {
        fn write(&mut self, b: &[u8]) -> std::io::Result<usize> {
            self.0.lock().unwrap().write(b)
        }
        fn flush(&mut self) -> std::io::Result<()> {
            Ok(())
        }
    }

    #[test]
    fn a_person_types_yes() {
        for (typed, yes) in [("yes\n", true), (" yes \r\n", true), ("y\n", false), ("\n", false), ("no\n", false), ("yes please\n", false)] {
            let screen = Screen::default();
            let shown = screen.clone();
            let c = ConfirmTerminal { open: Some(Box::new(move || Some((Box::new(typed.as_bytes()), Box::new(screen.clone()))))) };
            assert_eq!(c.confirm(&Ctx::background(), &plan()).unwrap().yes, yes, "{typed:?}");
            assert!(String::from_utf8_lossy(&shown.0.lock().unwrap()).contains(r#""a" -> "b""#));
        }
        for open in [|| None, || Some((Box::new(std::io::empty()) as Box<dyn Read + Send>, Box::new(std::io::sink()) as Box<dyn Write + Send>))] {
            assert!(ConfirmTerminal { open: Some(Box::new(open)) }.confirm(&Ctx::background(), &plan()).is_err());
        }
    }

    /// What a person sees who confirms this plan.
    fn screen(p: &Plan) -> String {
        let screen = Screen::default();
        let shown = screen.clone();
        let c = ConfirmTerminal { open: Some(Box::new(move || Some((Box::new(&b"no\n"[..]), Box::new(screen.clone()))))) };
        c.confirm(&Ctx::background(), p).unwrap();
        let raw = shown.0.lock().unwrap().clone();
        String::from_utf8(raw).unwrap()
    }

    #[test]
    fn the_question_says_that_there_is_more() {
        const MORE: &str = "The plan also holds data for the tool, and it is not shown here.";
        let mut p = plan();
        assert!(screen(&p).contains(MORE));
        for empty in ["null", ""] {
            p.payload = empty.into();
            assert!(!screen(&p).contains(MORE));
        }
    }

    #[test]
    fn a_long_plan_does_not_hide_who_and_where() {
        let mut p = plan();
        p.service = "wrong\x1b[2Kservice".into();
        p.changes = vec![crate::Change::new("text", "", "harmless\n".repeat(500))];
        let shown = screen(&p);
        let end: Vec<&str> = shown.lines().rev().take(4).collect();
        assert_eq!(end, ["Apply this plan? Type yes: ", "  target:  x", "  as:      Alice (u1) at https://example.com", "  service: wrong\\x1b[2Kservice, set"]);
        // A value that is long itself does not push the others away.
        p.target = "t".repeat(5000);
        let shown = screen(&p);
        assert!(shown.ends_with(&format!("  target:  {}...\nApply this plan? Type yes: ", "t".repeat(150))));
    }
}
