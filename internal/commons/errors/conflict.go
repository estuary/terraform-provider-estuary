package errors

import (
	"strings"

	"github.com/estuary/terraform-provider-estuary/internal/catalog"
)

const conflictText string = "expected publication ID"

// conflictError is a publication error matching catalog.ErrPublicationConflict.
type conflictError struct {
	error
}

// Is reports whether target is catalog.ErrPublicationConflict.
func (conflictError) Is(target error) bool {
	return target == catalog.ErrPublicationConflict
}

func (err conflictError) Unwrap() error {
	return err.error
}

// PublicationConflict returns err matching catalog.ErrPublicationConflict, keeping its message.
func PublicationConflict(err error) error {
	return conflictError{err}
}

// MarkPublicationConflict returns err as a PublicationConflict when its message says the control plane refused an
// expected publication ID.
func MarkPublicationConflict(err error) error {
	if err != nil && strings.Contains(err.Error(), conflictText) {
		return PublicationConflict(err)
	}

	return err
}
