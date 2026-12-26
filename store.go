package candor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Store keeps plans and their states as files in one folder, so that a later process can apply a
// plan. It is a [Ledger]. Only the owner can read the files.
//
// The file of a plan holds the text of the write. It is deleted after a success. [Store.Save] deletes
// what is of no more use an hour after the end of a plan: a plan that never ran, and the note that a
// plan is done. A plan that was started, or whose result is not known, stays until [Store.Discard].
type Store struct{ Dir string }

var hashForm = regexp.MustCompile(`^[0-9a-f]{12,64}$`)

const (
	planEnd  = ".plan.json"
	stateEnd = ".state"
	// keep is how long a file stays after the end of its plan, so that an Apply in that time can say
	// that the plan is too old.
	keep = time.Hour
)

func (s Store) plan(hash string) string  { return filepath.Join(s.Dir, hash+planEnd) }
func (s Store) state(hash string) string { return filepath.Join(s.Dir, hash+stateEnd) }

// Save writes a plan and deletes the old files.
func (s Store) Save(p *Plan) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	if err := s.clean(); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return s.replace(s.plan(p.Hash), string(raw))
}

func (s Store) clean() error {
	hashes, err := s.hashes("")
	if err != nil {
		return err
	}
	left, _ := filepath.Glob(filepath.Join(s.Dir, tempStart+"*"))
	for _, f := range left {
		if fi, err := os.Stat(f); err == nil && time.Since(fi.ModTime()) > keep {
			_ = os.Remove(f)
		}
	}
	old := func(end time.Time) bool { return !end.IsZero() && time.Since(end) > keep }
	for _, h := range hashes {
		switch st, end, err := s.read(h); {
		case err != nil || st == StateStarted || st == StateUncertain:
		case st == StateFree:
			if p := s.text(h); p != nil && old(p.Expires) {
				_ = os.Remove(s.plan(h))
			}
		case old(end): // the plan itself is too old to run, so nobody needs the note
			_ = os.Remove(s.state(h))
			_ = os.Remove(s.plan(h))
		}
	}
	return nil
}

// hashes returns the plans that have a file, with a hash that starts with the prefix.
func (s Store) hashes(prefix string) ([]string, error) {
	files, err := os.ReadDir(s.Dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var out []string
	for _, f := range files { // in the order of the names
		h, end, _ := strings.Cut(f.Name(), ".")
		if ("."+end == planEnd || "."+end == stateEnd) && strings.HasPrefix(h, prefix) && hashForm.MatchString(h) && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out, nil
}

// text reads the file of a plan. It returns nil when there is none or when it is damaged.
func (s Store) text(hash string) *Plan {
	var p Plan
	if raw, err := os.ReadFile(s.plan(hash)); err != nil || json.Unmarshal(raw, &p) != nil || p.Hash != hash {
		return nil
	}
	return &p
}

// find returns the only hash that starts with these characters.
func (s Store) find(tried, hash string) (string, error) {
	if !hashForm.MatchString(hash) {
		return "", Refuse(InvalidInput, tried, "this is not the hash of a plan", "give the hash that the plan printed, or its first 12 or more characters")
	}
	found, err := s.hashes(hash)
	if err != nil {
		return "", err
	}
	if len(found) != 1 {
		cause := "there is no such plan here; it was never made, it was made in another state folder, or it was deleted because of its age"
		if len(found) > 1 {
			cause = "more than one plan starts with these characters"
		}
		return "", Refuse(PlanUnusable, tried, cause, "make a new plan, or give the full hash")
	}
	return found[0], nil
}

// Load reads a plan by its hash or by the first 12 or more characters of it.
func (s Store) Load(hash string) (*Plan, error) {
	tried := "find the plan " + hash
	hash, err := s.find(tried, hash)
	if err != nil {
		return nil, err
	}
	if p := s.text(hash); p != nil {
		return p, nil
	}
	if err := ranBefore(s, &Plan{Hash: hash, Action: "write"}); err != nil {
		return nil, err
	}
	return nil, Refuse(PlanUnusable, tried, "the file of the plan is damaged", "make a new plan")
}

// Saved is a plan in a [Store].
type Saved struct {
	Hash  string
	State State
	// Plan is nil when its file is missing or damaged.
	Plan *Plan
}

// List returns the plans that did not run and those with an unknown result, the oldest first. A plan
// that is done or discarded is not in it.
func (s Store) List() ([]Saved, error) {
	hashes, err := s.hashes("")
	if err != nil {
		return nil, err
	}
	out := []Saved{}
	for _, h := range hashes {
		st, _, err := s.read(h)
		if err != nil {
			return nil, err
		}
		if st != StateDone && st != StateDiscarded {
			out = append(out, Saved{Hash: h, State: st, Plan: s.text(h)})
		}
	}
	created := func(x Saved) time.Time {
		if x.Plan == nil {
			return time.Time{}
		}
		return x.Plan.Created
	}
	slices.SortStableFunc(out, func(a, b Saved) int { return created(a).Compare(created(b)) })
	return out, nil
}

// Discard closes a plan that did not run: its text is deleted, and it never runs from this
// folder. It returns the whole hash. A plan that was started, or whose result is not known, is refused;
// see [Store.DiscardChecked].
func (s Store) Discard(hash string) (string, error) { return s.discard(hash, false) }

// DiscardChecked is [Store.Discard] also for a plan that was started or whose result is not known. Call
// it only after a person looked at the target.
func (s Store) DiscardChecked(hash string) (string, error) { return s.discard(hash, true) }

func (s Store) discard(hash string, checked bool) (string, error) {
	hash, err := s.find("discard the plan "+hash, hash)
	if err != nil {
		return "", err
	}
	p := s.text(hash)
	if p == nil {
		p = &Plan{Hash: hash, Action: "write"}
	}
	// The state appears in one step, so only one of an Apply and a Discard at the same time goes on, and
	// a crash does not leave the plan as started.
	err = s.create(s.state(hash), stateText(StateDiscarded, p.Expires))
	if errors.Is(err, fs.ErrExist) {
		st, _, err := s.read(hash)
		if err != nil {
			return "", err
		}
		switch {
		case st == StateDone:
			return "", ranBefore(s, p)
		case st != StateDiscarded && !checked:
			return "", Refuse(OutcomeUnknown, "discard the plan "+short(hash), "this plan was started before, and its result is not known", "read the target; then discard the plan with the word that you checked it")
		}
		return hash, s.Settle(hash, StateDiscarded)
	}
	if err != nil {
		return "", err
	}
	return hash, s.forget(hash)
}

// forget deletes the text of a plan.
func (s Store) forget(hash string) error {
	if err := os.Remove(s.plan(hash)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (s Store) State(hash string) (State, error) {
	st, _, err := s.read(hash)
	return st, err
}

// read returns the state and the end of a plan. The end is zero when the file does not hold it.
func (s Store) read(hash string) (State, time.Time, error) {
	raw, err := os.ReadFile(s.state(hash))
	if errors.Is(err, fs.ErrNotExist) {
		return StateFree, time.Time{}, nil
	}
	if err != nil {
		return StateFree, time.Time{}, err
	}
	word, at, _ := strings.Cut(string(raw), " ")
	end, _ := time.Parse(time.RFC3339, at)
	if st := State(word); st == StateDone || st == StateUncertain || st == StateDiscarded {
		return st, end, nil
	}
	return StateStarted, end, nil
}

func stateText(st State, end time.Time) string {
	if end.IsZero() {
		return string(st)
	}
	return string(st) + " " + end.UTC().Format(time.RFC3339)
}

// tempStart is the start of the name of a file that is not complete yet.
const tempStart = "tmp-"

func (s Store) temp(text string) (string, error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(s.Dir, tempStart+"*") // with the mode 0600
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(text)
	if err := errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// create makes a file that must not exist. The file appears with its whole text.
func (s Store) create(path, text string) error {
	tmp, err := s.temp(text)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if err = os.Link(tmp, path); err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	// Some file systems have no links. There a crash can leave an empty file, and that means started.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}

// replace writes a file in one step.
func (s Store) replace(path, text string) error {
	tmp, err := s.temp(text)
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s Store) Begin(hash string, end time.Time) error {
	err := s.create(s.state(hash), stateText(StateStarted, end))
	if errors.Is(err, fs.ErrExist) {
		return ErrStarted
	}
	if err != nil {
		return fmt.Errorf("mark the plan as started: %w", err)
	}
	return nil
}

func (s Store) Settle(hash string, st State) error {
	if st == StateFree {
		return os.Remove(s.state(hash))
	}
	_, end, err := s.read(hash)
	if err != nil {
		return err
	}
	if err := s.replace(s.state(hash), stateText(st, end)); err != nil {
		return err
	}
	if st == StateDone || st == StateDiscarded {
		return s.forget(hash)
	}
	return nil
}
