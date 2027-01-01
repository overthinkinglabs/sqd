package tests

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/overthinkinglabs/sqd/src/models"
	"github.com/overthinkinglabs/sqd/src/services/commands"
	"github.com/overthinkinglabs/sqd/tests/mock"
)

func TestTransactionPreservesFilePermissions(t *testing.T) {
	cwd, _ := os.Getwd()
	file := filepath.Join(cwd, "test.txt")
	os.WriteFile(file, []byte("content"), 0o600)
	defer os.Remove(file)

	originalInfo, _ := os.Stat(file)
	originalMode := originalInfo.Mode()

	parser := mock.NewParser()
	command := parser.Parse("UPDATE test.txt SET content='NEW' WHERE content = 'content'")

	dispatcher := mock.NewDispatcher()
	if err := dispatcher.Execute(command, []string{file}, true, false, false, models.TextOutput); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	newInfo, _ := os.Stat(file)
	if newInfo.Mode() != originalMode {
		t.Errorf("file permissions changed: %v -> %v", originalMode, newInfo.Mode())
	}
}

func TestTransactionEmptyFileHandling(t *testing.T) {
	cwd, _ := os.Getwd()
	file := filepath.Join(cwd, "test.txt")
	os.WriteFile(file, []byte(""), 0o644)
	defer os.Remove(file)

	parser := mock.NewParser()
	command := parser.Parse("UPDATE test.txt SET content='NEW' WHERE content = 'nonexistent'")

	dispatcher := mock.NewDispatcher()
	if err := dispatcher.Execute(command, []string{file}, true, false, false, models.TextOutput); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result, _ := os.ReadFile(file)
	if string(result) != "" {
		t.Error("empty file should remain empty when no matches")
	}
}

func TestTransactionWithTrailingNewline(t *testing.T) {
	cwd, _ := os.Getwd()
	file := filepath.Join(cwd, "test.txt")
	content := "line1\nline2\nline3\n"
	os.WriteFile(file, []byte(content), 0o644)
	defer os.Remove(file)

	parser := mock.NewParser()
	command := parser.Parse("UPDATE test.txt SET content='UPDATED' WHERE content = 'line2'")

	dispatcher := mock.NewDispatcher()
	if err := dispatcher.Execute(command, []string{file}, true, false, false, models.TextOutput); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result, _ := os.ReadFile(file)
	expected := "line1\nUPDATED\nline3\n"
	if string(result) != expected {
		t.Errorf("transaction should preserve file format: got %q, want %q", string(result), expected)
	}
}

func TestTransactionMultipleFilesSuccess(t *testing.T) {
	cwd, _ := os.Getwd()
	file1 := filepath.Join(cwd, "multi1.txt")
	file2 := filepath.Join(cwd, "multi2.txt")
	file3 := filepath.Join(cwd, "multi3.txt")

	os.WriteFile(file1, []byte("test"), 0o644)
	os.WriteFile(file2, []byte("test"), 0o644)
	os.WriteFile(file3, []byte("test"), 0o644)

	defer os.Remove(file1)
	defer os.Remove(file2)
	defer os.Remove(file3)

	parser := mock.NewParser()

	command := parser.Parse("UPDATE *.txt SET content='CHANGED' WHERE content LIKE 'test'")

	dispatcher := mock.NewDispatcher()
	if err := dispatcher.Execute(command, []string{file1, file2, file3}, true, false, false, models.TextOutput); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result1, _ := os.ReadFile(file1)
	result2, _ := os.ReadFile(file2)
	result3, _ := os.ReadFile(file3)

	if string(result1) != "CHANGED" || string(result2) != "CHANGED" || string(result3) != "CHANGED" {
		t.Error("all files should be updated atomically in transaction")
	}

	for _, f := range []string{file1, file2, file3} {
		matches, _ := filepath.Glob(filepath.Join(filepath.Dir(f), ".sqd_backup_*"))
		if len(matches) > 0 {
			t.Errorf("backup files for %s should be cleaned up after successful transaction, found: %v", f, matches)
		}
	}
}

func TestTransactionRestoresAllFilesWhenSecondFails(t *testing.T) {
	cwd, _ := os.Getwd()
	firstFile := filepath.Join(cwd, "rollback1.txt")
	secondFile := filepath.Join(cwd, "rollback2.txt")
	filePaths := []string{firstFile, secondFile}

	for _, filePath := range filePaths {
		os.WriteFile(filePath, []byte("original"), 0o600)
		defer os.Remove(filePath)
	}

	mutate := func(filePath string) (int, error) {
		os.WriteFile(filePath, []byte("CHANGED"), 0o600)
		if filepath.Base(filePath) == filepath.Base(secondFile) {
			return 0, errors.New("disk full")
		}

		return 1, nil
	}

	transactioner := commands.NewTransactioner(mock.NewUtils())
	if _, err := transactioner.Update(filePaths, mutate, &models.ExecutionStats{}); err == nil {
		t.Fatal("expected the transaction to fail")
	}

	for _, filePath := range filePaths {
		content, _ := os.ReadFile(filePath)
		if string(content) != "original" {
			t.Errorf("%s should be restored, got %q", filePath, content)
		}

		info, _ := os.Stat(filePath)
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s permissions changed: %v", filePath, info.Mode().Perm())
		}
	}

	backups, _ := filepath.Glob(filepath.Join(cwd, ".sqd_backup_*"))
	if len(backups) > 0 {
		t.Errorf("no backup should be left after a rollback, found: %v", backups)
	}
}

func TestTransactionRollbackThroughSymlink(t *testing.T) {
	cwd, _ := os.Getwd()
	target := filepath.Join(cwd, "target.txt")
	link := filepath.Join(cwd, "link.txt")

	os.WriteFile(target, []byte("original"), 0o644)
	defer os.Remove(target)
	os.Symlink(target, link)
	defer os.Remove(link)

	calls := 0
	mutate := func(filePath string) (int, error) {
		calls++
		os.WriteFile(filePath, []byte("CHANGED"), 0o644)
		if calls == 2 {
			return 0, errors.New("disk full")
		}

		return 1, nil
	}

	transactioner := commands.NewTransactioner(mock.NewUtils())
	if _, err := transactioner.Update([]string{link, target}, mutate, &models.ExecutionStats{}); err == nil {
		t.Fatal("expected the transaction to fail")
	}

	content, _ := os.ReadFile(target)
	if string(content) != "original" {
		t.Errorf("symlink target should be restored, got %q", content)
	}

	info, _ := os.Lstat(link)
	if info.Mode()&os.ModeSymlink == 0 {
		t.Error("symlink should not be replaced by a regular file")
	}
}

func TestTransactionReportsFilesNotRestored(t *testing.T) {
	cwd, _ := os.Getwd()
	file := filepath.Join(cwd, "lost_backup.txt")
	os.WriteFile(file, []byte("original"), 0o644)
	defer os.Remove(file)

	mutate := func(string) (int, error) {
		removeBackupFiles(cwd)
		return 0, errors.New("disk full")
	}

	transactioner := commands.NewTransactioner(mock.NewUtils())
	_, err := transactioner.Update([]string{file}, mutate, &models.ExecutionStats{})
	if err == nil {
		t.Fatal("expected the transaction to fail")
	}

	if !strings.Contains(err.Error(), "Transaction failed: disk full") {
		t.Errorf("the cause of the rollback should be reported, got %q", err)
	}

	if !strings.Contains(err.Error(), "Failed to restore "+file) {
		t.Errorf("the file not restored should be reported, got %q", err)
	}
}

func TestTransactionKeepsChangesWhenBackupCleanupFails(t *testing.T) {
	cwd, _ := os.Getwd()
	file := filepath.Join(cwd, "cleanup.txt")
	os.WriteFile(file, []byte("original"), 0o644)
	defer os.Remove(file)

	mutate := func(filePath string) (int, error) {
		removeBackupFiles(cwd)
		return 1, os.WriteFile(filePath, []byte("CHANGED"), 0o644)
	}

	transactioner := commands.NewTransactioner(mock.NewUtils())
	_, err := transactioner.Update([]string{file}, mutate, &models.ExecutionStats{})
	if err == nil || !strings.Contains(err.Error(), "Changes applied, but failed to remove backup") {
		t.Errorf("the failed cleanup should be reported, got %v", err)
	}

	content, _ := os.ReadFile(file)
	if string(content) != "CHANGED" {
		t.Errorf("the change should be kept, got %q", content)
	}
}

func removeBackupFiles(directory string) {
	backups, _ := filepath.Glob(filepath.Join(directory, ".sqd_backup_*"))
	for _, backup := range backups {
		os.Remove(backup)
	}
}
