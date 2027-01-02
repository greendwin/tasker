package cache

import (
	"fmt"
	"io"
	"strconv"

	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
)

type BuildEventType int

const (
	_ BuildEventType = iota
	// BuildEventWarning signal a problem that doesn't prevent using the cache,
	// carried in Warning
	BuildEventWarning
)

// BuildEvent carry an event happening during the cache build process.
type BuildEvent struct {
	// Err carry an error if the build process failed. If set, no other field matters.
	Err error
	// Typename is the name of the entity of which the event relate to. Can be empty if no particular entity is involved.
	Typename string
	// Event is the type of the event.
	Event BuildEventType
	// Warning is the problem signaled. Set if Event is BuildEventWarning.
	Warning error
}

type EntityEventType int

const (
	_ EntityEventType = iota
	EntityEventCreated
	EntityEventUpdated
	EntityEventRemoved
)

// Observer gets notified of changes in entities in the cache.
type Observer interface {
	// EntityEvent is called synchronously, on the goroutine making the change or on
	// the sync worker of the cache, once the change is visible in the cache. It must
	// not block: it would stall that writer, or every later sync.
	EntityEvent(event EntityEventType, repoName string, typename string, id entity.Id)
}

func (e EntityEventType) MarshalGQL(w io.Writer) {
	switch e {
	case EntityEventCreated:
		_, _ = w.Write([]byte(strconv.Quote("CREATED")))
	case EntityEventUpdated:
		_, _ = w.Write([]byte(strconv.Quote("UPDATED")))
	case EntityEventRemoved:
		_, _ = w.Write([]byte(strconv.Quote("REMOVED")))
	default:
		panic("missing case")
	}
}

func (e *EntityEventType) UnmarshalGQL(v interface{}) error {
	str, ok := v.(string)
	if !ok {
		return fmt.Errorf("enums must be strings")
	}
	switch str {
	case "CREATED":
		*e = EntityEventCreated
	case "UPDATED":
		*e = EntityEventUpdated
	case "REMOVED":
		*e = EntityEventRemoved
	default:
		return fmt.Errorf("%s is not a valid EntityEventType", str)
	}
	return nil
}
