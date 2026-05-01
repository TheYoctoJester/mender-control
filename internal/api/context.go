package api

import (
	"context"

	"github.com/TheYoctoJester/mender-control/internal/api/middleware"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func requestIDFromContext(ctx context.Context) string {
	return middleware.RequestIDFromContext(ctx)
}

func userFromContext(ctx context.Context) (user.User, bool) {
	return middleware.User[user.User](ctx)
}

func sessionFromContext(ctx context.Context) (user.Session, bool) {
	return middleware.Session[user.Session](ctx)
}

func impersonatorFromContext(ctx context.Context) (user.User, bool) {
	return middleware.Impersonator[user.User](ctx)
}
