package commands

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/overthinkinglabs/sqd/src/models"
	"github.com/overthinkinglabs/sqd/src/models/displayable_errors"
	"github.com/overthinkinglabs/sqd/src/services"
)

type Transactioner struct {
	utils *services.Utils
}

func NewTransactioner(utils *services.Utils) *Transactioner {
	return &Transactioner{utils: utils}
}

type fileBackup struct {
	original string
	backup   string
}

func (transactioner *Transactioner) Update(files []string,
	updateFunc func(string) (int, error), stats *models.ExecutionStats,
) (int, error) {
	return transactioner.execute(files, updateFunc, stats)
}

func (transactioner *Transactioner) Delete(files []string,
	deleteFunc func(string) (int, error), stats *models.ExecutionStats,
) (int, error) {
	return transactioner.execute(files, deleteFunc, stats)
}

func (transactioner *Transactioner) execute(files []string,
	mutate func(string) (int, error), stats *models.ExecutionStats,
) (int, error) {
	if err := transactioner.checkFilesBeforeTransaction(files); err != nil {
		return 0, err
	}

	backups := make([]fileBackup, 0, len(files))
	total := 0

	for _, file := range files {
		// Working on the symlink target keeps the link itself intact when the backup is renamed back.
		original, err := filepath.EvalSymlinks(file)
		if err != nil {
			return 0, transactioner.rollbackFiles(backups, err)
		}

		backupPath, err := transactioner.createUniqueBackup(original)
		if err != nil {
			return 0, transactioner.rollbackFiles(backups, err)
		}

		backups = append(backups, fileBackup{original: original, backup: backupPath})
		count, err := mutate(original)
		if err != nil {
			return 0, transactioner.rollbackFiles(backups, err)
		}

		total += count
		stats.Processed++
	}

	return total, transactioner.removeBackups(backups)
}

// It copies the original file, with its permissions, to a uniquely named backup in the same directory. Using
// os.CreateTemp avoids silently overwriting a pre-existing .sqd_backup file from a previous crashed run.
func (transactioner *Transactioner) createUniqueBackup(file string) (string, error) {
	source, err := os.Open(file)
	if err != nil {
		return "", err
	}

	defer func() { _ = source.Close() }()

	info, err := source.Stat()
	if err != nil {
		return "", err
	}

	backup, err := os.CreateTemp(filepath.Dir(file), ".sqd_backup_*")
	if err != nil {
		return "", err
	}

	_, copyErr := io.Copy(backup, source)
	chmodErr := backup.Chmod(info.Mode())
	closeErr := backup.Close()
	if err := errors.Join(copyErr, chmodErr, closeErr); err != nil {
		_ = os.Remove(backup.Name())
		return "", err
	}

	return backup.Name(), nil
}

func (transactioner *Transactioner) checkFilesBeforeTransaction(files []string) error {
	for _, file := range files {
		if !transactioner.utils.IsPathInsideCwd(file) {
			return displayable_errors.NewTransactionFailedError("invalid path " + file)
		}

		if !transactioner.utils.CanWriteFile(file) {
			return displayable_errors.NewTransactionFailedError("cannot write " + file)
		}
	}

	return nil
}

func (transactioner *Transactioner) removeBackups(backups []fileBackup) error {
	errorCollection := models.NewErrorCollection()
	for _, backup := range backups {
		if err := os.Remove(backup.backup); err != nil {
			errorCollection.Add(displayable_errors.NewBackupCleanupError(backup.backup, err))
		}
	}

	if errorCollection.HasErrors() {
		return errorCollection
	}

	return nil
}

// Backups are restored from the last to the first, so that a file reached twice (directly and through a symlink)
// ends with its oldest content. The returned error holds the cause of the rollback and every file not restored.
func (transactioner *Transactioner) rollbackFiles(backups []fileBackup, cause error) error {
	errorCollection := models.NewErrorCollection()
	errorCollection.Add(displayable_errors.NewTransactionFailedError(cause.Error()))

	for _, backup := range slices.Backward(backups) {
		if err := os.Rename(backup.backup, backup.original); err != nil {
			errorCollection.Add(displayable_errors.NewRollbackFailedError(backup.original, backup.backup, err))
		}
	}

	return errorCollection
}
