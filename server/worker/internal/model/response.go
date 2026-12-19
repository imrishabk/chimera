package model

type APIResponse[T any] struct {
	Success bool `json:"success"`
	Data    T    `json:"data"`
}

// PageMeta describes one page of a list response (spec 07 §6.2).
type PageMeta struct {
	Limit   int  `json:"limit"`
	Offset  int  `json:"offset"`
	HasMore bool `json:"has_more"`
}

// APIListResponse is APIResponse plus pagination metadata. `meta` is
// additive: clients that read only `data` keep working.
type APIListResponse[T any] struct {
	Success bool     `json:"success"`
	Data    []T      `json:"data"`
	Meta    PageMeta `json:"meta"`
}

type APIErrorResponse struct {
	Success bool     `json:"success"`
	Error   []string `json:"error"`
	// RequestID helps support find the request in logs.
	RequestID string `json:"request_id,omitempty"`
}
