package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/klka/candor"
)

// settingsName is the file of the person who confirms. The caller of a program has no flag and no
// variable for another place.
const settingsName = "settings.json"

// settings is the content of the file.
type settings struct {
	// Program answers in place of the terminal. It is a full path.
	Program string `json:"program"`
	// Profiles holds another program for single profiles. An entry without a program asks in the terminal.
	Profiles map[string]struct {
		Program string `json:"program"`
	} `json:"profiles"`
	// Approvers holds the Ed25519 public keys for signed approvals, in base64, by name.
	Approvers map[string]string `json:"approvers"`
}

// person reads the user from the database of the system. user.Current can take the home folder from the
// variable HOME, and the caller sets that one.
func person() (*user.User, error) {
	u, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil {
		return nil, fmt.Errorf("find the home folder of this user: %w", err)
	}
	return u, nil
}

// settingsFile returns the path of the settings. The file in /etc wins over the one of the user.
func (c *Call) settingsFile() (string, error) {
	if c.Settings != "" {
		return filepath.Join(c.Settings, settingsName), nil
	}
	file := filepath.Join("/etc", c.program, settingsName)
	if _, err := os.Lstat(file); !errors.Is(err, fs.ErrNotExist) {
		return file, err
	}
	u, err := person()
	if err != nil {
		return "", err
	}
	return filepath.Join(u.HomeDir, ".config", c.program, settingsName), nil
}

// settings reads the file. No file is no settings. A file that others can change, or that has an error,
// stops the write, because to go on without it would be weaker than what the person wrote.
func (c *Call) settings() (*settings, string, error) {
	path, err := c.settingsFile()
	if err != nil {
		return nil, path, err
	}
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return &settings{}, path, nil
	}
	if err := trusted(path); err != nil {
		return nil, path, fmt.Errorf("the settings %s are not used: %w", path, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, path, err
	}
	var s settings
	if err := decode(raw, &s); err != nil {
		return nil, path, fmt.Errorf("the settings %s are not valid: %w", path, err)
	}
	// One wrong program stops all, because a person who made an error there must learn it before the next write.
	programs := []string{s.Program}
	for _, p := range s.Profiles {
		programs = append(programs, p.Program)
	}
	for _, p := range programs {
		if p == "" {
			continue
		}
		if !filepath.IsAbs(p) {
			return nil, path, fmt.Errorf("the settings %s name a program without its full path", path)
		}
		if err := trusted(p); err != nil {
			return nil, path, fmt.Errorf("the program in %s is not used: %w", path, err)
		}
	}
	return &s, path, nil
}

// program returns the one for a profile, or "" for the terminal.
func (s *settings) program(profile string) string {
	if p, ok := s.Profiles[profile]; ok {
		return p.Program
	}
	return s.Program
}

// decode reads one JSON value and refuses an unknown key, which is mostly a typing error.
func decode(raw []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return errors.New("there is more than one value")
	}
	return nil
}

// Confirmer returns what decides about a write: the signed approval of --approval, else Env.Confirm,
// else the program of the settings file, else a question in the terminal. The caller of the program
// cannot name another one with a flag or a variable.
func (c *Call) Confirmer() candor.Confirmer { return c.ConfirmerFor("") }

// ConfirmerFor is [Call.Confirmer] for a program with several logins. The settings file can name another program for a profile. The
// program must take the profile from the plan and not only from its caller, or a caller could choose who confirms.
func (c *Call) ConfirmerFor(profile string) candor.Confirmer {
	switch {
	case c.approval != "":
		return candor.ConfirmFunc(c.approved)
	case c.Confirm != nil:
		return c.Confirm
	}
	return candor.ConfirmFunc(func(ctx context.Context, p *candor.Plan) (candor.Answer, error) {
		s, _, err := c.settings()
		if err != nil {
			return candor.Answer{}, err
		}
		program := s.program(profile)
		if program == "" {
			return candor.ConfirmTerminal{}.Confirm(ctx, p)
		}
		u, err := person()
		if err != nil {
			return candor.Answer{}, err
		}
		// The caller sets the variables of this process, and PATH alone can turn a no into a yes.
		env := []string{"PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + u.HomeDir, "USER=" + u.Username, "LOGNAME=" + u.Username}
		return candor.ConfirmProgram{Path: program, Env: env}.Confirm(ctx, p)
	})
}

// maxApproval is far more than an approval needs.
const maxApproval = 64 << 10

func (c *Call) approved(ctx context.Context, p *candor.Plan) (candor.Answer, error) {
	s, path, err := c.settings()
	if err != nil {
		return candor.Answer{}, err
	}
	if len(s.Approvers) == 0 {
		return candor.Answer{}, fmt.Errorf("no person can approve a plan here, because %s holds no public key under approvers", path)
	}
	in := c.In
	if c.approval != "-" {
		f, err := os.Open(c.approval)
		if err != nil {
			return candor.Answer{}, err
		}
		defer f.Close()
		in = f
	}
	raw, err := io.ReadAll(io.LimitReader(in, maxApproval))
	if err != nil {
		return candor.Answer{}, err
	}
	var a candor.Approval
	if err := decode(raw, &a); err != nil {
		return candor.Answer{}, fmt.Errorf("the approval cannot be read: %w", err)
	}
	keys := candor.Approvers{}
	for name, text := range s.Approvers {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
		if err != nil || len(key) != ed25519.PublicKeySize {
			return candor.Answer{}, fmt.Errorf("the key of %q in %s is not an Ed25519 public key in base64", name, path)
		}
		keys[name] = key
	}
	return candor.ConfirmApproval{Approval: &a, Verifier: keys, Now: c.Plans.Now}.Confirm(ctx, p)
}
