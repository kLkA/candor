# Refusals

A refusal has a code, the cause, the next step, and if a retry makes sense. The commands here are real: a test runs them.

A refusal for a person, and the same refusal for an agent:

<!-- run: notes --demo get 7 -->
```console
$ notes --demo get 7
refused: not_visible_or_not_found
  tried:   read the note 7
  cause:   the note does not exist, or it belongs to another person; the service does not say which
  next:    check the id, or ask the owner
  retry:   only after the step above; the same call fails again now
$ echo $?
16
```

<!-- run: notes --demo get 7 --json -->
```console
$ notes --demo get 7 --json
{
  "code": "not_visible_or_not_found",
  "service": "notes",
  "tried": "read the note 7",
  "cause": "the note does not exist, or it belongs to another person; the service does not say which",
  "next": "check the id, or ask the owner",
  "retry": "after_change",
  "service_code": "not_found",
  "http_status": 404
}
$ echo $?
16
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

Exit status 0 is a success, and 1 is an error that is not a refusal, such as a full disk. With `--json` such an error
is an object of the same form with the code `internal`. `retry` is one of:

- `no`: the same call gives the same answer.
- `after_change`: do the step in `next` first.
- `after_wait`: the same call can work later. `retry_after_seconds` is the wait, when the service gave one.
- `check_first`: read the target first, because the write may have landed.

In Go:

```go
var r *candor.Refusal
if errors.As(err, &r) && r.Code == candor.MissingPermission {
	fmt.Println("ask for", r.Missing)
}
```
