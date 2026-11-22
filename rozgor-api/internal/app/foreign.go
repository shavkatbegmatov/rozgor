package app

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// The route trees whose first path id names something the caller may be unable to see, with how
// to look it up under the caller's row-level security: a household they are a member of, a circle
// one of their households is in (app_circle_ids — for an owner or adult of it).
var foreignTrees = []struct {
	prefix, param string
	visible       func(ctx context.Context, tx *store.Tx, userID, id int64) error
}{
	{"/api/v1/households/{householdId}", "householdId", func(ctx context.Context, tx *store.Tx, userID, id int64) error {
		_, err := access.Load(ctx, tx, userID, id)
		return err
	}},
	{"/api/v1/circles/{circleId}", "circleId", func(ctx context.Context, tx *store.Tx, _, id int64) error {
		_, err := tx.GetCircle(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		return err
	}},
}

// foreignIs404 makes every route of a household or a circle answer 404 to a caller who cannot see
// it, whatever the request looks like (the contract: a foreign resource is 404). Handlers check
// the body and the query before their services load the membership, so without this an outsider
// would get the 400, 403, 409 or 422 a member gets for the same request. The lookup runs only
// when the handler answers with one of those (httpx.WithVisible): a valid request pays nothing.
//
// Only the first id of the path counts: in /circles/{circleId}/households/{householdId} a circle
// admin addresses another household of the circle, so that household is not the caller's.
func foreignIs404(st *store.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, pattern, _ := strings.Cut(r.Pattern, " ")
			p := auth.PrincipalFrom(r.Context())
			if p == nil {
				next.ServeHTTP(w, r)
				return
			}
			for _, tree := range foreignTrees {
				if !strings.HasPrefix(pattern, tree.prefix) {
					continue
				}
				userID, raw, lookup := p.User.ID, r.PathValue(tree.param), tree.visible
				r = r.WithContext(httpx.WithVisible(r.Context(), func(ctx context.Context) bool {
					id, err := strconv.ParseInt(raw, 10, 64)
					if err != nil || id <= 0 {
						return false
					}
					err = st.WithUser(ctx, userID, func(tx *store.Tx) error { return lookup(ctx, tx, userID, id) })
					// Only a missing row hides the target; any other failure keeps the handler's answer.
					return !errors.Is(err, access.ErrNotFound)
				}))
				break
			}
			next.ServeHTTP(w, r)
		})
	}
}
