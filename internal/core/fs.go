package core

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
)

// createFile creates or truncates the export target. The parent directory has to
// exist already: a save dialog only ever returns a path inside a directory the
// user could see, so a missing parent means something else went wrong and
// should be reported as itself.
func createFile(path string) (*os.File, error) {
	dir := filepath.Dir(path)
	if _, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}
	return os.Create(path)
}

// decodeBase64 reverses the wire encoding for a binary cell.
func decodeBase64(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("bad base64 cell: %w", err)
	}
	return b, nil
}
