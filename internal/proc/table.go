package proc

// Process is one row of the process table, as [Of] reads it.
type Process struct {
	PID    int
	Parent int
	Group  int
	// Born orders two processes by their start, and differs for a reused pid. On macOS it is the start in microseconds
	// since the epoch. On Linux it is the start in clock ticks since boot.
	Born int64
	// Zombie is true of a process that has exited and that its parent has not yet reaped.
	Zombie bool
}
