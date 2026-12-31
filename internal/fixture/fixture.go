// Package fixture puts the files in place that a test needs: one by one, or as a copy of a folder that is made only
// once for all the tests of a package. Only tests use it.
package fixture

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
)

// Copy fills the empty folder top as build fills a folder that it is given. build runs once for each name, and the
// tests of a package share what it made. It takes ten processes and more to make a small repository, and none to copy
// one, so most of a test's time would go there.
//
// Nothing may still change the folder once build returns. So have git do no maintenance there, which a commit starts in
// the background.
//
// A repository may hold worktrees below top. Git keeps their absolute paths in text files. So in the text of each file,
// Copy replaces the path of the folder that build filled with top.
func Copy(t *testing.T, top, name string, build func(t *testing.T, top string)) {
	t.Helper()

	kept, _ := folders.LoadOrStore(name, new(folder))

	f, ok := kept.(*folder)
	if !ok {
		t.Fatalf("%T is no folder", kept)
	}

	f.once.Do(func() {
		f.top = realPath(t, t.TempDir())
		build(t, f.top)
		f.read(t)
	})

	if len(f.files) == 0 {
		t.Fatalf("the test that made the folder %q failed", name)
	}

	f.write(t, realPath(t, top))
}

// CopyFS copies files to the folder dir, as [os.CopyFS] does. Each can be run at once, as with [Write], where its mode
// allows it.
func CopyFS(t *testing.T, dir string, files fs.FS) {
	t.Helper()

	if err := alone(func() error { return os.CopyFS(dir, files) }); err != nil {
		t.Fatal(err)
	}
}

// Write writes a file, and makes the folder that it is in. A new file can be run at once as a program, whatever the
// tests beside this one start meanwhile. The test ends where the writing fails.
func Write(t *testing.T, file, text string) {
	t.Helper()

	if err := WriteFile(file, text); err != nil {
		t.Fatal(err)
	}
}

// WriteFile does what [Write] does, but returns the error. It is for where t.Fatal cannot be called, such as in
// TestMain or in another goroutine.
func WriteFile(file, text string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}

	return alone(func() error { return os.WriteFile(file, []byte(text), 0o755) })
}

// folders are those that [Copy] had made, by name.
var folders sync.Map

// entry is a file or a folder below a [folder].
type entry struct {
	path string // from the top
	mode fs.FileMode
	text []byte
}

// folder is what one build made. It is in memory, since a folder that outlives the test has nobody to delete it.
type folder struct {
	once  sync.Once
	top   string  // where build made it
	files []entry // a folder comes before what is in it
}

// read fills files with what build made in f.top.
func (f *folder) read(t *testing.T) {
	t.Helper()

	var files []entry

	err := filepath.WalkDir(f.top, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == f.top {
			return err
		}

		info, err := d.Info()
		if err != nil {
			return err
		}

		e := entry{path: path[len(f.top)+1:], mode: info.Mode()}
		if !d.IsDir() {
			e.text, err = os.ReadFile(path)
		}

		files = append(files, e)

		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	f.files = files
}

// write writes the files to another folder, top. In their text, it replaces the path f.top with top.
func (f *folder) write(t *testing.T, top string) {
	t.Helper()

	for _, e := range f.files {
		path := filepath.Join(top, e.path)

		var err error
		if e.mode.IsDir() {
			err = os.Mkdir(path, 0o755)
		} else {
			err = alone(func() error {
				return os.WriteFile(path, bytes.ReplaceAll(e.text, []byte(f.top), []byte(top)), e.mode)
			})
		}

		if err != nil {
			t.Fatal(err)
		}
	}
}

// alone writes files while this process starts no other. One that starts meanwhile would hold a file open for writing
// too, for a moment longer than this does, and Linux runs no program that is open so.
func alone(write func() error) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()

	return write()
}

// realPath is a folder's path as git writes it, without symlinks.
func realPath(t *testing.T, dir string) string {
	t.Helper()

	path, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}

	return path
}
