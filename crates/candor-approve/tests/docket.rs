//! candor together with docket and the invented tracker inside docket.
//!
//! CANDOR_TEST_DOCKET names the test program of docket, because only that one takes a folder for its settings, and the settings of this user stay
//! as they are. `cargo test -p docket --no-run` in a checkout of docket prints its path. Without the variable nothing is tested here, and
//! tests/with-docket.sh runs the released programs on a computer for tests.

use candor::testing::folder;
use candor::{files, Answer, Approval, Ctx, Plan, Result};
use candor_approve::{approve, Place};
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::Mutex;
use std::time::Duration;

struct Docket {
    program: String,
    home: PathBuf,
}

impl Docket {
    /// The exit status, and the output with the errors.
    fn run(&self, args: &[&str]) -> (i32, String) {
        let args: String = ["--demo", "--state-dir", self.home.join("state").to_str().unwrap()].iter().chain(args).map(|a| format!("{a}\x1f")).collect();
        let out = Command::new(&self.program)
            .args(["--exact", "tests::tour::as_program", "--nocapture", "--test-threads=1"])
            .env_clear()
            .envs([("HOME", self.home.to_str().unwrap()), ("PATH", "/usr/bin:/bin"), ("DOCKET_TEST_TOKEN", "x"), ("DOCKET_TEST_ARGS", &args)])
            .env("DOCKET_TEST_SETTINGS", self.home.join("docket"))
            .current_dir(&self.home)
            .output()
            .unwrap();
        // The first three lines are from the test program.
        let text = String::from_utf8(out.stdout).unwrap().splitn(4, '\n').nth(3).unwrap_or_default().to_string();
        (out.status.code().unwrap(), text + &String::from_utf8(out.stderr).unwrap())
    }

    fn plan(&self, text: &str) -> Plan {
        let (exit, out) = self.run(&["plan", "comment", "DEMO-1", "--text", text, "--json"]);
        assert_eq!(exit, 0, "{out}");
        Plan::from_json(&out).unwrap()
    }
}

type Person<'a> = &'a (dyn Fn(&Ctx, &Plan) -> Result<Answer> + Send + Sync);

fn candor(args: &[&str], place: &Place, ctx: &Ctx, person: Person) -> (i32, String) {
    let (args, mut out, mut err) = (args.iter().map(|a| a.to_string()).collect::<Vec<_>>(), vec![], vec![]);
    let ask = |ctx: &Ctx, p: &Plan| person(ctx, p);
    let env = approve::Env { ctx: ctx.clone(), input: Box::new(std::io::empty()), out: Box::new(&mut out), err: Box::new(&mut err), ask: &ask, place: Ok(place.clone()) };
    let exit = approve::run(&args, env);
    (exit, String::from_utf8([out, err].concat()).unwrap())
}

fn write(path: &Path, text: &str) {
    files::replace(path, text.as_bytes()).unwrap();
}

#[test]
fn docket_asks_candor() {
    use std::os::unix::fs::PermissionsExt;
    let Ok(program) = std::env::var("CANDOR_TEST_DOCKET") else { return };
    let home = files::real(&folder()).unwrap();
    let docket = Docket { program, home: home.clone() };
    let (place, ctx, key) = (Place::in_folder(&home.join("candor")), Ctx::background().with_cancel(), home.join("ana.pem").display().to_string());
    let seen = Mutex::new(vec![]);
    let person = |_: &Ctx, p: &Plan| {
        seen.lock().unwrap().push(p.text());
        Ok(if p.changes[0].to.contains("good") { Answer::yes() } else { Answer::no("not this text") })
    };

    let (_, public) = candor(&["new", &key], &place, &ctx, &person);
    let approvers = format!(r#""approvers": {{"ana": "{}"}}"#, public.trim());
    write(&place.settings, &format!("{{{approvers}}}"));
    let confirm = home.join("candor-confirm");
    // The example lies beside the folder of this test program.
    let example = std::env::current_exe().unwrap().ancestors().nth(2).unwrap().join("examples/confirm_in");
    write(&confirm, &format!("#!/bin/sh\nexec '{}' '{}'\n", example.display(), home.join("candor").display()));
    std::fs::set_permissions(&confirm, std::fs::Permissions::from_mode(0o700)).unwrap();
    write(&home.join("docket/settings.json"), &format!(r#"{{"program": "{}", {approvers}}}"#, confirm.display()));

    let (good, bad) = (docket.plan("a good text"), docket.plan("another text"));
    let (exit, out) = docket.run(&["apply", &good.hash]);
    assert!(exit == 22 && out.contains("nobody waits for plans"), "{exit} {out}");
    std::thread::scope(|s| {
        let wait = s.spawn(|| candor(&["wait", "--key", &key, "--as", "ana"], &place, &ctx, &person));
        while docket.run(&["apply", &bad.hash]).1.contains("nobody waits") {
            std::thread::sleep(Duration::from_millis(50));
        }
        let (exit, out) = docket.run(&["apply", &bad.hash]);
        assert!(exit == 22 && out.contains("not this text"), "{exit} {out}");
        // The plan is the same one that nobody answered before.
        let (exit, out) = docket.run(&["apply", &good.hash]);
        assert!(exit == 0 && out.contains("done: add_comment"), "{exit} {out}");
        let (exit, out) = docket.run(&["apply", &good.hash]);
        assert!(exit == 24 && out.contains("already_applied"), "{exit} {out}");
        ctx.cancel();
        assert_eq!(wait.join().unwrap().0, 130);
    });
    assert!(seen.lock().unwrap().last().unwrap().contains("a good text"));

    // An approval that the person signed by hand.
    let (plan, other) = (docket.plan("a good text"), docket.plan("a good text too"));
    let (file, approval) = (home.join("plan.json"), home.join("approval.json").display().to_string());
    write(&file, &plan.to_json().encode());
    let (exit, out) = candor(&["sign", file.to_str().unwrap(), "--key", &key, "--as", "ana", "--for", "10m"], &place, &Ctx::background(), &person);
    assert!(exit == 0 && Approval::from_json(out.as_bytes()).unwrap().plan == plan.hash, "{out}");
    write(approval.as_ref(), &out);
    let (exit, out) = docket.run(&["apply", &other.hash, "--approval", &approval]);
    assert!(exit == 22 && out.contains("the approval is for the plan"), "{exit} {out}");
    assert_eq!(docket.run(&["apply", &plan.hash, "--approval", &approval]).0, 0);
    assert_eq!(docket.run(&["apply", &plan.hash, "--approval", &approval]).0, 24);
}
