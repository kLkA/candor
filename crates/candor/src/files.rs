//! Files and paths. A file of a program is for its owner alone, and it appears with its whole content.

use crate::refusal::{Error, Result};
use std::ffi::CStr;
use std::fs::{self, DirBuilder, File, OpenOptions};
use std::io::{self, ErrorKind, Read, Write};
use std::os::unix::fs::{DirBuilderExt, MetadataExt, OpenOptionsExt};
use std::path::{Component, Path, PathBuf};

/// The words of the system for an error, without a number.
pub fn words(e: &io::Error) -> String {
    let Some(n) = e.raw_os_error() else { return e.to_string() };
    // SAFETY: strerror gives a text that ends with a zero, and it is copied at once.
    let text = unsafe { CStr::from_ptr(libc::strerror(n)) }.to_string_lossy().into_owned();
    let mut chars = text.chars();
    chars.next().map_or(String::new(), |c| c.to_ascii_lowercase().to_string() + chars.as_str())
}

/// An error with what was tried and with the path.
pub fn fault(what: &str, path: impl AsRef<Path>, e: &io::Error) -> Error {
    Error::Other(format!("{what} {}: {}", path.as_ref().display(), words(e)))
}

/// Reads a file.
pub fn read(path: impl AsRef<Path>) -> Result<Vec<u8>> {
    let path = path.as_ref();
    let is_folder = fs::metadata(path).is_ok_and(|m| m.is_dir());
    fs::read(path).map_err(|e| fault(if is_folder { "read" } else { "open" }, path, &e))
}

/// Reads a file, or gives None when there is none.
pub fn read_if_there(path: impl AsRef<Path>) -> Result<Option<Vec<u8>>> {
    match fs::read(path.as_ref()) {
        Ok(raw) => Ok(Some(raw)),
        Err(e) if e.kind() == ErrorKind::NotFound => Ok(None),
        Err(_) => read(path).map(Some),
    }
}

/// Makes a folder and the ones above it. Only the owner can open the new ones.
pub fn make_folder(path: &Path) -> Result<()> {
    DirBuilder::new().recursive(true).mode(0o700).create(path).map_err(|e| fault("mkdir", path, &e))
}

/// Writes a new file with a name by chance into a folder. Only the owner can read it.
pub fn write_temp(folder: &Path, start: &str, text: &[u8], sync: bool) -> Result<PathBuf> {
    make_folder(folder)?;
    let path = folder.join(format!("{start}{}", &crate::hash::random_text()[..12]));
    let mut f = create_new(&path).map_err(|e| fault("open", &path, &e))?;
    let done = f.write_all(text).and_then(|()| if sync { f.sync_all() } else { Ok(()) });
    done.map_err(|e| {
        let _ = fs::remove_file(&path);
        fault("write", &path, &e)
    })?;
    Ok(path)
}

/// Makes a file that must not exist yet, for the owner alone.
pub fn create_new(path: &Path) -> io::Result<File> {
    OpenOptions::new().write(true).create_new(true).mode(0o600).open(path)
}

/// Writes a file in one step, so nobody sees a half of it.
pub fn replace(path: &Path, text: &[u8]) -> Result<()> {
    let folder = path.parent().unwrap_or(Path::new("."));
    let temp = write_temp(folder, ".new-", text, true)?;
    fs::rename(&temp, path).map_err(|e| {
        let _ = fs::remove_file(&temp);
        fault("rename", path, &e)
    })
}

/// The path without `.`, `..` and double slashes. It looks at no file.
pub fn tidy(path: &Path) -> PathBuf {
    let mut out = PathBuf::new();
    for part in path.components() {
        match part {
            Component::CurDir => {}
            Component::ParentDir => match out.components().next_back() {
                Some(Component::Normal(_)) => {
                    out.pop();
                }
                Some(Component::RootDir) => {}
                _ => out.push(".."),
            },
            _ => out.push(part),
        }
    }
    if out.as_os_str().is_empty() {
        out.push(".");
    }
    out
}

/// The folder of this process, with the name that the shell gave it when that is the same folder.
pub fn here() -> Result<PathBuf> {
    let real = std::env::current_dir();
    if let (Some(named), Ok(dot)) = (std::env::var_os("PWD").map(PathBuf::from).filter(|p| p.is_absolute()), fs::metadata(".")) {
        if fs::metadata(&named).is_ok_and(|m| (m.dev(), m.ino()) == (dot.dev(), dot.ino())) {
            return Ok(named);
        }
    }
    real.map_err(|e| Error::Other(format!("getwd: {}", words(&e))))
}

/// The full path of a file.
pub fn full(path: &Path) -> Result<PathBuf> {
    Ok(if path.is_absolute() { tidy(path) } else { tidy(&here()?.join(path)) })
}

/// The path without links. The case of the letters stays as it was given.
pub fn real(path: &Path) -> Result<PathBuf> {
    let mut out = PathBuf::new();
    let mut left: Vec<PathBuf> = path.components().rev().map(|c| PathBuf::from(c.as_os_str())).collect();
    let mut links = 0;
    while let Some(part) = left.pop() {
        match part.components().next() {
            Some(Component::RootDir) => out = PathBuf::from("/"),
            Some(Component::ParentDir) if !out.as_os_str().is_empty() && !out.ends_with("..") => {
                out.pop();
            }
            Some(Component::CurDir) | None => {}
            _ => {
                let next = out.join(&part);
                let info = fs::symlink_metadata(&next).map_err(|e| fault("lstat", &next, &e))?;
                if info.is_symlink() {
                    links += 1;
                    if links > 255 {
                        return Err(Error::other("EvalSymlinks: too many links"));
                    }
                    let to = fs::read_link(&next).map_err(|e| fault("readlink", &next, &e))?;
                    left.extend(to.components().rev().map(|c| PathBuf::from(c.as_os_str())));
                } else if !info.is_dir() && !left.is_empty() {
                    return Err(fault("lstat", &next, &io::Error::from_raw_os_error(libc::ENOTDIR)));
                } else {
                    out = next;
                }
            }
        }
    }
    Ok(tidy(&out))
}

/// The home folder of this user, from the database of the system. The caller of a program sets the variable HOME, so it does not count.
pub fn home() -> Result<PathBuf> {
    let missing = || Error::other("find the home folder of this user: the system does not know the user");
    // SAFETY: getpwuid_r writes only into the buffer and the value that it gets, and the text is copied before the buffer ends.
    unsafe {
        let mut buffer: Vec<libc::c_char> = vec![0; 64 << 10];
        let mut entry: libc::passwd = std::mem::zeroed();
        let mut found = std::ptr::null_mut();
        let failed = libc::getpwuid_r(libc::getuid(), &mut entry, buffer.as_mut_ptr(), buffer.len(), &mut found);
        if failed != 0 || found.is_null() || entry.pw_dir.is_null() {
            return Err(missing());
        }
        CStr::from_ptr(entry.pw_dir).to_str().map(PathBuf::from).map_err(|_| missing())
    }
}

/// Refuses a file that another user can change or replace: the file and every folder above it must belong to this user or to root, and nobody
/// else may write there. A folder with the sticky bit, such as /tmp, is fine, because only the owner can replace a file in it.
pub fn trusted(path: &Path) -> Result<()> {
    let real = real(path)?;
    if !fs::metadata(&real).is_ok_and(|m| m.is_file()) {
        return Err(Error::Other(format!("{} is not a regular file", path.display())));
    }
    owned(path, &real)
}

/// Like [`trusted`], for a folder that only this user can open. It must not be a link.
pub fn private_folder(path: &Path) -> Result<()> {
    let real = real(path)?;
    let m = fs::symlink_metadata(path).map_err(|e| fault("lstat", path, &e))?;
    if !m.is_dir() {
        return Err(Error::Other(format!("{} is not a folder", path.display())));
    }
    if m.mode() & 0o077 != 0 {
        return Err(Error::Other(format!("others can open {0}; correct it with: chmod 700 {0}", path.display())));
    }
    owned(path, &real)
}

/// Reads a small text that only this user may see, such as a private key. It refuses a link, another kind of file, a file of another user, and
/// one that others can open.
pub fn read_private(path: &Path) -> Result<Vec<u8>> {
    let file = OpenOptions::new().read(true).custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK).open(path).map_err(|e| fault("open", path, &e))?;
    let (m, shown) = (file.metadata().map_err(|e| fault("stat", path, &e))?, path.display());
    // SAFETY: geteuid only gives a number.
    let cause = if !m.is_file() {
        "is not a regular file".into()
    } else if m.uid() != unsafe { libc::geteuid() } {
        "belongs to another user".into()
    } else if m.mode() & 0o077 != 0 {
        format!("can be opened by others; correct it with: chmod 600 {shown}")
    } else {
        let mut raw = vec![];
        return file.take(MAX_PRIVATE).read_to_end(&mut raw).map(|_| raw).map_err(|e| fault("read", path, &e));
    };
    Err(Error::Other(format!("{shown} {cause}")))
}

/// Far more than a plan needs.
const MAX_PRIVATE: u64 = 64 << 20;

fn owned(path: &Path, whole: &Path) -> Result<()> {
    // The path can be a link, and then the folder of the link counts too.
    let folder = real(path.parent().unwrap_or(Path::new("/")))?;
    // SAFETY: geteuid only gives a number.
    let me = unsafe { libc::geteuid() };
    for p in whole.ancestors().chain(folder.ancestors()) {
        let m = fs::symlink_metadata(p).map_err(|e| fault("lstat", p, &e))?;
        let shown = p.display();
        if m.uid() != 0 && m.uid() != me {
            return Err(Error::Other(format!("{shown} belongs to another user")));
        }
        let sticky = m.is_dir() && m.mode() & 0o1000 != 0;
        if m.mode() & 0o022 != 0 && !sticky {
            return Err(Error::Other(format!("others can write to {shown}; correct it with: chmod go-w {shown}")));
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::testing::folder;
    use std::os::unix::fs::{symlink, PermissionsExt};

    #[test]
    fn paths() {
        for (given, want) in [("/a/./b/../c//d/", "/a/c/d"), ("../x/..", ".."), ("a/..", "."), ("/../a", "/a"), ("", ".")] {
            assert_eq!(tidy(Path::new(given)), Path::new(want), "{given}");
        }
        assert!(full(Path::new("x")).unwrap().is_absolute());
    }

    #[test]
    fn links() {
        let dir = real(&folder()).unwrap();
        fs::create_dir(dir.join("one")).unwrap();
        fs::write(dir.join("one/file"), "x").unwrap();
        symlink("one", dir.join("two")).unwrap();
        symlink("../two/file", dir.join("one/again")).unwrap();
        symlink("loop", dir.join("loop")).unwrap();
        assert_eq!(real(&dir.join("two/../two/again")).unwrap(), dir.join("one/file"));
        assert!(real(&dir.join("loop")).is_err() && real(&dir.join("one/file/x")).is_err());
        assert_eq!(real(&dir.join("none")).unwrap_err().to_string(), format!("lstat {}: no such file or directory", dir.join("none").display()));
    }

    #[test]
    fn a_file_is_for_its_owner() {
        let file = folder().join("new/file");
        replace(&file, b"one").unwrap();
        replace(&file, b"two").unwrap();
        assert_eq!(read(&file).unwrap(), b"two");
        assert_eq!(fs::metadata(&file).unwrap().permissions().mode() & 0o777, 0o600);
        assert_eq!(fs::metadata(file.parent().unwrap()).unwrap().permissions().mode() & 0o777, 0o700);
        assert_eq!(fs::read_dir(file.parent().unwrap()).unwrap().count(), 1);
        assert_eq!(read_if_there(file.with_extension("none")).unwrap(), None);
    }

    #[test]
    fn who_can_change_a_file() {
        let mode = |p: &Path, m: u32| fs::set_permissions(p, fs::Permissions::from_mode(m)).unwrap();
        let dir = folder();
        let file = dir.join("file");
        fs::write(&file, "x").unwrap();
        mode(&file, 0o600);
        trusted(&file).unwrap();
        private_folder(&dir).unwrap();
        assert!(trusted(&dir).is_err() && private_folder(&file).is_err() && trusted(&dir.join("none")).is_err());
        mode(&file, 0o620);
        assert!(trusted(&file).unwrap_err().to_string().contains("chmod go-w"));
        mode(&file, 0o600);
        assert_eq!(read_private(&file).unwrap(), b"x");
        mode(&file, 0o640);
        assert!(read_private(&file).unwrap_err().to_string().contains("chmod 600"));
        mode(&file, 0o600);
        symlink(&file, dir.join("link")).unwrap();
        symlink(&dir, dir.join("folder")).unwrap();
        assert!(read_private(&dir.join("link")).is_err() && read_private(&dir).is_err() && private_folder(&dir.join("folder")).is_err());
        // A link to a good file, in a folder where others can put another link.
        let open = dir.join("open");
        fs::create_dir(&open).unwrap();
        symlink(&file, open.join("link")).unwrap();
        trusted(&open.join("link")).unwrap();
        mode(&open, 0o777);
        assert!(trusted(&open.join("link")).is_err() && private_folder(&open).is_err());
        assert!(home().unwrap().is_absolute());
    }
}
