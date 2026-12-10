package task

import "errors"

// ErrReadBack is the errors.Is target for a write that landed but whose
// board could not be read back afterwards. The cause is wrapped alongside it,
// so errors.Is finds both. It lives here, beside the board, so that a package
// that only recognises it (the TUI) need not import app.
var ErrReadBack = errors.New("tasker: written, but the board could not be read back")
