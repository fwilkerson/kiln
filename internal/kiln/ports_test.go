package kiln

import (
	"net"
	"strconv"
	"testing"

	"github.com/fwilkerson/practices/claim"
)

// TestBlocks holds three rules of the blocks of ports. Two blocks held at once share no port. A session whose block
// was released gets the same block again. A block is skipped while 127.0.0.1 or ::1 listens on one of its ports.
func TestBlocks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first, release := block(t, dir, "s")
	if !claim.Holds(first >= portsFrom, first+blockSize <= portsTo, (first-portsFrom)%blockSize == 0) {
		t.Fatalf("the block from %d is not one of the range", first)
	}

	other, releaseOther := block(t, dir, "s")
	if other/blockSize == first/blockSize {
		t.Errorf("a second block starts at %d, in the block from %d, still held", other, first)
	}

	releaseOther()
	release()
	again, release := block(t, dir, "s")
	release()
	if again != first {
		t.Errorf("the session got the block from %d after letting go the block from %d", again, first)
	}

	for _, host := range []string{"127.0.0.1", "::1"} {
		l, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(first+blockSize-1)))
		if err != nil {
			t.Fatalf("listening on the block's last port: %v", err)
		}

		got, release := block(t, dir, "s")
		release()
		l.Close()
		if got == first {
			t.Errorf("the session got the block from %d, though %s listens on its last port", got, host)
		}
	}
}

// block locks a block for session in dir, and answers its first port and the func that unlocks it. It fails t when no
// block is free.
func block(t *testing.T, dir, session string) (first int, release func()) {
	first, release, err := takeBlock(dir, session)
	if err != nil {
		t.Fatal(err)
	}

	return first, release
}
