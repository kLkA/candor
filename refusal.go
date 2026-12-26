package candor

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Code is the cause of a refusal. The list is closed, and the values do not change. An error that only
// one service has does not get a code here: it is a ServiceRefused with its own code in
// Refusal.ServiceCode.
type Code string

const (
	TokenMissing         Code = "token_missing"
	TokenExpired         Code = "token_expired"
	TokenRejected        Code = "token_rejected"
	MissingPermission    Code = "missing_permission"
	NoAccess             Code = "no_access"
	NotFound             Code = "not_found"
	NotVisibleOrNotFound Code = "not_visible_or_not_found"
	RateLimited          Code = "rate_limited"
	InvalidInput         Code = "invalid_input"
	Network              Code = "network"
	ServiceUnavailable   Code = "service_unavailable"
	ServiceRefused       Code = "service_refused"
	RuleViolation        Code = "rule_violation"
	NotConfirmed         Code = "not_confirmed"
	TargetChanged        Code = "target_changed"
	AlreadyApplied       Code = "already_applied"
	PlanUnusable         Code = "plan_unusable"
	OutcomeUnknown       Code = "outcome_unknown"
	Conflict             Code = "conflict"
	TooLarge             Code = "too_large"
)

// Retry says if the same call makes sense again.
type Retry string

const (
	RetryNo          Retry = "no"           // the same call gives the same answer
	RetryAfterChange Retry = "after_change" // first do what Next says
	RetryAfterWait   Retry = "after_wait"   // the same call can work later
	RetryCheckFirst  Retry = "check_first"  // look at the target first, the write may have landed
)

// CodeInfo describes one code.
type CodeInfo struct {
	Code    Code   `json:"code"`
	Exit    int    `json:"exit"`
	Retry   Retry  `json:"retry"`
	Meaning string `json:"meaning"`
}

var codes = []CodeInfo{
	{InvalidInput, 2, RetryAfterChange, "An argument is wrong. Nothing was changed."},
	{TokenMissing, 10, RetryAfterChange, "No token was given."},
	{TokenExpired, 11, RetryAfterChange, "The service says that the token expired."},
	{TokenRejected, 12, RetryAfterChange, "The service does not accept the token: wrong, revoked, or no reason given."},
	{MissingPermission, 13, RetryAfterChange, "The token or the account lacks a right. The refusal names it."},
	{NoAccess, 14, RetryAfterChange, "The object exists, but this account cannot use it."},
	{NotFound, 15, RetryNo, "The service says that the object does not exist."},
	{NotVisibleOrNotFound, 16, RetryAfterChange, "The object does not exist or is hidden. The service does not say which."},
	{RateLimited, 17, RetryAfterWait, "Too many calls. The refusal carries the wait when the service gives one."},
	{Network, 18, RetryAfterWait, "The service was not reached, or a read got no answer. Nothing was changed."},
	{ServiceUnavailable, 19, RetryAfterWait, "The service failed on its side. Nothing was changed."},
	{ServiceRefused, 20, RetryNo, "The service refused for a reason of its own. The refusal carries its code."},
	{RuleViolation, 21, RetryAfterChange, "A rule of the local rules file forbids the write."},
	{NotConfirmed, 22, RetryAfterChange, "The confirmation said no, or nobody could answer."},
	{TargetChanged, 23, RetryAfterChange, "The target is not in the state that the plan shows."},
	{AlreadyApplied, 24, RetryNo, "This plan ran before."},
	{PlanUnusable, 25, RetryAfterChange, "The plan is unknown, too old, damaged, or made for another account."},
	{OutcomeUnknown, 26, RetryCheckFirst, "The write was sent, but no clear answer came, or only a part of it is done. It may have landed."},
	{Conflict, 27, RetryAfterChange, "The service refused because of the present state: another change came at the same time, or the thing is there already."},
	{TooLarge, 28, RetryAfterChange, "A limit of the service or of the tool is reached: the size of the input or the answer, or a number of entries."},
}

// Codes returns every code with its exit status and meaning.
func Codes() []CodeInfo { return append([]CodeInfo(nil), codes...) }

func info(c Code) CodeInfo {
	for _, i := range codes {
		if i.Code == c {
			return i
		}
	}
	return CodeInfo{Code: c, Exit: 1, Retry: RetryNo}
}

// Exit returns the exit status of a program that ends with this code.
func (c Code) Exit() int { return info(c).Exit }

// Refusal is an error that explains itself. Read it with [errors.As] or [AsRefusal].
type Refusal struct {
	Code    Code   `json:"code"`
	Service string `json:"service,omitempty"`
	// Tried is the action, in words.
	Tried string `json:"tried"`
	// Cause is what stopped it.
	Cause string `json:"cause"`
	// Next is what the caller can do.
	Next  string `json:"next"`
	Retry Retry  `json:"retry"`
	// RetryAfterSeconds is the wait that the service gave. Zero means that it gave none.
	RetryAfterSeconds int `json:"retry_after_seconds,omitempty"`
	// Missing names the scopes or permissions that the call needs and does not have.
	Missing []string `json:"missing,omitempty"`
	// Granted names the scopes or permissions that the token has, when the service tells them.
	Granted []string `json:"granted,omitempty"`
	// ServiceCode is the error code of the service, unchanged.
	ServiceCode string `json:"service_code,omitempty"`
	HTTPStatus  int    `json:"http_status,omitempty"`

	err error
}

// Refuse returns a refusal with the usual retry advice of its code.
func Refuse(code Code, tried, cause, next string) *Refusal {
	return &Refusal{Code: code, Tried: tried, Cause: cause, Next: next, Retry: info(code).Retry}
}

// Because keeps the error under the refusal for [errors.Is] and [errors.As].
func (r *Refusal) Because(err error) *Refusal { r.err = err; return r }

func (r *Refusal) Unwrap() error { return r.err }

func (r *Refusal) Error() string {
	return fmt.Sprintf("%s: %s: %s", Line(string(r.Code)), Line(r.Tried), Line(r.Cause))
}

// Text returns the refusal for a person.
func (r *Refusal) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "refused: %s\n", Line(string(r.Code)))
	line := func(name, value string) {
		if value != "" {
			fmt.Fprintf(&b, "  %-8s %s\n", name+":", strings.ReplaceAll(Clean(value), "\n", "\n           "))
		}
	}
	line("tried", r.Tried)
	line("cause", r.Cause)
	line("missing", strings.Join(r.Missing, ", "))
	line("next", r.Next)
	line("retry", r.retryText())
	return b.String()
}

func (r *Refusal) retryText() string {
	switch r.Retry {
	case RetryAfterChange:
		return "only after the step above; the same call fails again now"
	case RetryAfterWait:
		if r.RetryAfterSeconds > 0 {
			return fmt.Sprintf("yes, after %s", time.Duration(r.RetryAfterSeconds)*time.Second)
		}
		return "yes, later; the service gave no wait"
	case RetryCheckFirst:
		return "not before you looked at the target; the write may have landed"
	}
	return "no, the same call gives the same answer"
}

// AsRefusal returns the refusal inside err.
func AsRefusal(err error) (*Refusal, bool) {
	var r *Refusal
	ok := errors.As(err, &r)
	return r, ok
}

// CodeOf returns the code of the refusal inside err, or "" when there is none.
func CodeOf(err error) Code {
	if r, ok := AsRefusal(err); ok {
		return r.Code
	}
	return ""
}
