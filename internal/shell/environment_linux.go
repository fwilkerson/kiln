package shell

import (
	"fmt"
	"os"
)

// environment is the variables that a program was started with. It is empty for what another user runs.
func environment(id int) []byte {
	text, _ := os.ReadFile(fmt.Sprintf("/proc/%d/environ", id))
	return text
}
