package proc

import (
	"maps"
	"slices"
	"strings"
	"syscall"
)

// adopt finds orphans by their place. Once a shell exits before a look and its child calls setsid, nothing leads
// back.
func (t *tree) adopt() {
	procs, err := list()
	if err != nil || t.place == "" {
		return
	}

	orphans := t.orphans(procs)
	for pid, dir := range workingDirs(slices.Sorted(maps.Keys(orphans))) {
		if started, ok := orphans[pid]; ok && t.inside(dir) {
			t.know(pid, started)
		}
	}
}

// orphans maps each orphan of procs to when it was born.
func (t *tree) orphans(procs []Process) map[int]int64 {
	uid := uint32(syscall.Getuid())
	orphans := map[int]int64{}
	for _, p := range procs {
		if t.orphan(p, uid) {
			orphans[p.PID] = p.Born
		}
	}

	return orphans
}

// orphan says whether p is an unknown process of uid's that launchd adopted after the tree's root began.
func (t *tree) orphan(p Process, uid uint32) bool {
	switch {
	case p.Parent != 1, p.Zombie, p.Born <= t.began, t.knows(p):
		return false
	}

	owner, ok := realUser(p.PID)
	return ok && owner == uid
}

// inside says whether dir is the tree's place or below it.
func (t *tree) inside(dir string) bool {
	return dir == t.place || strings.HasPrefix(dir, t.place+"/")
}
