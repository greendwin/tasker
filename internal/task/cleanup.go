package task

import "time"

// CleanupFile is one content that the cleanup report counts once, however
// many tickets name it.
type CleanupFile struct {
	Hash, Name, Type string
	Size             int64 // on disk; -1 when unknown
	Here             bool
	Remote           bool    // on the remote too; only known of a file that no ticket names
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

// CleanupChoice is what the user asked to clean up.
type CleanupChoice struct {
	Hashes         []string // prefixes
	Closed, Unused bool
	OlderThan      time.Duration // with Closed; 0 for any age
	Types          []string      // in lower case, without the dot; nil for all
}

// CleanupPlan is what was found, for the question, and again for the check
// after it: its tickets are copies that no later write changes.
type CleanupPlan struct {
	Files     []CleanupFile // the size is that of the record for one not Here
	Choice    CleanupChoice
	Skipped   CleanupSkipped
	Leftover  int // cleaned up before, but still here
	HasRemote bool

	// Unused is the files to delete that no ticket names, by their latest
	// record; Type is "" for one whose name is not known.
	Unused []CleanupFile
	// Remote is the remote they are deleted on too, "" for none, and Board the
	// commit that the board was at there and here.
	Remote, Board string
	// Kept is the files that stay on Remote, as no commit of the board ever
	// named them.
	Kept []string
}

// CleanupSkipped counts the files on closed tickets that stay, by reason.
type CleanupSkipped struct {
	Shared   int // on an open ticket as well, or under a name of another type
	TooLate  int // closed or attached too recently
	Unknown  int // when a ticket was closed is not known
	Unparsed int // in a record this tasker cannot read as well
	Nameless int // on no ticket, and of a type that is not known
}
