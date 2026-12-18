package handler

import (
	"net/http"
	"strconv"

	appErrs "github.com/imrishabk/chimera/server/worker/internal/errors"
	"github.com/imrishabk/chimera/server/worker/internal/model"
)

const (
	defaultPageLimit = 20
	maxPageLimit     = 100
)

// pageParams reads limit/offset (spec 07 §6.2): limit defaults to 20 and is
// capped at 100; offset defaults to 0. Non-numeric values are a 400.
func pageParams(r *http.Request) (limit, offset int, err error) {
	limit, offset = defaultPageLimit, 0
	q := r.URL.Query()
	if v := q.Get("limit"); v != "" {
		n, convErr := strconv.Atoi(v)
		if convErr != nil || n < 1 {
			return 0, 0, appErrs.ErrInvalidQuery
		}
		limit = min(n, maxPageLimit)
	}
	if v := q.Get("offset"); v != "" {
		n, convErr := strconv.Atoi(v)
		if convErr != nil || n < 0 {
			return 0, 0, appErrs.ErrInvalidQuery
		}
		offset = n
	}
	return limit, offset, nil
}

// writeJSONPage writes a page fetched with limit+1 rows: the extra row only
// signals has_more and is not returned.
func writeJSONPage[T any](w http.ResponseWriter, items []T, limit, offset int) error {
	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	if items == nil {
		items = []T{}
	}
	return writeJSON(w, http.StatusOK, &model.APIListResponse[T]{
		Success: true,
		Data:    items,
		Meta:    model.PageMeta{Limit: limit, Offset: offset, HasMore: hasMore},
	})
}
