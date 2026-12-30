package task

// CleanupFile is one content that the cleanup report counts once, however
// many tickets name it.
type CleanupFile struct {
	Hash, Name, Type string
	Size             int64 // on disk; -1 when unknown
	Here             bool
	Tickets          []*Task // those with a record of it that no mark covers, in board order
	Closed           bool    // all of Tickets are
}

// CleanupReport is what takes the space, for tasker cleanup.
type CleanupReport struct {
	History       int64
	Files, Unused []CleanupFile // largest first
	Leftover      int           // cleaned up, but still here
	HasRemote     bool
	// Unreadable is how many tickets this tasker cannot read. Any of them
	// might name a file that Unused lists.
	Unreadable int
	// Board is the commit of the board that the lists were decided by, so that
	// whoever deletes by them can check that it is still the board's tip.
	Board string
}
