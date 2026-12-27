use crate::hash;
use crate::refusal::{Error, Result};
use ring::rand::{SecureRandom, SystemRandom};
use ring::signature::{Ed25519KeyPair, KeyPair};
use std::fmt;

const BEGIN: &str = "-----BEGIN PRIVATE KEY-----";
const END: &str = "-----END PRIVATE KEY-----";

/// What stands between the version and the key in PKCS 8: the name of Ed25519, and the heads of two texts of bytes.
const HEAD: [u8; 11] = [0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x04, 0x22, 0x04, 0x20];

/// The Ed25519 key with which a person signs approvals. It does not print itself.
pub struct PrivateKey {
    seed: [u8; 32],
    pair: Ed25519KeyPair,
}

impl fmt::Debug for PrivateKey {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str("[secret]")
    }
}

impl PrivateKey {
    /// Makes a new key.
    pub fn generate() -> PrivateKey {
        let mut seed = [0; 32];
        SystemRandom::new().fill(&mut seed).expect("the system gives no random numbers");
        PrivateKey::from_seed(seed)
    }

    /// The key that a seed gives. The seed is the secret itself.
    pub fn from_seed(seed: [u8; 32]) -> PrivateKey {
        PrivateKey { pair: Ed25519KeyPair::from_seed_unchecked(&seed).expect("32 bytes are a seed"), seed }
    }

    /// Reads the PEM form of PKCS 8, as `openssl genpkey -algorithm ed25519` writes it too.
    pub fn from_pem(text: &str) -> Result<PrivateKey> {
        let no_pem = || Error::other("holds no private key in the PEM form");
        let no_key = || Error::other("holds no Ed25519 key");
        let inside = text.split_once(BEGIN).and_then(|(_, rest)| rest.split_once(END)).ok_or_else(no_pem)?.0;
        let raw = hash::from_base64(&inside.split_whitespace().collect::<String>()).ok_or_else(no_pem)?;
        // Version 2 of the format has the public key after the private one, and it is not needed.
        let known = raw.len() >= 48 && raw[0] == 0x30 && usize::from(raw[1]) == raw.len() - 2 && raw[2..4] == [2, 1] && raw[4] < 2 && raw[5..16] == HEAD;
        let seed = raw.get(16..48).filter(|_| known).and_then(|s| s.try_into().ok()).ok_or_else(no_key)?;
        Ok(PrivateKey::from_seed(seed))
    }

    pub fn to_pem(&self) -> String {
        let raw = [&[0x30, 46, 2, 1, 0], &HEAD[..], &self.seed].concat();
        format!("{BEGIN}\n{}\n{END}\n", hash::to_base64(&raw))
    }

    /// The public key, for the settings of the program that checks the approvals.
    pub fn public(&self) -> Vec<u8> {
        self.pair.public_key().as_ref().to_vec()
    }

    pub fn sign(&self, message: &[u8]) -> Vec<u8> {
        self.pair.sign(message).as_ref().to_vec()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_key_in_a_file() {
        let key = PrivateKey::generate();
        let text = key.to_pem();
        let back = PrivateKey::from_pem(&format!("a note\n{text}more")).unwrap();
        assert_eq!((back.public(), back.sign(b"x"), format!("{back:?}")), (key.public(), key.sign(b"x"), "[secret]".into()));
        // The form with the public key, which the crate ring writes.
        let whole = Ed25519KeyPair::generate_pkcs8(&SystemRandom::new()).unwrap();
        let pair = Ed25519KeyPair::from_pkcs8(whole.as_ref()).unwrap();
        let back = PrivateKey::from_pem(&format!("{BEGIN}\r\n{}\r\n{END}\r\n", hash::to_base64(whole.as_ref()))).unwrap();
        assert_eq!(back.public(), pair.public_key().as_ref());
        // Made with openssl from the seed of 32 times the letter a.
        assert_eq!(PrivateKey::from_seed([b'a'; 32]).to_pem(), format!("{BEGIN}\nMC4CAQAwBQYDK2VwBCIEIGFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFhYWFh\n{END}\n"));
        for (bad, cause) in [
            ("", "PEM"),
            ("x", "PEM"),
            (&text.replace("PRIVATE", "PUBLIC"), "PEM"),
            (&text.replace("MC4", "MC5"), "Ed25519"),
            (&format!("{BEGIN}\nAAAA\n{END}\n"), "Ed25519"),
            (&format!("{BEGIN}\n*\n{END}\n"), "PEM"),
        ] {
            assert!(PrivateKey::from_pem(bad).unwrap_err().to_string().contains(cause), "{bad}");
        }
    }
}
