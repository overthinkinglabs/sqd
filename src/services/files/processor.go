package files

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/overthinkinglabs/sqd/src/models"
	"github.com/overthinkinglabs/sqd/src/models/displayable_errors"
	"github.com/overthinkinglabs/sqd/src/services"
)

// It returns the new line, whether it changed and whether to keep it.
type LineTransformer func(line string) (newLine string, changed, keep bool)

type Processor struct {
	defaultConfig *models.DefaultConfig
	utils         *services.Utils
}

func NewProcessor(defaultConfig *models.DefaultConfig, utils *services.Utils) *Processor {
	return &Processor{defaultConfig: defaultConfig, utils: utils}
}

// ProcessFile applies transformLine to each line of the file. Files that fit in memory are read and rewritten on the
// same descriptor for speed, larger files are processed line-by-line into a temporary file and then atomically renamed
// over the original, avoiding OOM on multi-gigabyte logs.
func (processor *Processor) ProcessFile(filename string, transformLine LineTransformer) (int, error) {
	if !processor.utils.IsPathInsideCwd(filename) {
		return 0, displayable_errors.NewInvalidPathError(filename)
	}

	if !processor.utils.CanWriteFile(filename) {
		return 0, displayable_errors.NewPermissionDeniedError(filename)
	}

	file, err := os.OpenFile(filename, os.O_RDWR, 0)
	if err != nil {
		return 0, processor.mapFileError(filename, err)
	}

	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return 0, processor.mapFileError(filename, err)
	}

	if info.Size() <= int64(processor.defaultConfig.MaxFileSizeInMemory)*1024*1024 {
		return processor.processFileInMemory(filename, file, transformLine)
	}

	return processor.processFileStreaming(filename, file, info, transformLine)
}

func (processor *Processor) processFileInMemory(
	filename string,
	file *os.File,
	transformLine LineTransformer,
) (int, error) {
	var newContent bytes.Buffer
	count, err := processor.transformLines(file, &newContent, transformLine)
	if err != nil {
		return 0, processor.mapFileError(filename, err)
	}

	if count == 0 {
		return 0, nil
	}

	if err := file.Truncate(0); err != nil {
		return 0, processor.mapFileError(filename, err)
	}

	if _, err := file.WriteAt(newContent.Bytes(), 0); err != nil {
		return 0, processor.mapFileError(filename, err)
	}

	return count, nil
}

func (processor *Processor) processFileStreaming(
	filename string,
	file *os.File,
	info os.FileInfo,
	transformLine LineTransformer,
) (int, error) {
	// Renaming over a symlink would replace the link and leave its target unchanged.
	targetPath, err := filepath.EvalSymlinks(filename)
	if err != nil {
		return 0, processor.mapFileError(filename, err)
	}

	tempFile, err := os.CreateTemp(filepath.Dir(targetPath), ".sqd_proc_*")
	if err != nil {
		return 0, processor.mapFileError(filename, err)
	}

	// After a successful rename there is nothing left to remove.
	defer func() { _ = os.Remove(tempFile.Name()) }()

	count, transformErr := processor.transformLines(file, tempFile, transformLine)
	chmodErr := tempFile.Chmod(info.Mode().Perm())
	closeErr := tempFile.Close()
	if err := errors.Join(transformErr, chmodErr, closeErr); err != nil {
		return 0, processor.mapFileError(filename, err)
	}

	if count == 0 {
		return 0, nil
	}

	if err := os.Rename(tempFile.Name(), targetPath); err != nil {
		return 0, processor.mapFileError(filename, err)
	}

	return count, nil
}

func (processor *Processor) transformLines(
	source io.Reader,
	target io.Writer,
	transformLine LineTransformer,
) (int, error) {
	reader := bufio.NewReaderSize(source, models.FILE_BUFFER_SIZE)
	// A bufio.Writer keeps its first error and returns it on Flush.
	writer := bufio.NewWriterSize(target, models.FILE_BUFFER_SIZE)

	count := 0
	separator := ""
	finalNewline := ""
	for {
		rawLine, readErr := reader.ReadString('\n')
		if readErr != nil && readErr != io.EOF {
			return 0, readErr
		}

		if rawLine == "" {
			break
		}

		line, hasNewline := strings.CutSuffix(rawLine, "\n")
		finalNewline = ""
		if hasNewline {
			finalNewline = "\n"
		}

		newLine, changed, keep := transformLine(line)
		if changed {
			count++
		}

		if keep {
			_, _ = writer.WriteString(separator + newLine)
			separator = "\n"
		}
	}

	if separator != "" {
		_, _ = writer.WriteString(finalNewline)
	}

	return count, writer.Flush()
}

func (processor *Processor) mapFileError(filename string, err error) error {
	if errors.Is(err, os.ErrPermission) {
		return displayable_errors.NewPermissionDeniedError(filename)
	}

	return err
}
