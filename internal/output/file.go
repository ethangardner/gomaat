package output

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// defaultPerm is what os.Create asks for; the umask narrows it.
const defaultPerm os.FileMode = 0o666

// rename is a variable so tests can make it fail.
var rename = os.Rename

// writeFile creates path and has write fill it with rows. A path naming a
// descriptor is written directly (see inheritedFile).
func writeFile(path string, rows [][]string, limit int, write func(io.Writer, [][]string, int) error) error {
	if f := inheritedFile(path); f != nil {
		return write(f, rows, limit)
	}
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
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|flag, perm)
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
// If path is a symlink, the file it points to is replaced. If that file doesn't
// exist, the link itself is replaced; if the link can't be followed for another
// reason, that's an error.
//
// Devices and pipes are written directly, since renaming over them would replace
// the device itself. So are paths naming a descriptor (see inheritedFile).
//
// A file that can't be renamed over because it's a mount point, such as a single
// file mounted into a container, is overwritten with a copy of the finished
// temporary file. Only a failure during that copy can leave it incomplete.
func ReplaceFile(path string, write func(io.Writer) error) error {
	if f := inheritedFile(path); f != nil {
		return write(f)
	}
	perm := defaultPerm
	info, err := os.Stat(path)
	// A symlink that can't be followed (a loop, no access to the target's
	// directory) also fails here, and the rename would replace the link.
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("checking output file: %w", err)
	}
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
	// Does nothing after a successful rename.
	defer func() { _ = os.Remove(tmp) }()
	if err := createAndFill(tmp, os.O_EXCL, perm, write); err != nil {
		return err
	}
	if exists {
		// The umask may have narrowed the mode the file was created with.
		if err := os.Chmod(tmp, perm); err != nil {
			return err
		}
	}
	err = rename(tmp, path)
	if exists && errors.Is(err, syscall.EBUSY) {
		return overwrite(path, tmp)
	}
	return err
}

// overwrite replaces the content of the existing file at path with that of src,
// a temporary file. It makes src readable first, since src has path's
// permissions and path may be write-only.
func overwrite(path, src string) error {
	if err := os.Chmod(src, 0o600); err != nil {
		return fmt.Errorf("copying to output file: %w", err)
	}
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("copying to output file: %w", err)
	}
	defer func() { _ = in.Close() }()
	return createAndFill(path, os.O_TRUNC, defaultPerm, func(w io.Writer) error {
		_, err := io.Copy(w, in)
		return err
	})
}

// inheritedFile returns the open file that path names by descriptor, as
// /dev/stdout and /dev/fd/3 do, or nil if path isn't such a name. Opening the
// path instead would start at the beginning of a file the shell redirected to,
// overwriting what other commands wrote there. The caller must not close it.
func inheritedFile(path string) *os.File {
	if runtime.GOOS == "windows" {
		return nil
	}
	switch path {
	case "/dev/stdout":
		return os.Stdout
	case "/dev/stderr":
		return os.Stderr
	}
	fd, ok := strings.CutPrefix(path, "/dev/fd/")
	if !ok {
		fd, ok = strings.CutPrefix(path, "/proc/self/fd/")
	}
	n, err := strconv.ParseUint(fd, 10, 31)
	if !ok || err != nil {
		return nil
	}
	switch n {
	case 1:
		return os.Stdout
	case 2:
		return os.Stderr
	}
	return os.NewFile(uintptr(n), path)
}
