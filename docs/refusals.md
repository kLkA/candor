# Refusals

A refusal is an error that explains itself. It has a code, the cause, the next step, and if a retry makes sense.

A tool prints it for a person with `text()`, and as JSON with `to_json()` for a script or an agent:

```text
refused: target_changed
  tried:   apply the plan 6e440a01495f (add_comment)
  cause:   the target changed after the plan was made: status was "In Progress" and is "Done"
  next:    read the target, then make a new plan
  retry:   only after the step above; the same call fails again now
```

```json
{
  "code": "target_changed",
  "service": "jira",
  "tried": "apply the plan 6e440a01495f (add_comment)",
  "cause": "the target changed after the plan was made: status was \"In Progress\" and is \"Done\"",
  "next": "read the target, then make a new plan",
  "retry": "after_change"
}
```

| Code | Exit | Retry | Meaning |
|---|---|---|---|
| `invalid_input` | 2 | `after_change` | An argument is wrong. Nothing was changed. |
| `token_missing` | 10 | `after_change` | No token was given. |
| `token_expired` | 11 | `after_change` | The service says that the token expired. |
| `token_rejected` | 12 | `after_change` | The service does not accept the token: wrong, revoked, or no reason given. |
| `missing_permission` | 13 | `after_change` | The token or the account lacks a right. The refusal names it. |
| `no_access` | 14 | `after_change` | The object exists, but this account cannot use it. |
| `not_found` | 15 | `no` | The service says that the object does not exist. |
| `not_visible_or_not_found` | 16 | `after_change` | The object does not exist or is hidden. The service does not say which. |
| `rate_limited` | 17 | `after_wait` | Too many calls. The refusal carries the wait when the service gives one. |
| `network` | 18 | `after_wait` | The service was not reached, or a read got no answer. Nothing was changed. |
| `service_unavailable` | 19 | `after_wait` | The service failed on its side. Nothing was changed. |
| `service_refused` | 20 | `no` | The service refused for a reason of its own. The refusal carries its code. |
| `rule_violation` | 21 | `after_change` | A rule of the local rules file forbids the write. |
| `not_confirmed` | 22 | `after_change` | The confirmation said no, or nobody could answer. |
| `target_changed` | 23 | `after_change` | The target is not in the state that the plan shows. |
| `already_applied` | 24 | `no` | This plan ran before. |
| `plan_unusable` | 25 | `after_change` | The plan is unknown, too old, damaged, or made for another account. |
| `outcome_unknown` | 26 | `check_first` | The write was sent, but no clear answer came, or only a part of it is done. It may have landed. |
| `conflict` | 27 | `after_change` | The service refused because of the present state: another change came at the same time, or the thing is there already. |
| `too_large` | 28 | `after_change` | A limit of the service or of the tool is reached: the size of the input or the answer, or a number of entries. |

The list is closed. An error that only one service has does not get a code here. It is `service_refused`, and
`service_code` carries the code of the service unchanged. So a caller needs one short table for every service.

## Exit status

Every program that follows this page uses the same numbers:

| Exit | Meaning |
|---|---|
| 0 | It worked. Help and the version end with 0 too, and so does a call without a command, which prints the help. |
| 1 | It failed, and the error is not a refusal, such as a full disk. |
| 2 | The command line is wrong. Nothing was changed. |
| 3 to 9 | A program can give these a meaning of its own. Its documents name them. |
| 10 to 28 | A refusal, as in the table above. |
| 128 and more | A signal ended the program, for example 130 after Ctrl-C. |

`candor-approve` uses 0, 1, 2 and 130. For `candor-confirm`, 0 is a yes and 1 is a no, and without arguments it reads a plan.

## Retry

`retry` is one of:

- `no`: the same call gives the same answer.
- `after_change`: do the step in `next` first.
- `after_wait`: the same call can work later. `retry_after_seconds` is the wait, when the service gave one.
- `check_first`: read the target first, because the write may have landed.

`missing` names the rights that the call needs, and `granted` the ones that the token has, when the service tells them.

In Rust, `Error::code` and `Error::refusal` read it:

```rust
use candor::{Code, Error};

fn explain(e: &Error) {
    if let Some(r) = e.refusal().filter(|r| r.code == Code::MissingPermission) {
        println!("ask for {}", r.missing.join(", "));
    }
}
```
