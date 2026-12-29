// Package staged gives the programs of git's hooks a copy of what a commit will hold. The working tree also has files
// that git does not track.
package staged

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Copy writes the files of the commit to dir/new. The environment that it returns has [Git] use an index of the copy,
// which is dir/index.
func Copy(dir string) (env []string, err error) {
	// git's own index also lists the files of git add -N, which the commit does not hold.
	tree, err := Git(nil, "write-tree")
	if err != nil {
		return nil, err
	}

	env = []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index")}
	if _, err := Git(env, "read-tree", strings.TrimSpace(tree)); err != nil {
		return nil, err
	}

	_, err = Git(env, "checkout-index", "--all", "--prefix="+filepath.Join(dir, "new")+"/")

	return env, err
}

// Git runs git, on the index of the commit where env names no other.
func Git(env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Env, cmd.Stderr = append(os.Environ(), env...), os.Stderr

	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}

	return string(out), nil
}
