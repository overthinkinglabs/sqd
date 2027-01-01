package displayable_errors

import "fmt"

type BackupCleanupError struct {
	*DisplayableError
}

func NewBackupCleanupError(backup string, err error) *BackupCleanupError {
	return &BackupCleanupError{
		DisplayableError: &DisplayableError{
			Description: fmt.Sprintf("Changes applied, but failed to remove backup %s: %v", backup, err),
		},
	}
}

func (backupCleanupError *BackupCleanupError) Unwrap() error {
	return backupCleanupError.DisplayableError
}
