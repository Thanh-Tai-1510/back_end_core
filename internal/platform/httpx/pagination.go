package httpx

import "github.com/gin-gonic/gin"

// defaultPageSize applies when the client omits ?page_size.
// The upper limit (100) lives in the binding tag below, where the validator enforces it.
const defaultPageSize = 20

// PageQuery is the ?page=&page_size= input shared by every list endpoint.
// page is capped at 10,000: OFFSET makes PostgreSQL read and discard every skipped
// row, so very deep pages are a cheap DoS. Big tables should use keyset pagination.
type PageQuery struct {
	Page     int `form:"page" binding:"omitempty,min=1,max=10000"`
	PageSize int `form:"page_size" binding:"omitempty,min=1,max=100"`
}

// BindPage reads ?page and ?page_size and fills defaults (page 1, 20 per page).
// Omitted values arrive as 0, which `omitempty` lets through so defaults apply here.
func BindPage(c *gin.Context) (PageQuery, error) {
	var q PageQuery
	if err := translate(c.ShouldBindQuery(&q)); err != nil {
		return q, err
	}
	if q.Page == 0 {
		q.Page = 1
	}
	if q.PageSize == 0 {
		q.PageSize = defaultPageSize
	}
	return q, nil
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
