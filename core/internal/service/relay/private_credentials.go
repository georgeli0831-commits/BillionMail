package relay

import (
	"os"
	"path/filepath"
)

// writePrivateSMTPFile replaces a SASL plaintext map without exposing new data
// through a previously permissive file mode or following a target symlink.
func writePrivateSMTPFile(path, contents string) error {
	if err := securePrivateSMTPMap(path, false); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".smtp-credentials-")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	if _, err := file.WriteString(contents); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
