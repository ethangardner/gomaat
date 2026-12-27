package cli

import (
	"cmp"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/hhatto/gocloc"
	"github.com/spf13/cobra"
)

func newClocProcessor() *gocloc.Processor {
	return gocloc.NewProcessor(gocloc.NewDefinedLanguages(), gocloc.NewClocOptions())
}

func newClocCmd() *cobra.Command {
	var path string
	var byFile bool
	var excludes []string

	cmd := &cobra.Command{
		Use:   "cloc",
		Short: "Count lines of code in a directory",
		Long: `Counts lines of code, comments, and blank lines for git-tracked files using gocloc.

Examples:
  gomaat cloc
  gomaat cloc --path /path/to/repo
  gomaat cloc --path internal/
  gomaat cloc --path internal/ --exclude internal/gen/
  gomaat cloc --exclude vendor/ --exclude '*.pb.go'
  gomaat cloc --by-file -o results.csv`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateOutputFormat(); err != nil {
				return err
			}
			if err := rejectLogOnlyFlags(cmd.Name()); err != nil {
				return err
			}

			trackedFiles, repoRoot, err := gitTrackedFiles(path, excludes)
			if err != nil {
				return err
			}
			if len(trackedFiles) == 0 {
				if len(excludes) > 0 {
					return fmt.Errorf("no git-tracked files found in %s after applying --exclude", path)
				}
				return fmt.Errorf("no git-tracked files found in %s", path)
			}

			result, err := newClocProcessor().Analyze(trackedFiles)
			if err != nil {
				return fmt.Errorf("cloc failed: %w", err)
			}

			relativizeResult(result, repoRoot)

			var rows [][]string
			if byFile {
				rows = clocFileRows(result)
			} else {
				rows = clocLanguageRows(result)
			}

			return writeRows(rows)
		},
	}

	cmd.Flags().StringVar(&path, "path", ".", "directory to analyze; only tracked files under it are counted")
	cmd.Flags().BoolVar(&byFile, "by-file", false, "show results per file instead of per language")
	cmd.Flags().StringArrayVar(&excludes, "exclude", nil, "exclude paths matching this pattern, relative to the repository root even with --path (repeatable, supports globs)")

	return cmd
}

// gitTrackedFiles returns the absolute paths of the tracked files under path
// that match none of excludes, and the root of the repository containing it.
// Excludes match paths from the repository root, not from path. It fails if
// path isn't an existing directory in a git repository.
func gitTrackedFiles(path string, excludes []string) ([]string, string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, "", err
	}

	repoRootOut, err := exec.Command("git", "-C", absPath, "rev-parse", "--show-toplevel").CombinedOutput()
	if err != nil {
		return nil, "", fmt.Errorf("git rev-parse --show-toplevel failed: %w: %s", err, strings.TrimSpace(string(repoRootOut)))
	}
	repoRoot := strings.TrimSpace(string(repoRootOut))
	if repoRoot == "" {
		return nil, "", fmt.Errorf("git rev-parse --show-toplevel returned empty repository root")
	}
	// git prints forward slashes on Windows too; convert so the returned root
	// is a native path like the files joined onto it.
	repoRoot = filepath.FromSlash(repoRoot)

	// -z separates paths with NUL and never quotes them; without it git
	// quotes non-ASCII paths ("\303\251.go"), which don't exist on disk.
	// Running in absPath makes "." limit the listing to it; --full-name still
	// prints paths from the repository root.
	//
	// --recurse-submodules lists the files inside each initialized submodule.
	// Without it git lists only the submodule's directory, which gocloc would
	// walk, counting files that excludes should have dropped.
	//
	// Directory excludes go to git as well as to the filter below because git
	// lists a submodule it can't expand as "libs/sub", which the filter doesn't
	// match to "libs/sub/". That happens when it isn't initialized or has no
	// .gitmodules entry. It also saves a little time when most files are excluded.
	lsArgs := append([]string{"-C", absPath, "ls-files", "-z", "--full-name", "--recurse-submodules"}, buildPathspecArgs([]string{"."}, excludes)...)
	cmd := exec.Command("git", lsArgs...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, "", fmt.Errorf("git ls-files failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	// Excludes must be applied before gocloc sees the files: it counts identical
	// files once, so an excluded file could hide an identical one that's kept.
	var files []string
	for name := range strings.SplitSeq(string(out), "\x00") {
		if name != "" && !pathMatchesAnyExclude(name, excludes) {
			files = append(files, filepath.Join(repoRoot, name))
		}
	}
	return files, repoRoot, nil
}

// relativizeResult rewrites all file paths in result to be relative to root,
// with forward slashes on every OS, like the paths git prints. A path that
// can't be made relative to root is left as it is.
func relativizeResult(result *gocloc.Result, root string) {
	relPath := func(name string) string {
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return name
		}
		return filepath.ToSlash(rel)
	}

	// Rebuild under relative-path keys rather than mutating in place (can't
	// safely rewrite map keys while ranging); pre-size to the 1:1 entry count.
	newFiles := make(map[string]*gocloc.ClocFile, len(result.Files))
	for absPath, f := range result.Files {
		f.Name = relPath(absPath)
		newFiles[f.Name] = f
	}
	result.Files = newFiles

	for _, lang := range result.Languages {
		for i, f := range lang.Files {
			lang.Files[i] = relPath(f)
		}
	}
}

func pathMatchesAnyExclude(path string, excludes []string) bool {
	for _, pattern := range excludes {
		if matchesExcludePattern(path, pattern) {
			return true
		}
	}
	return false
}

func clocLanguageRows(result *gocloc.Result) [][]string {
	rows := [][]string{{"Language", "Files", "Blank", "Comment", "Code"}}

	langs := make([]*gocloc.Language, 0, len(result.Languages))
	for _, lang := range result.Languages {
		if len(lang.Files) > 0 {
			langs = append(langs, lang)
		}
	}
	slices.SortFunc(langs, func(a, b *gocloc.Language) int {
		return cmp.Or(cmp.Compare(b.Code, a.Code), cmp.Compare(a.Name, b.Name))
	})

	for _, lang := range langs {
		rows = append(rows, []string{
			lang.Name,
			strconv.Itoa(len(lang.Files)),
			strconv.Itoa(int(lang.Blanks)),
			strconv.Itoa(int(lang.Comments)),
			strconv.Itoa(int(lang.Code)),
		})
	}

	t := result.Total
	rows = append(rows, []string{
		"TOTAL",
		strconv.Itoa(int(t.Total)),
		strconv.Itoa(int(t.Blanks)),
		strconv.Itoa(int(t.Comments)),
		strconv.Itoa(int(t.Code)),
	})

	return rows
}

func clocFileRows(result *gocloc.Result) [][]string {
	rows := [][]string{{"File", "Language", "Blank", "Comment", "Code"}}

	files := make([]*gocloc.ClocFile, 0, len(result.Files))
	for _, f := range result.Files {
		files = append(files, f)
	}
	slices.SortFunc(files, func(a, b *gocloc.ClocFile) int {
		return cmp.Compare(a.Name, b.Name)
	})

	for _, f := range files {
		rows = append(rows, []string{
			f.Name,
			f.Lang,
			strconv.Itoa(int(f.Blanks)),
			strconv.Itoa(int(f.Comments)),
			strconv.Itoa(int(f.Code)),
		})
	}

	return rows
}
