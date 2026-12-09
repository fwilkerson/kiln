package proc

// adopt does nothing on Linux. The keeper of a session adopts each of its orphans, so the tree finds them by parent.
func (*tree) adopt() {}
