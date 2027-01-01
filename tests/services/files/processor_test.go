package tests

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/overthinkinglabs/sqd/src/models"
	"github.com/overthinkinglabs/sqd/src/services"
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
