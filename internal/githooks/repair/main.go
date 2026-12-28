// Command repair formats the plugin's workflows in a commit and updates the copy of the plugin, with the task
// fix:plugin of mise.toml. git runs it through lefthook before a commit, once jig has fixed the rest.
//
// It works on a copy of what is staged, and takes over each file that the task changed. While a hook runs, lefthook
// hides what is not staged of a file, and puts it back by line number. So a file with such changes stops the commit
// before this command changes anything, since nothing could tell where they belong after the fix.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

func main() {
	if err := repair(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// copyBack copies a file from the fixed copy to the working tree, or deletes it there if the fix deleted it.
func copyBack(fixed, name string) error {
	text, err := os.ReadFile(filepath.Join(fixed, name))
	if errors.Is(err, os.ErrNotExist) {
		return os.RemoveAll(name)
	} else if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}

	return os.WriteFile(name, text, 0o644)
}

// git runs git, on the index of the commit where env names no other.
func git(env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Env, cmd.Stderr = append(os.Environ(), env...), os.Stderr

	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}

	return string(out), nil
}

// names are the files in what git prints with -z.
func names(list string) []string {
	return slices.DeleteFunc(strings.Split(list, "\x00"), func(name string) bool { return name == "" })
}

func repair() error {
	unstaged, err := takeUnstaged()
	if err != nil {
		return err
	}

	tmp, err := os.MkdirTemp("", "kiln-repair-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(tmp)

	// git's own index also lists the files of git add -N, which the commit does not hold.
	tree, err := git(nil, "write-tree")
	if err != nil {
		return err
	}

	fixed, index := filepath.Join(tmp, "new"), []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}
	if _, err := git(index, "read-tree", strings.TrimSpace(tree)); err != nil {
		return err
	}

	if _, err := git(index, "checkout-index", "--all", "--prefix="+fixed+"/"); err != nil {
		return err
	}

	if said, err := exec.Command("mise", "-C", fixed, "run", "--locked", "fix:plugin").CombinedOutput(); err != nil {
		return fmt.Errorf("mise run fix:plugin: %w\n%s", err, said)
	}

	list, err := git(index, "--work-tree="+fixed, "ls-files", "-z", "--modified", "--others", "--exclude-standard")
	if err != nil {
		return err
	}

	changed := names(list)
	if len(changed) == 0 {
		return nil
	}

	mixed := slices.DeleteFunc(slices.Clone(changed), func(name string) bool {
		return !slices.Contains(unstaged, name) || sameContent(filepath.Join(fixed, name), name)
	})
	if len(mixed) > 0 {
		return fmt.Errorf("The commit needs a fix in files that also have changes which are not staged:\n%s\n"+
			"They are as you left them. Stage them whole, or run this and stage your part again: mise run fix",
			strings.Join(mixed, "\n"))
	}

	for _, name := range changed {
		if err := copyBack(fixed, name); err != nil {
			return err
		}
	}

	// For git commit with the names of files, git makes an index that it throws away. What is added there would be in
	// the commit, and git's own index would take it back in the next one.
	if strings.HasPrefix(filepath.Base(os.Getenv("GIT_INDEX_FILE")), "next-index-") {
		return fmt.Errorf("The commit has to hold these files too, which are now as they should be:\n%s\n"+
			"Stage them, and name them in the same git commit", strings.Join(changed, "\n"))
	}

	_, err = git(nil, append([]string{"add", "--all", "--"}, changed...)...)

	return err
}

// sameContent is whether both files hold the same, or neither is there.
func sameContent(one, other string) bool {
	a, errA := os.ReadFile(one)
	b, errB := os.ReadFile(other)

	return bytes.Equal(a, b) && errors.Is(errA, os.ErrNotExist) == errors.Is(errB, os.ErrNotExist)
}

// takeUnstaged returns the files with changes that are not staged, and deletes the list of them, so that no later
// commit reads an old one. The setup in lefthook.yml writes that list, before lefthook hides those changes.
func takeUnstaged() ([]string, error) {
	dir, err := git(nil, "rev-parse", "--git-dir")
	if err != nil {
		return nil, err
	}

	path := filepath.Join(strings.TrimSpace(dir), "kiln-unstaged")

	list, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("the setup in lefthook.yml has not run, so commit with git: %w", err)
	}

	return names(string(list)), os.Remove(path)
}
