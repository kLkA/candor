use candor::json::{record, some, Value};

const COMMIT: &str = env!("CANDOR_COMMIT");
const RUST: &str = env!("CANDOR_RUST");

/// The names of the system that people know from other tools.
fn system() -> (&'static str, &'static str) {
    let os = match std::env::consts::OS {
        "macos" => "darwin",
        os => os,
    };
    let arch = match std::env::consts::ARCH {
        "aarch64" => "arm64",
        "x86_64" => "amd64",
        arch => arch,
    };
    (os, arch)
}

pub fn json() -> Value {
    let (os, arch) = system();
    let version = format!("v{}", candor::VERSION);
    record([("version", Some(version.into())), ("commit", some(COMMIT)), ("rust", Some(RUST.into())), ("os", Some(os.into())), ("arch", Some(arch.into()))])
}

/// One line, such as `candor-approve v0.0.2, commit 9d17213, rust1.86.0, darwin/arm64`.
pub fn text(program: &str) -> String {
    let (os, arch) = system();
    let commit = Some(COMMIT).filter(|c| !c.is_empty()).map_or(String::new(), |c| format!("commit {c:.7}, "));
    format!("{program} v{}, {commit}rust{RUST}, {os}/{arch}\n", candor::VERSION)
}
