package output

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"github.com/ethangardner/gomaat/v2/internal/testhelpers"
)

// writeLimitedFile has write save the data rows foo.go and bar.go with a limit
// of 1, and returns the file's content, which should hold only foo.go.
func writeLimitedFile(t *testing.T, write func(string, [][]string, int) error) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out")
	if err := write(path, [][]string{{"entity"}, {"foo.go"}, {"bar.go"}}, 1); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading output file: %v", err)
	}
	return data
}

var errWrite = errors.New("write failed")

// failingWrites lists the ways filling an output file can fail.
var failingWrites = []struct {
	name  string
	write func(io.Writer) error
	want  error
}{
	{"write error", func(io.Writer) error { return errWrite }, errWrite},
	// ReplaceFile treats a rename that fails this way as recoverable.
	{"busy error after a partial write", func(w io.Writer) error {
		return errors.Join(writeNew(w), syscall.EBUSY)
	}, syscall.EBUSY},
	// Closing the file early makes the caller's own Close fail.
	{"close error", func(w io.Writer) error { return w.(io.Closer).Close() }, os.ErrClosed},
}

func TestWriteFileReturnsErrors(t *testing.T) {
	for _, tt := range failingWrites {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "out")
			err := writeFile(path, nil, 0, func(w io.Writer, _ [][]string, _ int) error { return tt.write(w) })
			if !errors.Is(err, tt.want) {
				t.Errorf("writeFile error = %v, want %v", err, tt.want)
			}
		})
	}
}

// writeNew is a ReplaceFile callback that succeeds.
func writeNew(w io.Writer) error {
	_, err := io.WriteString(w, "new")
	return err
}

// existingFile creates a file holding "old content" with the given permissions,
// alone in its directory.
func existingFile(t *testing.T, perm os.FileMode) string {
	t.Helper()
	path := testhelpers.WriteTempFile(t, "out", "old content")
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
	return path
}

// assertOnlyFile checks that path holds want and that its directory has no
// other entries, such as a leftover temporary file.
func assertOnlyFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	assertEntryCount(t, filepath.Dir(path), 1)
}

func assertEntryCount(t *testing.T, dir string, want int) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != want {
		t.Errorf("directory entries = %v, want %d", entries, want)
	}
}

func TestReplaceFileFailure(t *testing.T) {
	for _, tt := range failingWrites {
		t.Run(tt.name, func(t *testing.T) {
			path := existingFile(t, 0o644)
			if err := ReplaceFile(path, tt.write); !errors.Is(err, tt.want) {
				t.Errorf("ReplaceFile error = %v, want %v", err, tt.want)
			}
			assertOnlyFile(t, path, "old content")
		})
	}

	t.Run("no existing file", func(t *testing.T) {
		dir := t.TempDir()
		if err := ReplaceFile(filepath.Join(dir, "out"), failingWrites[0].write); !errors.Is(err, errWrite) {
			t.Errorf("ReplaceFile error = %v, want %v", err, errWrite)
		}
		assertEntryCount(t, dir, 0)
	})

	t.Run("rename error", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "out")
		// A file can't be renamed over a directory.
		if err := ReplaceFile(path, func(io.Writer) error { return os.Mkdir(path, 0o755) }); err == nil {
			t.Error("ReplaceFile returned nil, want the rename error")
		}
		assertEntryCount(t, dir, 1)
	})
}

func TestReplaceFileKeepsPermissions(t *testing.T) {
	// 0o666 is wider than the usual umask allows, 0o600 narrower.
	for _, perm := range []os.FileMode{0o600, 0o666} {
		t.Run(perm.String(), func(t *testing.T) {
			path := existingFile(t, perm)
			var during os.FileMode
			err := ReplaceFile(path, func(w io.Writer) error {
				info, err := w.(*os.File).Stat()
				if err != nil {
					return err
				}
				during = info.Mode().Perm()
				return writeNew(w)
			})
			if err != nil {
				t.Fatal(err)
			}
			assertOnlyFile(t, path, "new")
			// Windows only tracks a read-only bit.
			if runtime.GOOS == "windows" {
				return
			}
			assertPerm(t, path, perm)
			// Otherwise others could read a private log while it is written.
			if during&^perm != 0 {
				t.Errorf("permissions while writing = %v, want no wider than %v", during, perm)
			}
		})
	}
}

func assertPerm(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("permissions of %s = %v, want %v", path, got, want)
	}
}

// A new file gets the permissions os.Create gives, not the owner-only ones of
// os.CreateTemp.
func TestReplaceFileCreatesFileWithDefaultPermissions(t *testing.T) {
	ref, err := os.Create(filepath.Join(t.TempDir(), "ref"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ref.Close() }()
	info, err := ref.Stat()
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "out")
	if err := ReplaceFile(path, writeNew); err != nil {
		t.Fatal(err)
	}
	assertOnlyFile(t, path, "new")
	assertPerm(t, path, info.Mode().Perm())
}

func TestReplaceFileRefusesReadOnlyFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only files")
	}
	path := existingFile(t, 0o444)
	if err := ReplaceFile(path, writeNew); !errors.Is(err, os.ErrPermission) {
		t.Errorf("ReplaceFile error = %v, want %v", err, os.ErrPermission)
	}
	assertOnlyFile(t, path, "old content")
	// Windows can't delete a read-only file, so t.TempDir's cleanup would fail.
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
}

// symlink links link to target, skipping the test where the platform or user
// can't create symlinks.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks not available: %v", err)
	}
}

func assertStillLink(t *testing.T, link string) {
	t.Helper()
	if _, err := os.Readlink(link); err != nil {
		t.Errorf("link was replaced: %v", err)
	}
}

func TestReplaceFileFollowsSymlink(t *testing.T) {
	target := existingFile(t, 0o644)
	link := filepath.Join(t.TempDir(), "link")
	symlink(t, target, link)
	if err := ReplaceFile(link, writeNew); err != nil {
		t.Fatal(err)
	}
	assertOnlyFile(t, target, "new")
	assertStillLink(t, link)
}

// A link that can't be followed is not the same as a missing file: replacing it
// would hide the problem.
func TestReplaceFileRefusesSymlinkLoop(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	symlink(t, link, link)
	if err := ReplaceFile(link, writeNew); err == nil {
		t.Error("ReplaceFile returned nil, want an error")
	}
	assertStillLink(t, link)
	assertEntryCount(t, dir, 1)
}

// A device can't be replaced by renaming a file over it.
func TestReplaceFileWritesDirectlyToDevice(t *testing.T) {
	if err := ReplaceFile(os.DevNull, writeNew); err != nil {
		t.Errorf("ReplaceFile(%s): %v", os.DevNull, err)
	}
}

// A single file mounted into a container can be written but not renamed over.
func TestReplaceFileCopiesWhenTargetIsBusy(t *testing.T) {
	stubRename(t, syscall.EBUSY)
	// The copy has to read the temporary file even if the target is write-only.
	for _, perm := range []os.FileMode{0o644, 0o200} {
		t.Run(perm.String(), func(t *testing.T) {
			path := existingFile(t, perm)
			if err := ReplaceFile(path, writeNew); err != nil {
				t.Fatal(err)
			}
			// Windows only tracks a read-only bit.
			if runtime.GOOS != "windows" {
				assertPerm(t, path, perm)
			}
			if err := os.Chmod(path, 0o600); err != nil {
				t.Fatal(err)
			}
			assertOnlyFile(t, path, "new")
		})
	}
}

func TestReplaceFileKeepsFileOnOtherRenameErrors(t *testing.T) {
	stubRename(t, syscall.EACCES)
	path := existingFile(t, 0o644)
	if err := ReplaceFile(path, writeNew); !errors.Is(err, syscall.EACCES) {
		t.Errorf("ReplaceFile error = %v, want %v", err, syscall.EACCES)
	}
	assertOnlyFile(t, path, "old content")
}

// stubRename makes every rename fail with err for the rest of the test.
func stubRename(t *testing.T, err error) {
	t.Helper()
	orig := rename
	t.Cleanup(func() { rename = orig })
	rename = func(string, string) error { return err }
}
