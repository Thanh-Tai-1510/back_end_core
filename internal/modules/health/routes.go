package health

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type Module struct{}

func New() *Module {
	return &Module{}
}

// Viết thân hàm RegisterRoutes cho module health.
// Chữ ký phải GIỐNG HỆT bản khai báo trong interface ở server.go.
func (m *Module) RegisterRoutes(r *gin.RouterGroup) {
	r.GET("/health", m.check)
}

// check godoc
// @Summary  Kiểm tra server còn sống
// @Tags     health
// @Produce  json
// @Success  200  {object}  map[string]string
// @Router   /health [get]
func (m *Module) check(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
