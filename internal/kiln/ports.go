package kiln

import (
	"errors"
	"fmt"
	"hash/fnv"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
)

// A block is blockSize ports that follow one another. Its first port is portsFrom plus a multiple of blockSize, below
// portsTo. The package doc's "Agents" says why the range lies there.
const (
	blockSize = 10
	portsFrom = 20000
	portsTo   = 30000
)

// portsDir is the directory, under kiln's directory in the user's cache directory, that holds a lock for each block.
const portsDir = "ports"

// dialWait is how long a check of a port waits for a connection. A local port answers or refuses at once.
const dialWait = 200 * time.Millisecond

// withPorts answers a copy of l whose Env holds KILN_PORT, the first port of a block it locked for l.Session. It
// answers release, which unlocks the block. Its error is cacheDir's or takeBlock's, as when no block is free.
func withPorts(l claude.Launch) (claude.Launch, func(), error) {
	cache, err := cacheDir()
	if err != nil {
		return l, nil, err
	}

	first, release, err := takeBlock(filepath.Join(cache, portsDir), l.Session)
	if err != nil {
		return l, nil, err
	}

	l.Env = append(slices.Clip(l.Env), "KILN_PORT="+strconv.Itoa(first))
	return l, release, nil
}

// takeBlock locks a block of ports for the session, and answers its first port and release, which unlocks it. A
// block's lock is a file in dir, named for its first port. The search starts at the block that a hash of session
// picks, and wraps around the range. takeBlock takes the first free block whose lock it gets. With no block free, it
// answers an error that names the range.
func takeBlock(dir, session string) (first int, release func(), err error) {
	blocks := (portsTo - portsFrom) / blockSize
	h := fnv.New32a()
	h.Write([]byte(session))
	start := int(h.Sum32() % uint32(blocks))
	for i := range blocks {
		first = portsFrom + (start+i)%blocks*blockSize
		unlock, err := store{dir: dir}.lock(strconv.Itoa(first), syscall.LOCK_EX|syscall.LOCK_NB)
		if errors.Is(err, syscall.EWOULDBLOCK) {
			continue
		}

		if err != nil {
			return 0, nil, err
		}

		if free(first) {
			return first, unlock, nil
		}

		unlock()
	}

	return 0, nil, fmt.Errorf("no block of %d ports from %d to %d is free for a session: other sessions or programs "+
		"hold each", blockSize, portsFrom, portsTo-1)
}

// free is whether no port of the block from first answers a connection, to 127.0.0.1 or to ::1. It binds nothing: Go
// binds with SO_REUSEADDR, so a bind to 127.0.0.1 would succeed beside a listener on another address.
func free(first int) bool {
	for port := first; port < first+blockSize; port++ {
		for _, host := range []string{"127.0.0.1", "::1"} {
			if c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), dialWait); err == nil {
				c.Close()
				return false
			}
		}
	}

	return true
}
