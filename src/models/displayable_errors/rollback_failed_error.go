package displayable_errors

import "fmt"

type RollbackFailedError struct {
	*DisplayableError
}

func NewRollbackFailedError(filename, backup string, err error) *RollbackFailedError {
	return &RollbackFailedError{
		DisplayableError: &DisplayableError{
			Description: fmt.Sprintf("Failed to restore %s from backup %s: %v", filename, backup, err),
		},
	}
}

func (rollbackFailedError *RollbackFailedError) Unwrap() error {
	return rollbackFailedError.DisplayableError
}
