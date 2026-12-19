// Package artwork identifies library write errors separately from provider
// misses. Only the admin dashboard should receive the destination path.
package artwork

import (
	"errors"
	"fmt"
)

type writeError struct {
	folder string
	cause  error
}

func (e *writeError) Error() string {
	if e.folder == "" {
		return "The library folder is not writable. Check your library path and give Tater Tube Server write access."
	}
	return fmt.Sprintf("The library folder %q is not writable. Check that it’s mounted, has free space and allows Tater Tube Server to write files.", e.folder)
}
func (e *writeError) Unwrap() error { return e.cause }

func CannotWrite(folder string, err error) error {
	if err == nil {
		return nil
	}
	return &writeError{folder, err}
}

func WriteMessage(err error) string {
	var failure *writeError
	if errors.As(err, &failure) {
		return failure.Error()
	}
	return ""
}
