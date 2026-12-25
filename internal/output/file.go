package output

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// defaultPerm is what os.Create asks for; the umask narrows it.
const defaultPerm os.FileMode = 0o666

// writeFile creates path and has write fill it with rows.
func writeFile(path string, rows [][]string, limit int, write func(io.Writer, [][]string, int) error) error {
	return createAndFill(path, os.O_TRUNC, defaultPerm, func(w io.Writer) error {
		return write(w, rows, limit)
	})
}

// createAndFill opens path for writing, creating it if needed, and has write
// fill it. flag says what to do with an existing file (os.O_TRUNC or
// os.O_EXCL). A failed close is returned, not just logged: some filesystems
// only report a failed write (disk full, lost network mount) on close, so the
// file may be incomplete.
func createAndFill(path string, flag int, perm os.FileMode, write func(io.Writer) error) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|flag, perm)
	if err != nil {
		return fmt.Errorf("creating output file: %w", err)
	}
	return errors.Join(write(f), f.Close())
}

// ReplaceFile has write fill a temporary file next to path, then renames it to
// path, so a failure leaves an existing file as it was. The directory must be
// writable.
//
// An existing file keeps its permissions, and is refused if it isn't writable.
// If path is a symlink, the file it points to is replaced. Devices and pipes
// (/dev/stdout, a shell's process substitution) are written directly, since
// renaming over them would replace the device itself.
func ReplaceFile(path string, write func(io.Writer) error) error {
	perm := defaultPerm
	// A Stat error usually means path doesn't exist yet. Any other cause also
	// stops the temporary file from being created, which reports it.
	info, err := os.Stat(path)
	exists := err == nil
	if exists {
		if !info.Mode().IsRegular() {
			return createAndFill(path, os.O_TRUNC, perm, write)
		}
		// A rename only needs a writable directory, so without this check it
		// would overwrite a file the user made read-only.
		if err := createAndFill(path, 0, perm, func(io.Writer) error { return nil }); err != nil {
			return err
		}
		if path, err = filepath.EvalSymlinks(path); err != nil {
			return fmt.Errorf("resolving output file: %w", err)
		}
		perm = info.Mode().Perm()
	}

	tmp := path + "." + rand.Text() + ".tmp"
	err = createAndFill(tmp, os.O_EXCL, perm, write)
	if err == nil && exists {
		// The umask may have narrowed the mode the file was created with.
		err = os.Chmod(tmp, perm)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}
