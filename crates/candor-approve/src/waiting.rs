//! The folder in which `candor-confirm` puts a plan and `candor-approve wait` puts the answer.
//!
//! Each side holds a lock on a file while it runs, and the system frees the lock when the process ends in any way. So a plan whose asker was
//! stopped is not shown to the person, and nobody waits for a person who is not there.

use candor::json::{self, map};
use candor::{files, line, short, Answer, Approval, Approvers, Clock, ConfirmApproval, Confirmer, Ctx, Error, Plan, Result, Time};
use std::fs::{self, File, OpenOptions};
use std::io::Write;
use std::os::fd::AsRawFd;
use std::os::unix::fs::{MetadataExt, OpenOptionsExt};
use std::path::{Path, PathBuf};
use std::time::Duration;

const PLAN: &str = ".plan.json";
const ANSWER: &str = ".answer.json";
const PERSON: &str = "person.lock";

/// How often a side looks for the other one.
pub const TICK: Duration = Duration::from_millis(100);

/// How often a side tries to get a lock that the other one holds for a moment.
const TRIES: usize = 20;

/// Takes the lock of a file, and says false when another process has it.
fn lock(f: &File) -> bool {
    // SAFETY: the descriptor belongs to the file, which is open.
    unsafe { libc::flock(f.as_raw_fd(), libc::LOCK_EX | libc::LOCK_NB) == 0 }
}

fn open(path: &Path) -> Result<File> {
    let open = OpenOptions::new().read(true).write(true).create(true).truncate(false).mode(0o600).custom_flags(libc::O_NOFOLLOW).open(path);
    open.map_err(|e| files::fault("open", path, &e))
}

/// Opens and locks a file, or gives None when another process keeps it.
fn hold(path: &Path) -> Result<Option<File>> {
    for _ in 0..TRIES {
        let f = open(path)?;
        // The other side can have removed the file between the two steps.
        if lock(&f) && fs::metadata(path).is_ok_and(|m| f.metadata().is_ok_and(|own| own.ino() == m.ino())) {
            return Ok(Some(f));
        }
        std::thread::sleep(TICK / 4);
    }
    Ok(None)
}

/// Makes the folder, and refuses one that others can change.
fn folder(path: &Path) -> Result<()> {
    files::make_folder(path)?;
    files::private_folder(path).map_err(|e| Error::Other(format!("the folder of the waiting plans is not used: {e}")))
}

/// The side of the person. It lives as long as somebody answers here.
pub struct Desk {
    dir: PathBuf,
    _here: File,
}

/// A plan that waits.
pub struct Question {
    pub plan: Plan,
    file: PathBuf,
    answer: PathBuf,
}

impl Desk {
    pub fn open(dir: &Path) -> Result<Desk> {
        folder(dir)?;
        let here = hold(&dir.join(PERSON))?.ok_or_else(|| Error::other("another candor-approve wait already runs for this user"))?;
        Ok(Desk { dir: dir.into(), _here: here })
    }

    /// The plans that wait now and have no answer yet, the oldest first.
    pub fn questions(&self, now: Time) -> Result<Vec<Question>> {
        let mut out = vec![];
        for entry in fs::read_dir(&self.dir).map_err(|e| files::fault("open", &self.dir, &e))?.flatten() {
            let name = entry.file_name().to_string_lossy().into_owned();
            let Some(hash) = name.strip_suffix(PLAN) else { continue };
            let q = (entry.path(), self.dir.join(format!("{hash}{ANSWER}")));
            if !asks(&q.0) {
                let _ = fs::remove_file(&q.0);
                continue;
            }
            // The other side can still write the file, so a wrong one is left for the next look.
            let plan = files::read_private(&q.0).ok().and_then(|raw| Plan::from_json(std::str::from_utf8(&raw).ok()?).ok());
            if let Some(plan) = plan.filter(|p| p.hash == hash && p.verify(now).is_ok() && !q.1.exists()) {
                out.push(Question { plan, file: q.0, answer: q.1 });
            }
        }
        out.sort_by_key(|q| q.plan.created);
        Ok(out)
    }
}

/// Says if the process that wrote the question still lives.
fn asks(file: &Path) -> bool {
    match File::open(file) {
        Ok(f) => !lock(&f),
        Err(_) => false,
    }
}

impl Question {
    fn put(&self, text: &str) -> Result<bool> {
        if asks(&self.file) {
            files::replace(&self.answer, text.as_bytes())?;
            return Ok(true);
        }
        Ok(false)
    }

    /// Sends the signed yes, and says false when nobody waits for it any more.
    pub fn yes(&self, a: &Approval) -> Result<bool> {
        self.put(&a.to_json().encode())
    }

    pub fn no(&self, reason: &str) -> Result<bool> {
        self.put(&map([("no", reason.into())]).encode())
    }
}

/// The side of the program that asks. The end of it takes the question away.
struct Asked {
    file: PathBuf,
    answer: PathBuf,
    _lock: File,
}

impl Drop for Asked {
    fn drop(&mut self) {
        let _ = fs::remove_file(&self.file);
        let _ = fs::remove_file(&self.answer);
    }
}

fn somebody_is_there(dir: &Path) -> Result<bool> {
    Ok(!lock(&open(&dir.join(PERSON))?))
}

/// Shows a plan to the person who runs `candor-approve wait`, and checks the signature of the answer.
pub fn ask(ctx: &Ctx, dir: &Path, plan: &Plan, approvers: Approvers, now: Option<Clock>) -> Result<Answer> {
    let time = || now.as_ref().map_or_else(Time::now, |now| now());
    plan.verify(time())?;
    folder(dir)?;
    if !somebody_is_there(dir)? {
        return Err(Error::other("nobody waits for plans; run candor-approve wait in another terminal, then apply the plan again"));
    }
    let (file, answer) = (dir.join(format!("{}{PLAN}", plan.hash)), dir.join(format!("{}{ANSWER}", plan.hash)));
    let mut f = hold(&file)?.ok_or_else(|| Error::Other(format!("the plan {} already waits for an answer", short(&plan.hash))))?;
    let asked = Asked { file, answer, _lock: f.try_clone().map_err(|e| Error::other(files::words(&e)))? };
    // An answer from before does not count, because its person did not see this question.
    if fs::symlink_metadata(&asked.answer).is_ok() {
        fs::remove_file(&asked.answer).map_err(|e| files::fault("remove", &asked.answer, &e))?;
    }
    f.set_len(0).and_then(|()| f.write_all(plan.to_json().encode().as_bytes())).map_err(|e| files::fault("write", &asked.file, &e))?;
    let mut looks = 0;
    loop {
        if fs::symlink_metadata(&asked.answer).is_ok() {
            let raw = files::read_private(&asked.answer)?;
            return check(ctx, &raw, plan, approvers, now.clone());
        }
        ctx.check().map_err(|e| Error::other(e.to_string()))?;
        plan.verify(time())?;
        looks += 1;
        if looks % 10 == 0 && !somebody_is_there(dir)? && !asked.answer.exists() {
            return Err(Error::other("the person stopped candor-approve wait before an answer"));
        }
        std::thread::sleep(TICK);
    }
}

fn check(ctx: &Ctx, raw: &[u8], plan: &Plan, approvers: Approvers, now: Option<Clock>) -> Result<Answer> {
    if let Ok(v) = json::parse_bytes(raw) {
        if json::only(&v, &["no"]).is_ok() && !v.get("no").is_null() {
            return Ok(Answer::no(line(&v.read_str("no")?)));
        }
    }
    let approval = Approval::from_json(raw).map_err(|e| Error::Other(format!("the answer cannot be read: {e}")))?;
    ConfirmApproval { approval, approvers, now }.confirm(ctx, plan)
}

#[cfg(test)]
mod tests {
    use super::*;
    use candor::json::Value;
    use candor::testing::{clock, draft, folder as new_folder, NOON};
    use candor::text::HOUR;
    use candor::{PlanOptions, PrivateKey};

    /// Always the same plan.
    fn plan() -> Plan {
        draft().seal(&PlanOptions { now: clock(NOON), nonce: Some(std::sync::Arc::new(|| "x".into())), life: 0 }, &Value::Null).unwrap()
    }

    fn key(seed: u8) -> PrivateKey {
        PrivateKey::from_seed([seed; 32])
    }

    fn approvers() -> Approvers {
        [("ana".to_string(), key(1).public())].into()
    }

    /// Asks in a thread, and gives the question to the person.
    fn meet(person: impl FnOnce(&Desk, Question)) -> Result<Answer> {
        let dir = new_folder().join("waiting");
        let desk = Desk::open(&dir).unwrap();
        let at = dir.clone();
        let asker = std::thread::spawn(move || ask(&Ctx::background(), &at, &plan(), approvers(), clock(NOON)));
        let q = loop {
            if let Some(q) = desk.questions(NOON).unwrap().pop() {
                break q;
            }
            std::thread::sleep(TICK / 10);
        };
        assert_eq!(q.plan, plan());
        person(&desk, q);
        let out = asker.join().unwrap();
        assert_eq!(fs::read_dir(&dir).unwrap().count(), 1, "only the lock of the person stays");
        out
    }

    fn sign(seed: u8, by: &str) -> Approval {
        Approval::sign(&PlanOptions { now: clock(NOON), ..PlanOptions::default() }, &plan(), by, &key(seed)).unwrap()
    }

    #[test]
    fn a_person_answers() {
        assert_eq!(meet(|_, q| assert!(q.yes(&sign(1, "ana")).unwrap())).unwrap(), Answer::yes());
        assert_eq!(meet(|_, q| assert!(q.no("wrong\ntext").unwrap())).unwrap(), Answer::no("wrong\\ntext"));
        for (a, cause) in [(sign(2, "ana"), "signature"), (sign(1, "ben"), "no public key")] {
            let e = meet(|_, q| assert!(q.yes(&a).unwrap())).unwrap_err();
            assert!(e.to_string().contains(cause), "{e}");
        }
        for raw in ["{}", "yes", r#"{"yes":true}"#, r#"{"no":"x","more":1}"#] {
            let e = meet(|_, q| assert!(q.put(raw).unwrap())).unwrap_err();
            assert!(e.to_string().contains("the answer cannot be read"), "{raw}: {e}");
        }
    }

    #[test]
    fn an_answered_question_is_not_shown_again() {
        let out = meet(|desk, q| {
            q.no("x").unwrap();
            assert!(desk.questions(NOON).unwrap().is_empty());
        });
        assert!(!out.unwrap().yes);
    }

    #[test]
    fn nobody_is_there() {
        let dir = new_folder().join("waiting");
        let go = |at| ask(&Ctx::background(), &dir, &plan(), approvers(), clock(at)).unwrap_err().to_string();
        assert!(go(NOON).contains("nobody waits for plans"));
        assert!(go(NOON.add(2 * HOUR)).contains("too old"));
        let desk = Desk::open(&dir).unwrap();
        assert!(Desk::open(&dir).is_err());
        std::thread::scope(|s| {
            let asker = s.spawn(|| go(NOON));
            while desk.questions(NOON).unwrap().is_empty() {
                std::thread::sleep(TICK / 10);
            }
            // The same plan cannot wait twice.
            assert!(go(NOON).contains("already waits"));
            drop(desk);
            assert!(asker.join().unwrap().contains("the person stopped"));
        });
    }

    #[test]
    fn a_question_without_its_asker() {
        let dir = new_folder().join("waiting");
        let desk = Desk::open(&dir).unwrap();
        let file = dir.join(format!("{}{PLAN}", plan().hash));
        fs::write(&file, plan().to_json().encode()).unwrap();
        let q = Question { plan: plan(), file: file.clone(), answer: dir.join("x") };
        assert!(!q.yes(&sign(1, "ana")).unwrap() && !dir.join("x").exists());
        assert!(desk.questions(NOON).unwrap().is_empty() && !file.exists());
        // An asker that is stopped by the end of its time.
        let ctx = Ctx::background().with_timeout(Duration::from_millis(250));
        assert!(ask(&ctx, &dir, &plan(), approvers(), clock(NOON)).is_err());
        assert!(!file.exists());
    }

    #[test]
    fn a_folder_of_others() {
        use std::os::unix::fs::PermissionsExt;
        let dir = new_folder();
        fs::set_permissions(&dir, fs::Permissions::from_mode(0o777)).unwrap();
        assert!(Desk::open(&dir).err().unwrap().to_string().contains("others can open"));
    }

    #[test]
    fn an_old_answer_does_not_count() {
        let dir = new_folder().join("waiting");
        let _desk = Desk::open(&dir).unwrap();
        files::replace(&dir.join(format!("{}{ANSWER}", plan().hash)), sign(1, "ana").to_json().encode().as_bytes()).unwrap();
        let ctx = Ctx::background().with_timeout(Duration::from_millis(250));
        assert!(ask(&ctx, &dir, &plan(), approvers(), clock(NOON)).is_err());
    }
}
