package main

import (
	"fmt"
	"os"

	"github.com/Thanh-Tai-1510/back_end_core/internal/modules/health"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/config"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/logger"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/server"
)

// @title        back_end_core API
// @version      1.0
// @description  REST API for FN_SASS
// @BasePath     /api/v1
func main() {
	cfg, err := config.Load()

	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	l := logger.New(cfg.App.IsProd())

	srv := server.New(cfg, health.New())

	l.Info("server started", "port", cfg.App.HTTPPort)
	err = srv.ListenAndServe()

	if err != nil {
		l.Error("server stopped with error", "err", err)
		os.Exit(1)
	}
}
