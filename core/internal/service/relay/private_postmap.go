package relay

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Both plaintext and indexed maps contain credentials. Validate every target
// before changing permissions, then use a non-following descriptor for chmod.
func securePrivateSMTPMap(path string, requireDatabase bool) error {
	paths := []string{path, path + ".db"}
	for _, target := range paths {
		info, err := os.Lstat(target)
		if os.IsNotExist(err) && !requireDatabase {
			continue
		}
		if err != nil {
			return fmt.Errorf("cannot inspect SMTP credential map %s: %w", filepath.Base(target), err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("SMTP credential map %s must be a regular file", filepath.Base(target))
		}
	}
	for _, target := range paths {
		before, err := os.Lstat(target)
		if os.IsNotExist(err) && !requireDatabase {
			continue
		}
		if err != nil || !before.Mode().IsRegular() {
			return fmt.Errorf("SMTP credential map %s changed during inspection", filepath.Base(target))
		}
		file, err := os.OpenFile(target, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC|syscall.O_NONBLOCK, 0)
		if err != nil {
			return fmt.Errorf("cannot open SMTP credential map %s: %w", filepath.Base(target), err)
		}
		opened, statErr := file.Stat()
		if statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
			_ = file.Close()
			return fmt.Errorf("SMTP credential map %s changed before permission check", filepath.Base(target))
		}
		if err = file.Chmod(0600); err != nil {
			_ = file.Close()
			return fmt.Errorf("cannot restrict SMTP credential map %s: %w", filepath.Base(target), err)
		}
		after, statErr := file.Stat()
		current, pathErr := os.Lstat(target)
		closeErr := file.Close()
		if statErr != nil || pathErr != nil || closeErr != nil || after.Mode().Perm() != 0600 || !os.SameFile(after, current) {
			return fmt.Errorf("cannot verify private SMTP credential map %s", filepath.Base(target))
		}
	}
	return nil
}

func securePrivateSMTPMaps(directory string) error {
	for _, name := range []string{"sasl_passwd", "sasl_passwd_primary"} {
		if err := securePrivateSMTPMap(filepath.Join(directory, "conf", name), false); err != nil {
			return err
		}
	}
	return nil
}

// The reload command is reached only after all credential postmap commands and
// postconditions succeeded. The callback executes commands without a shell.
func runPrivatePostmapCommands(directory string, commands [][]string, run func([]string) error) error {
	if err := securePrivateSMTPMaps(directory); err != nil {
		return err
	}
	for _, command := range commands {
		privatePath := ""
		if len(command) == 2 && command[0] == "postmap" {
			name := filepath.Base(command[1])
			if name == "sasl_passwd" || name == "sasl_passwd_primary" {
				privatePath = filepath.Join(directory, "conf", name)
				if err := securePrivateSMTPMap(privatePath, false); err != nil {
					return err
				}
			}
		}
		if err := run(command); err != nil {
			return err
		}
		if privatePath != "" {
			if err := securePrivateSMTPMap(privatePath, true); err != nil {
				return err
			}
		}
	}
	return nil
}
