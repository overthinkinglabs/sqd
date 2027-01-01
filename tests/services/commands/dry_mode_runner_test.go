package tests

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/overthinkinglabs/sqd/src/models"
	"github.com/overthinkinglabs/sqd/src/services/dry_mode"
	"github.com/overthinkinglabs/sqd/tests/mock"
)

func TestValidateTransactionModeStopsOnFirstError(t *testing.T) {
	dryRunner := mock.NewDryModeRunner()

	pattern := regexp.MustCompile("test")
	command := models.Command{
		Action:  models.UPDATE,
		Pattern: pattern,
		Replace: "changed",
	}

	stats := &models.ExecutionStats{}
	cwd, _ := os.Getwd()
	validFile := filepath.Join(cwd, "valid.txt")
	invalidFile := filepath.Join(cwd, "..", "invalid.txt")

	err := dryRunner.Validate(command, []string{invalidFile, validFile}, stats, true, false)

	if err == nil {
		t.Error("expected transaction mode to return error on invalid path")
	}
}

func TestValidateNonTransactionModeContinuesAfterError(t *testing.T) {
	cwd, _ := os.Getwd()
	validFile := filepath.Join(cwd, "valid.txt")
	os.WriteFile(validFile, []byte("content\n"), 0o644)
	defer os.Remove(validFile)

	dryRunner := mock.NewDryModeRunner()
	pattern := regexp.MustCompile("content")
	command := models.Command{
		Action:  models.UPDATE,
		Pattern: pattern,
		Replace: "changed",
	}

	stats := &models.ExecutionStats{}
	invalidFile := filepath.Join(cwd, "..", "invalid.txt")

	err := dryRunner.Validate(command, []string{invalidFile, validFile}, stats, false, false)

	if err == nil {
		t.Error("expected error collection to be returned with invalid file error")
	}

	if stats.Processed != 1 {
		t.Errorf("expected 1 file processed, got %d", stats.Processed)
	}

	if stats.Skipped != 1 {
		t.Errorf("expected 1 file skipped, got %d", stats.Skipped)
	}
}

func TestValidateReadOnlyFileSucceeds(t *testing.T) {
	cwd, _ := os.Getwd()
	testFile := filepath.Join(cwd, "readonly.txt")
	os.WriteFile(testFile, []byte("content\n"), 0o400)
	defer os.Remove(testFile)

	dryRunner := mock.NewDryModeRunner()

	pattern := regexp.MustCompile("content")
	command := models.Command{
		Action:  models.UPDATE,
		Pattern: pattern,
		Replace: "changed",
	}

	stats := &models.ExecutionStats{}

	err := dryRunner.Validate(command, []string{testFile}, stats, false, false)
	if err != nil {
		t.Errorf("dry run should succeed on read-only files, got error: %v", err)
	}

	if stats.Processed != 1 {
		t.Errorf("expected 1 file processed, got %d", stats.Processed)
	}

	if stats.Skipped != 0 {
		t.Errorf("expected 0 skipped, got %d", stats.Skipped)
	}
}

func TestDryModeReadsTheSameLinesAsUpdate(t *testing.T) {
	cwd, _ := os.Getwd()
	file := filepath.Join(cwd, "dry_lines.txt")
	defer os.Remove(file)

	expectedLines := map[string][]string{
		"":       {},
		"\n":     {""},
		"a\nb":   {"a", "b"},
		"a\nb\n": {"a", "b"},
		"a\n\n":  {"a", ""},
	}

	fileReader := dry_mode.NewFileReader(mock.NewUtils())
	for content, expected := range expectedLines {
		os.WriteFile(file, []byte(content), 0o644)

		lines, err := fileReader.ValidateAndReadFile(file)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if !slices.Equal(lines, expected) {
			t.Errorf("lines of %q: got %q, want %q", content, lines, expected)
		}
	}
}
