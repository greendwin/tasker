package bug

import (
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity/dag/dagtest"
)

func TestSetTitleSerialize(t *testing.T) {
	dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*SetTitleOperation, entity.Resolvers) {
		return NewSetTitleOp(author, unixTime, "title", "was"), nil
	})
}
