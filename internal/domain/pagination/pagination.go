// Package pagination defines the cursor-based pagination types shared across
// all list endpoints. The cursor encoding lives in
// internal/store/postgres/pagination.go; this package only defines the shape.
package pagination

const (
	DefaultPageSize = 50
	MaxPageSize     = 1000
)

type Direction string

const (
	DirAsc  Direction = "asc"
	DirDesc Direction = "desc"
)

type PageRequest struct {
	Cursor   string
	PageSize int
	SortBy   string
	SortDir  Direction
}

func (r PageRequest) Normalized() PageRequest {
	out := r
	if out.PageSize <= 0 {
		out.PageSize = DefaultPageSize
	}
	if out.PageSize > MaxPageSize {
		out.PageSize = MaxPageSize
	}
	if out.SortDir == "" {
		out.SortDir = DirDesc
	}
	return out
}

type Page[T any] struct {
	Items      []T
	NextCursor string
	Total      *int
}
