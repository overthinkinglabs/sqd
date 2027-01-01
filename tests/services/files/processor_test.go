package tests

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/overthinkinglabs/sqd/src/models"
	"github.com/overthinkinglabs/sqd/src/services"
	"github.com/overthinkinglabs/sqd/src/services/commands"
	"github.com/overthinkinglabs/sqd/src/services/files"
)

func TestProcessFileStreamingFollowsSymlink(t *testing.T) {
	cwd, _ := os.Getwd()
	target := filepath.Join(cwd, "streaming_target.txt")
	link := filepath.Join(cwd, "streaming_link.txt")

	os.WriteFile(target, []byte("original\n"), 0o644)
	defer os.Remove(target)
	os.Symlink(target, link)
	defer os.Remove(link)

	// With no memory allowed, every file that is not empty is processed in streaming.
	defaultConfig := models.NewDefaultConfig()
	defaultConfig.MaxFileSizeInMemory = 0
	processor := files.NewProcessor(defaultConfig, services.NewUtils(defaultConfig))

	replaceLine := func(string) (string, bool, bool, error) { return "CHANGED", true, true, nil }
	if _, err := processor.ProcessFile(link, replaceLine); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	content, _ := os.ReadFile(target)
	if string(content) != "CHANGED\n" {
		t.Errorf("symlink target should be updated, got %q", content)
	}

	info, _ := os.Lstat(link)
	if info.Mode()&os.ModeSymlink == 0 {
		t.Error("symlink should not be replaced by a regular file")
	}
}

func TestProcessFileHandlesLastLineInMemoryAndStreaming(t *testing.T) {
	cwd, _ := os.Getwd()
	file := filepath.Join(cwd, "last_line.txt")
	defer os.Remove(file)

	testCases := []struct {
		name          string
		content       string
		pattern       string
		negate        bool
		remove        bool
		expected      string
		expectedCount int
	}{
		{"negated update keeps the final newline", "a\nb\nc\n", "^b$", true, false, "Z\nb\nZ\n", 2},
		{"negated update adds no final newline", "a\nb\nc", "^b$", true, false, "Z\nb\nZ", 2},
		{"delete every line", "a\nb\n", ".*", false, true, "", 2},
		{"delete the last line", "a\nb\nc\n", "^c$", false, true, "a\nb\n", 1},
		{"delete the last line without final newline", "a\nb\nc", "^c$", false, true, "a\nb", 1},
		{"blank line at the end is a real line", "a\n\n", "^$", false, true, "a\n", 1},
		{"final newline is not a blank line", "a\n", "^$", false, true, "a\n", 0},
		{"empty file has no lines", "", ".*", false, false, "", 0},
	}

	for _, memoryLimit := range []int{64, 0} {
		defaultConfig := models.NewDefaultConfig()
		defaultConfig.MaxFileSizeInMemory = memoryLimit
		utils := services.NewUtils(defaultConfig)
		processor := files.NewProcessor(defaultConfig, utils)
		lineReader := commands.NewLineReader()
		updater := commands.NewUpdater(processor, utils, lineReader)
		deleter := commands.NewDeleter(processor, utils, lineReader)

		for _, testCase := range testCases {
			os.WriteFile(file, []byte(testCase.content), 0o644)
			pattern := regexp.MustCompile(testCase.pattern)

			mutate := func() (int, error) { return updater.Single(file, pattern, testCase.negate, "Z") }
			if testCase.remove {
				mutate = func() (int, error) { return deleter.Single(file, pattern, testCase.negate) }
			}

			count, err := mutate()
			if err != nil {
				t.Fatalf("%s, limit %d: unexpected error: %v", testCase.name, memoryLimit, err)
			}

			content, _ := os.ReadFile(file)
			if string(content) != testCase.expected || count != testCase.expectedCount {
				t.Errorf("%s, limit %d: got %q with %d changes, want %q with %d",
					testCase.name, memoryLimit, content, count, testCase.expected, testCase.expectedCount)
			}
		}
	}
}
