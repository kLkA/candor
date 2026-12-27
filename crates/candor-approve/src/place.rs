use candor::json::{self, only};
use candor::text::quote;
use candor::{files, hash, Approvers, Error, Result};
use std::fs;
use std::io::ErrorKind;
use std::path::{Path, PathBuf};

/// Where the two programs of one person meet. No flag and no variable changes it, because the caller of `candor-confirm` must not choose who
/// answers.
#[derive(Clone, Debug)]
pub struct Place {
    /// The settings with the public keys.
    pub settings: PathBuf,
    /// The folder with the plans that wait for an answer.
    pub waiting: PathBuf,
}

impl Place {
    /// The one of this user. The file in /etc wins over the one of the user.
    pub fn of_user() -> Result<Place> {
        let home = files::home()?;
        let shared = Path::new("/etc/candor/settings.json");
        let settings = match fs::symlink_metadata(shared) {
            Err(e) if e.kind() == ErrorKind::NotFound => home.join(".config/candor/settings.json"),
            _ => shared.into(),
        };
        Ok(Place { settings, waiting: home.join(".local/state/candor/waiting") })
    }

    /// One in a folder, for a test.
    pub fn in_folder(folder: &Path) -> Place {
        Place { settings: folder.join("settings.json"), waiting: folder.join("waiting") }
    }

    /// The people whose signature counts. There is always one.
    pub fn approvers(&self) -> Result<Approvers> {
        let shown = self.settings.display();
        if fs::symlink_metadata(&self.settings).is_err_and(|e| e.kind() == ErrorKind::NotFound) {
            return Err(Error::Other(format!("nobody can approve a plan here, because there is no file {shown} with a public key under approvers")));
        }
        files::trusted(&self.settings).map_err(|e| Error::Other(format!("the settings {shown} are not used: {e}")))?;
        let read = || -> Result<_> {
            let v = json::parse_bytes(&files::read(&self.settings)?)?;
            only(&v, &["approvers"])?;
            Ok(v.read_texts("approvers")?)
        };
        let mut out = Approvers::new();
        for (name, text) in read().map_err(|e| Error::Other(format!("the settings {shown} are not valid: {e}")))? {
            let Some(key) = hash::from_base64(text.trim()).filter(|k| k.len() == 32) else {
                return Err(Error::Other(format!("the key of {} in {shown} is not an Ed25519 public key in base64", quote(&name))));
            };
            out.insert(name, key);
        }
        if out.is_empty() {
            return Err(Error::Other(format!("nobody can approve a plan here, because {shown} holds no public key under approvers")));
        }
        Ok(out)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use candor::testing::folder;

    #[test]
    fn who_can_approve() {
        let place = Place::in_folder(&folder());
        assert!(place.approvers().unwrap_err().to_string().contains("there is no file"));
        let key = hash::to_base64(&[1; 32]);
        for (text, cause) in [
            ("{}".to_string(), "holds no public key"),
            (r#"{"approver": {}}"#.into(), "are not valid"),
            ("{} {}".into(), "are not valid"),
            (r#"{"approvers": {"ana": "x"}}"#.into(), "the key of \"ana\""),
            (format!(r#"{{"approvers": {{"ana": "{key}", "ben": "AAAA"}}}}"#), "the key of \"ben\""),
        ] {
            files::replace(&place.settings, text.as_bytes()).unwrap();
            assert!(place.approvers().unwrap_err().to_string().contains(cause), "{text}");
        }
        files::replace(&place.settings, format!(r#"{{"approvers": {{"ana": "{key}"}}}}"#).as_bytes()).unwrap();
        assert_eq!(place.approvers().unwrap(), Approvers::from([("ana".into(), vec![1; 32])]));
        let user = Place::of_user().unwrap();
        assert!(user.waiting.starts_with(files::home().unwrap()) && user.settings.ends_with("candor/settings.json"));
    }
}
