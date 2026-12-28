//go:build unix

package output

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// writers are the two ways of filling an output file, each writing content.
var writers = map[string]func(path, content string) error{
	"WriteFile": func(path, content string) error {
		return WriteFile(path, [][]string{{content}}, 0)
	},
	"ReplaceFile": func(path, content string) error {
		return ReplaceFile(path, func(w io.Writer) error {
			_, err := io.WriteString(w, content+"\n")
			return err
		})
	},
}

func TestWritesToWriteOnlyFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read write-only files")
	}
	for name, write := range writers {
		t.Run(name, func(t *testing.T) {
			path := existingFile(t, 0o200)
			if err := write(path, "new"); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0o600); err != nil {
				t.Fatal(err)
			}
			assertOnlyFile(t, path, "new\n")
		})
	}
}

// If gomaat held the pipe open for reading too, a write after the real reader
// left would block forever instead of failing.
func TestWriteFailsWhenPipeReaderLeaves(t *testing.T) {
	for name, write := range writers {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pipe")
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
			go func() {
				if r, err := os.Open(path); err == nil {
					_, _ = r.Read(make([]byte, 1))
					_ = r.Close()
				}
			}()

			done := make(chan error, 1)
			// Larger than any pipe buffer, so the write can't finish unread.
			go func() { done <- write(path, strings.Repeat("x", 4<<20)) }()
			select {
			case err := <-done:
				if !errors.Is(err, syscall.EPIPE) {
					t.Errorf("error = %v, want %v", err, syscall.EPIPE)
				}
			case <-time.After(5 * time.Second):
				t.Error("write still blocked after the reader left")
			}
		})
	}
}

// The shell shares its file position with gomaat, so text written before and
// after has to survive. It re-runs this test as a child process to control
// which descriptors it inherits.
func TestWritesToInheritedDescriptor(t *testing.T) {
	const writerEnv, targetEnv = "GOMAAT_TEST_WRITER", "GOMAAT_TEST_TARGET"
	if write := writers[os.Getenv(writerEnv)]; write != nil {
		if err := write(os.Getenv(targetEnv), "new"); err != nil {
			t.Fatal(err)
		}
		os.Exit(0) // skip the test summary, which would go to stdout
	}
	for name := range writers {
		for _, target := range []string{"/dev/stdout", "/dev/fd/1", "/proc/self/fd/1", "/dev/stderr", "/dev/fd/3"} {
			t.Run(name+target, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "out")
				f, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = f.Close() }()

				cmd := exec.Command(os.Args[0], "-test.run=^TestWritesToInheritedDescriptor$")
				cmd.Env = append(os.Environ(), writerEnv+"="+name, targetEnv+"="+target)
				switch target {
				case "/dev/stderr":
					cmd.Stderr = f
				case "/dev/fd/3":
					cmd.ExtraFiles = []*os.File{f}
				default:
					cmd.Stdout = f
				}

				_, before := f.WriteString("before\n")
				run := cmd.Run()
				_, after := f.WriteString("after\n")
				if err := errors.Join(before, run, after); err != nil {
					t.Fatal(err)
				}
				assertOnlyFile(t, path, "before\nnew\nafter\n")
			})
		}
	}
}
