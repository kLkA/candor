package candor

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"regexp"
	"time"
)

// Approval is a yes that a person signed for one plan, maybe later and on another computer. It is
// bound to the hash of the plan, so it cannot serve for another one, and the plan runs only once.
type Approval struct {
	// Plan is the whole hash of the plan.
	Plan string `json:"plan"`
	// By names the key of the person.
	By        string    `json:"by"`
	At        time.Time `json:"at"`
	Expires   time.Time `json:"expires"`
	Signature []byte    `json:"signature"`
}

// approvalDomain keeps a signature for something else from being an approval.
const approvalDomain = "candor approval v1"

// maxAhead is how much the clock of the person can be ahead of the clock here.
const maxAhead = 5 * time.Minute

var (
	fullHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
	nameForm = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,64}$`)
)

// Message returns the bytes that the signature covers: five lines with the domain, the plan, the
// name, and both times in UTC. A signer that holds its key elsewhere signs these bytes.
func (a *Approval) Message() []byte {
	return fmt.Appendf(nil, "%s\n%s\n%s\n%s\n%s\n", approvalDomain, a.Plan, a.By, a.At.UTC().Format(time.RFC3339), a.Expires.UTC().Format(time.RFC3339))
}

// form refuses the values that the message cannot hold exactly.
func (a *Approval) form() error {
	switch {
	case !fullHash.MatchString(a.Plan):
		return errors.New("the approval does not hold the whole hash of a plan")
	case !nameForm.MatchString(a.By):
		return errors.New("the name in the approval is empty, or it has other characters than letters, digits and . _ @ -")
	case a.At.Nanosecond() != 0 || a.Expires.Nanosecond() != 0:
		return errors.New("a time in the approval is not a whole second")
	}
	return nil
}

// NewApproval signs a yes for a plan. The approval ends with the plan, or after c.Life when that is
// earlier. Show the plan to the person before this call.
func NewApproval(c PlanOptions, p *Plan, by string, key ed25519.PrivateKey) (*Approval, error) {
	now := c.now()
	if err := p.Verify(now); err != nil {
		return nil, err
	}
	a := &Approval{Plan: p.Hash, By: by, At: now.UTC().Truncate(time.Second), Expires: p.Expires}
	if c.Life != 0 {
		life, err := c.life()
		if err != nil {
			return nil, err
		}
		if end := a.At.Add(life).Truncate(time.Second); end.Before(a.Expires) {
			a.Expires = end
		}
	}
	err := a.form()
	if err == nil && len(key) != ed25519.PrivateKeySize {
		err = errors.New("the key is not an Ed25519 private key")
	}
	if err != nil {
		return nil, Refuse(InvalidInput, "approve the plan "+short(p.Hash), err.Error(), "correct the name or the key").Because(err)
	}
	a.Signature = ed25519.Sign(key, a.Message())
	return a, nil
}

// Verifier says if the person that an approval names signed it. [Approvers] is one.
type Verifier interface {
	VerifyApproval(ctx context.Context, a *Approval) error
}

// Approvers holds the public keys of the people whose approval counts, by name.
type Approvers map[string]ed25519.PublicKey

func (k Approvers) VerifyApproval(_ context.Context, a *Approval) error {
	key, ok := k[a.By]
	if !ok || len(key) != ed25519.PublicKeySize {
		return fmt.Errorf("there is no public key for %q here", a.By)
	}
	if !ed25519.Verify(key, a.Message(), a.Signature) {
		return fmt.Errorf("the signature is not from the key of %q, or the approval was changed", a.By)
	}
	return nil
}

// ConfirmApproval is a [Confirmer] that takes a signed approval in place of a question.
type ConfirmApproval struct {
	Approval *Approval
	Verifier Verifier
	// Now replaces the time in tests.
	Now func() time.Time
}

func (c ConfirmApproval) Confirm(ctx context.Context, p *Plan) (Answer, error) {
	a := c.Approval
	if a == nil || c.Verifier == nil {
		return Answer{}, errors.New("there is no approval, or no way to check it")
	}
	if err := a.form(); err != nil {
		return Answer{}, err
	}
	now := nowOf(c.Now)
	switch {
	case a.Plan != p.Hash:
		return Answer{}, errors.New("the approval is for the plan " + short(a.Plan))
	case now.After(a.Expires):
		return Answer{}, errors.New("the approval ended at " + a.Expires.UTC().Format(time.RFC3339))
	case a.At.After(now.Add(maxAhead)):
		return Answer{}, errors.New("the approval is from the future; compare the clocks of both computers")
	}
	if err := c.Verifier.VerifyApproval(ctx, a); err != nil {
		return Answer{}, err
	}
	return Answer{Yes: true}, nil
}
