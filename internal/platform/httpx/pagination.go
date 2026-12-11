package httpx

// PageQuery is the ?page=&page_size= input shared by every list endpoint. Embed it in an
// operation's input struct; huma validates the bounds and fills the defaults.
// page is capped at 10,000: OFFSET makes PostgreSQL read and discard every skipped
// row, so very deep pages are a cheap DoS. Big tables should use keyset pagination.
type PageQuery struct {
	Page     int `query:"page" minimum:"1" maximum:"10000" default:"1" doc:"Page number"`
	PageSize int `query:"page_size" minimum:"1" maximum:"100" default:"20" doc:"Items per page"`
}

// Offset is the number of rows to skip for SQL OFFSET.
func (q PageQuery) Offset() int {
	return (q.Page - 1) * q.PageSize
}

// PageResult is the body of every list response: one page of items plus paging metadata.
type PageResult[T any] struct {
	Items    []T   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

// NewPageResult builds a PageResult. A nil slice is replaced by an empty one,
// so clients always get "items": [] instead of "items": null.
func NewPageResult[T any](items []T, q PageQuery, total int64) PageResult[T] {
	if items == nil {
		items = []T{}
	}
	return PageResult[T]{Items: items, Page: q.Page, PageSize: q.PageSize, Total: total}
}
