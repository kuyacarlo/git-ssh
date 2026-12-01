package file

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/adrg/xdg"
	"github.com/matryer/is"
)

// ParseFilePath on Windows-style inputs. On Unix these are relative names —
// the function must still return a cleaned path without error so callers can
// pass them to os.Stat (which will then fail with not-exist).
func TestParseFilePathWindowsStyle(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	if runtime.GOOS == "windows" {
		// On Windows filepath.Clean normalizes separators.
		got, err := ParseFilePath(`C:\Users\me\.ssh\id_ed25519`)
		is.NoErr(err)
		is.True(filepath.IsAbs(got))

		got, err = ParseFilePath(`\\server\share\key`)
		is.NoErr(err)
		is.True(filepath.IsAbs(got))
		return
	}

	// Unix: backslashes are literal filename characters.
	got, err := ParseFilePath(`C:\Users\me\.ssh\id_ed25519`)
	is.NoErr(err)
	is.Equal(got, `C:\Users\me\.ssh\id_ed25519`)

	got, err = ParseFilePath(`\\server\share\key`)
	is.NoErr(err)
	is.Equal(got, `\\server\share\key`)

	// Forward-slash Windows path is relative on Unix.
	got, err = ParseFilePath(`C:/Users/me/key`)
	is.NoErr(err)
	is.Equal(got, `C:/Users/me/key`)
}

// `~\path` (backslash) is NOT home expansion — it falls into the ~username
// rejection branch and errors.
func TestParseFilePathBackslashHome(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	_, err := ParseFilePath(`~\keys\id`)
	is.True(err != nil)
	is.True(err.Error() != "")
}

// `~` alone expands to home; `~/` expands too; `~//double` still works via Join.
func TestParseFilePathHomeVariants(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	got, err := ParseFilePath("~")
	is.NoErr(err)
	is.Equal(got, home)

	got, err = ParseFilePath("~/")
	is.NoErr(err)
	is.Equal(got, home)

	got, err = ParseFilePath("~//x//y")
	is.NoErr(err)
	is.Equal(got, filepath.Join(home, "x", "y"))
}

// GetFileInfo surfaces stat errors for missing files and works on real ones.
func TestGetFileInfoDeep(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "f")
	is.NoErr(os.WriteFile(p, []byte("x"), 0o600))

	fi, err := GetFileInfo(p)
	is.NoErr(err)
	is.Equal(fi.Name(), "f")

	_, err = GetFileInfo(filepath.Join(dir, "missing"))
	is.True(err != nil)

	_, err = GetFileInfo("")
	is.True(err != nil)
}

// Exists on a symlink to a file resolves fine; dangling symlink errors.
func TestExistsSymlink(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "real")
	is.NoErr(os.WriteFile(target, []byte("x"), 0o600))
	link := filepath.Join(dir, "link")
	is.NoErr(os.Symlink(target, link))

	got, err := Exists(link)
	is.NoErr(err)
	is.True(got != "")

	dangling := filepath.Join(dir, "dangling")
	is.NoErr(os.Symlink(filepath.Join(dir, "gone"), dangling))
	_, err = Exists(dangling)
	is.True(err != nil)
}
