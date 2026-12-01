package server

import (
	"net/http"
	"time"

	_ "github.com/Thanh-Tai-1510/back_end_core/docs"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

type Module interface {
	RegisterRoutes(r *gin.RouterGroup)
}

func New(cfg *config.Config, modules ...Module) *http.Server {
	if cfg.App.Env == "prod" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(gin.Recovery())

	if cfg.App.Env != "prod" {
		r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	}

	api := r.Group("/api/v1")

	for _, m := range modules {
		m.RegisterRoutes(api)
	}

	return &http.Server{
		Addr:              ":" + cfg.App.HTTPPort,
		Handler:           r,
		ReadHeaderTimeout: 5 * time.Second,
	}
}
