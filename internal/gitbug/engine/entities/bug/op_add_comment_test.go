package bug

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity/dag/dagtest"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

func TestAddCommentSerialize(t *testing.T) {
	dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*AddCommentOperation, entity.Resolvers) {
		return NewAddCommentOp(author, unixTime, "message", nil), nil
	})
	dagtest.SerializeRoundTripTest(t, operationUnmarshaler, func(author identity.Interface, unixTime int64) (*AddCommentOperation, entity.Resolvers) {
		return NewAddCommentOp(author, unixTime, "message",
			[]repository.Hash{
				repository.Hash(strings.Repeat("a", 40)),
				repository.Hash(strings.Repeat("b", 40)),
			}), nil
	})
}
