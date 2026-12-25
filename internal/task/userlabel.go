package task

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// ErrBadLabel is the errors.Is target for a label ValidateLabel refuses.
var ErrBadLabel = errors.New("tasker: bad label")

// badLabel is a refusal that reads as its own message and still matches
// ErrBadLabel.
type badLabel struct{ msg string }

func (e badLabel) Error() string        { return e.msg }
func (e badLabel) Is(target error) bool { return target == ErrBadLabel }

// ValidateLabel refuses a label a user may not set: one that is empty, holds
// whitespace, a comma, a control character or an invisible Unicode format
// character (a zero-width or bidi mark; see Unjoined for the joiners it may
// hold), or falls in tasker's reserved
// "t:" namespace. Case is kept, so it is not a rule here.
func ValidateLabel(l string) error {
	switch {
	case l == "":
		return badLabel{"tasker: a label cannot be empty"}
	case strings.IndexFunc(l, unicode.IsSpace) >= 0:
		return badLabel{fmt.Sprintf("tasker: label %q contains whitespace", l)}
	case strings.Contains(l, ","):
		return badLabel{fmt.Sprintf("tasker: label %q contains a comma", l)}
	case strings.IndexFunc(l, unicode.IsControl) >= 0:
		return badLabel{fmt.Sprintf("tasker: label %q contains a control character", l)}
	case strings.IndexFunc(Unjoined(l), func(r rune) bool { return unicode.Is(unicode.Cf, r) }) >= 0:
		return badLabel{fmt.Sprintf("tasker: label %q contains an invisible character", l)}
	case IsReserved(l):
		return badLabel{fmt.Sprintf("tasker: label %q starts with %q, which tasker keeps for itself", l, reservedNamespace)}
	}
	return nil
}
