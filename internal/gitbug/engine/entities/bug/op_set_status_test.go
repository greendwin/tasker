package bug

import (
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/common"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity/dag/dagtest"
)

func TestSetStatusSerialize(t *testing.T) {
	dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*SetStatusOperation, entity.Resolvers) {
		return NewSetStatusOp(author, unixTime, common.ClosedStatus), nil
	})
}
