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
        ("completion --help", 0, "usage: candor-approve completion <shell>\n"),
        ("completion", 2, "the form"),
        ("completion tcsh", 2, "there is no completion for \"tcsh\"; use one of: bash, zsh, fish; see candor-approve completion --help"),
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

const BASH: &str = r#"source "$1"; shift
COMP_WORDS=("$@"); COMP_CWORD=$(($# - 1))
_candor_approve
[[ ${#COMPREPLY[@]} -eq 0 ]] || printf '%s\n' "${COMPREPLY[@]}""#;

/// The functions of the completion system print their words here, so no terminal is needed.
const ZSH: &str = r#"compdef() { function=$1 }
_describe() { [[ $1 == -o ]] && shift; local item; for item in "${(@P)2}"; do item=${item%%:*}; [[ $item == ${words[CURRENT]}* ]] && print -r -- $item; done }
_files() { local file; for file in ${words[CURRENT]}*(N); do print -r -- $file; done }
_message() { }
source "$1"; shift
words=("$@"); CURRENT=$#
$function; true"#;

const FISH: &str = r"source $argv[1]; complete -C (string join ' ' -- $argv[2..-1]) | string split -f1 \t; true";

/// Asks the real shells. One that is not installed is skipped, and with REQUIRE_SHELLS=1, as in CI, it is a failure.
#[test]
fn completion_in_each_shell() {
    let dir = folder();
    std::fs::write(dir.join("plan one.json"), "").unwrap();
    for (shell, options) in [("bash", &["--noprofile", "--norc", "-c", BASH, "bash"][..]), ("zsh", &["-f", "-c", ZSH, "zsh"]), ("fish", &["--no-config", "-c", FISH])] {
        let script = dir.join("script");
        std::fs::write(&script, go(&no, "", &["completion", shell]).1).unwrap();
        for (line, want) in [
            ("", "completion help new sign version wait"),
            ("--v", "--version"),
            ("si", "sign"),
            ("help wa", "wait"),
            ("sign --", "--as --for --help --json --key"),
            ("sign plan.json --key a.key --f", "--for"),
            ("sign pl", "plan one.json"),
            ("sign --key pl", "plan one.json"),
            ("sign --as ", ""),
            ("wait --as sign --k", "--key"),
            ("wait ", ""),
            ("version --j", "--json"),
            ("completion ", "bash fish zsh"),
        ] {
            let words = ["candor-approve"].into_iter().chain(line.split(' '));
            let done = std::process::Command::new(shell).args(options).arg(&script).args(words).current_dir(&dir).output();
            let done = match done {
                Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
                    assert!(std::env::var_os("REQUIRE_SHELLS").is_none_or(|v| v.is_empty()), "{shell} is missing");
                    break;
                }
                done => done.unwrap(),
            };
            let (out, err) = (String::from_utf8(done.stdout).unwrap(), String::from_utf8_lossy(&done.stderr));
            let mut got: Vec<&str> = out.lines().collect();
            got.sort_unstable();
            assert!(got.join(" ") == want && err.is_empty(), "{shell} {line:?}: {got:?} {err}");
        }
    }
}

#[test]
fn the_version_of_candor_confirm() {
    let confirm = |line: &str| {
        let (mut out, args) = (vec![], line.split(' ').map(String::from).collect::<Vec<_>>());
        let env = crate::confirm::Env { ctx: Ctx::background(), input: Box::new(std::io::empty()), out: Box::new(&mut out), place: Err(Error::other("no place")), now: None };
        let exit = crate::confirm::run(&args, env);
        (exit, String::from_utf8(out).unwrap())
    };
    for (line, exit, want) in [
        ("version", 0, "candor-confirm v"),
        ("--version", 0, "candor-confirm v"),
        ("version --json", 0, "\"version\": \"v"),
        ("version --help", 0, "Exit status: 0 yes"),
        ("help version", 0, "Exit status: 0 yes"),
        ("version now", 2, "takes no arguments"),
    ] {
        let (code, out) = confirm(line);
        assert!(code == exit && out.contains(want), "{line}: {code} {out}");
    }
}
