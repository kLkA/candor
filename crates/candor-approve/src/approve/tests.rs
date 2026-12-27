use super::*;
use candor::testing::{draft, folder, plan};
use candor::{Answer, Approvers, ConfirmApproval};
use std::sync::{Arc, Mutex};

fn yes(_: &Ctx, _: &Plan) -> Result<Answer> {
    Ok(Answer::yes())
}

fn no(_: &Ctx, _: &Plan) -> Result<Answer> {
    Ok(Answer::no("wrong text"))
}

/// The exit status, the output and the error output.
fn go(ask: &dyn Confirmer, input: &str, args: &[&str]) -> (i32, String, String) {
    let (mut out, mut err) = (vec![], vec![]);
    let args: Vec<String> = args.iter().map(|a| a.to_string()).collect();
    let env = Env { ctx: Ctx::background(), input: Box::new(input.as_bytes()), out: Box::new(&mut out), err: Box::new(&mut err), ask, place: Err(Error::other("no place")) };
    let exit = run(&args, env);
    let (out, err) = (String::from_utf8(out).unwrap(), String::from_utf8(err).unwrap());
    assert!((exit == 0) == err.is_empty() && (exit == 0) != out.is_empty(), "{args:?}: {exit} {out:?} {err:?}");
    (exit, out, err)
}

fn fresh() -> Plan {
    draft().seal(&PlanOptions::default(), &Value::Null).unwrap()
}

#[test]
fn a_signature() {
    use std::os::unix::fs::PermissionsExt;
    let file = folder().join("a.key").display().to_string();
    let (_, public, _) = go(&yes, "", &["new", &file]);
    assert_eq!(std::fs::metadata(&file).unwrap().permissions().mode() & 0o777, 0o600);
    assert_eq!(go(&yes, "", &["new", &file]).0, 1, "a key was written over");
    let p = fresh();
    let text = p.to_json().encode();
    let (_, out, _) = go(&yes, &text, &["sign", "-", "--key", &file, "--as", "ana", "--for", "10m"]);
    let approval = Approval::from_json(out.as_bytes()).unwrap();
    assert_eq!(approval.expires.since(approval.at), 10 * MINUTE);
    let approvers = Approvers::from([("ana".into(), hash::from_base64(public.trim()).unwrap())]);
    assert!(ConfirmApproval { approval, approvers, now: None }.confirm(&Ctx::background(), &p).unwrap().yes);

    let old = plan().to_json().encode().replace("2030", "2020");
    let (none, settings, open) = (file.clone() + "x", file.clone() + "s", file.clone() + "o");
    files::replace(Path::new(&settings), b"{}").unwrap();
    std::fs::copy(&file, &open).unwrap();
    std::fs::set_permissions(&open, std::fs::Permissions::from_mode(0o644)).unwrap();
    let who = ["--key", file.as_str(), "--as", "ana"];
    let cases: [(&dyn Confirmer, &str, &[&str], &str); 9] = [
        (&no, &text, &who, "not approved: wrong text"),
        (&yes, &text.replace("\"set\"", "\"other\""), &who, "does not match its hash"),
        (&yes, &old, &who, "does not match its hash"),
        (&yes, "x", &who, "this is not a plan in JSON"),
        (&yes, &text, &["--key", &none, "--as", "ana"], "no such file"),
        (&yes, &text, &["--key", &settings, "--as", "ana"], "holds no private key in the PEM form"),
        (&yes, &text, &["--key", &open, "--as", "ana"], "can be opened by others"),
        (&yes, &text, &["--key", "/dev/null", "--as", "ana"], "is not a regular file"),
        (&yes, &text, &["--key", &file, "--as", "ana maria"], "the name in the approval"),
    ];
    for (ask, input, args, cause) in cases {
        let (exit, _, err) = go(ask, input, &[&["sign", "-"], args].concat());
        assert!(exit == 1 && err.contains(cause), "{cause}: {err}");
    }
}

#[test]
fn command_lines() {
    for (args, exit, want) in [
        ("", 0, "candor-approve new"),
        ("--help", 0, "candor-approve sign"),
        ("help help", 0, "candor-approve wait"),
        ("new --help", 0, "usage: candor-approve new <key file>\n"),
        ("new a.key -h", 0, "--json  print the public key as JSON\n"),
        ("help sign", 0, "--for duration  how long"),
        ("wait --help", 0, "example:\n  candor-approve wait --key ana.key --as ana\n"),
        ("version --help", 0, "usage: candor-approve version\n"),
        ("version", 0, "candor-approve v"),
        ("--version", 0, "candor-approve v"),
        ("version --json", 0, "\"rust\": \""),
        ("help nothing", 2, "there is no command nothing; see candor-approve --help"),
        ("--nothing", 2, "there is no command --nothing"),
        ("new", 2, "the form of the command is: candor-approve new <key file>; see candor-approve new --help"),
        ("new a b", 2, "the form"),
        ("new a --fast", 2, "not defined: -fast"),
        ("sign plan.json", 2, "--key and --as are needed"),
        ("sign plan.json --key a", 2, "--key and --as are needed"),
        ("wait --as ana", 2, "--key and --as are needed"),
        ("wait now", 2, "the form"),
        ("version now", 2, "the form"),
    ] {
        let words: Vec<&str> = args.split_whitespace().collect();
        let (code, out, err) = go(&no, "", &words);
        assert!(code == exit && (out + &err).contains(want), "{args}");
    }
    let (exit, _, err) = go(&no, "", &["new", "a\nb"]);
    assert!(exit == 2 && err.contains("line break"));
    assert!(!Path::new("a.key").exists(), "the help was a file name");
}

/// An output that the test reads while the program runs.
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

impl Screen {
    fn text(&self) -> String {
        String::from_utf8(self.0.lock().unwrap().clone()).unwrap()
    }
}

/// Both programs, one plan after the other.
#[test]
fn a_person_answers_another_program() {
    let dir = folder();
    let (place, file) = (Place::in_folder(&dir), dir.join("ana.key").display().to_string());
    let public = go(&yes, "", &["new", &file]).1;
    files::replace(&place.settings, format!(r#"{{"approvers": {{"ana": "{}"}}}}"#, public.trim()).as_bytes()).unwrap();
    let person = |ctx: &Ctx, screen: &Screen, ask: &dyn Confirmer, name: &str| {
        let (screen, args) = (screen.clone(), ["wait", "--key", &file, "--as", name].map(String::from));
        let env = Env { ctx: ctx.clone(), input: Box::new(std::io::empty()), out: Box::new(screen.clone()), err: Box::new(screen), ask, place: Ok(place.clone()) };
        run(&args, env)
    };
    let confirm = |input: &str| {
        let mut out = vec![];
        let env = crate::confirm::Env { ctx: Ctx::background(), input: Box::new(input.as_bytes()), out: Box::new(&mut out), place: Ok(place.clone()), now: None };
        let exit = crate::confirm::run(&[], env);
        (exit, String::from_utf8(out).unwrap())
    };
    let text = |target: &str| {
        let mut d = draft();
        d.target = target.into();
        d.seal(&PlanOptions::default(), &Value::Null).unwrap().to_json().encode()
    };
    assert_eq!(confirm(&text("good")).0, 1, "a yes without a person");

    let (ctx, screen) = (Ctx::background().with_cancel(), Screen::default());
    let ask = |_: &Ctx, p: &Plan| Ok(if p.target == "good" { Answer::yes() } else { Answer::no("a bad target") });
    std::thread::scope(|s| {
        let wait = s.spawn(|| person(&ctx, &screen, &ask, "ana"));
        while !screen.text().contains("waiting") {
            std::thread::sleep(TICK / 10);
        }
        assert_eq!(confirm(&text("good")), (0, String::new()));
        assert_eq!(confirm(&text("bad")), (1, "a bad target\n".into()));
        assert_eq!(confirm(&text("good").replace("good", "bad")).0, 1);
        assert_eq!(confirm("x").0, 1);
        ctx.cancel();
        assert_eq!(wait.join().unwrap(), 130);
    });
    assert_eq!(screen.text().matches("answered: ").count(), 2, "{}", screen.text());

    // The name has another key in the settings, or none.
    let screen = Screen::default();
    assert_eq!(person(&Ctx::background(), &screen, &yes, "ben"), 1);
    assert!(screen.text().contains("does not hold the public key"));

    // A person without a terminal.
    let (screen, broken) = (Screen::default(), |_: &Ctx, _: &Plan| Err(Error::other("there is no terminal")));
    std::thread::scope(|s| {
        let wait = s.spawn(|| person(&Ctx::background(), &screen, &broken, "ana"));
        while !screen.text().contains("waiting") {
            std::thread::sleep(TICK / 10);
        }
        assert_eq!(confirm(&text("good")), (1, "there is no terminal\n".into()));
        assert_eq!(wait.join().unwrap(), 1);
    });
}
