//go:build !unix

package cli

import "errors"

// trusted refuses every file here, because this package cannot read who may change it.
func trusted(string) error {
	return errors.New("on this system the owner of a file cannot be checked")
}
