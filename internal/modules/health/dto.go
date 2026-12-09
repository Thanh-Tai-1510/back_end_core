package health

// checkResponse is the payload of GET /health ("ok") and GET /health/ready ("ready").
// It is a struct rather than a plain string so fields such as version
// can be added later without changing the response shape.
type checkResponse struct {
	Status string `json:"status" example:"ok"`
}
