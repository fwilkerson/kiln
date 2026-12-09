package crash_test

import "golang.org/x/sys/unix"

// cloneTree copies the directory src to dst, which must not exist, with clonefile(2). APFS shares each file's blocks
// until one side writes, so a clone costs little. A symbolic link stays a link. The error is that of clonefile(2).
func cloneTree(src, dst string) error { return unix.Clonefile(src, dst, unix.CLONE_NOFOLLOW) }
