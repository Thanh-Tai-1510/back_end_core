// Package setting manages app-wide key/value settings stored in the settings table.
//
// It is also the reference module of this template: it shows the full
// model → repository → service → dto → handler → routes layout. A project that
// does not need runtime settings can delete this folder, its migration and the
// setting.New line in main.go; nothing else depends on it.
package setting

import (
	"net/http"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/auth"
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/storage"
	"github.com/danielgtaylor/huma/v2"
	"github.com/riverqueue/river"
)

// Permissions of this module. They are part of the role configuration, so never rename one.
const (
	PermRead  = "settings.read"
	PermWrite = "settings.write"
)

// Module serves the /settings endpoints.
type Module struct {
	h     *handler
	files storage.Storage
}

// New creates the settings module from the shared dependencies.
// This is the only place the module's layers are wired together.
func New(deps platform.Deps) *Module {
	svc := &service{db: deps.DB, jobs: deps.Jobs}
	return &Module{h: &handler{svc: svc}, files: deps.Files}
}

// RegisterWorkers adds the module's job kinds to the worker process.
func (m *Module) RegisterWorkers(w *river.Workers) {
	river.AddWorker(w, &exportWorker{svc: m.h.svc, files: m.files})
}

// RegisterRoutes mounts the module's operations under /settings.
// Every operation declares who may call it (rule GO5).
func (m *Module) RegisterRoutes(api huma.API) {
	tags := []string{"settings"}

	huma.Register(api, huma.Operation{
		OperationID: "list-settings", Method: http.MethodGet, Path: "/settings",
		Summary: "List settings", Tags: tags, Metadata: auth.Require(PermRead),
	}, m.h.list)

	huma.Register(api, huma.Operation{
		OperationID: "get-setting", Method: http.MethodGet, Path: "/settings/{key}",
		Summary: "Get one setting by key", Tags: tags, Metadata: auth.Require(PermRead),
		Errors: []int{http.StatusNotFound},
	}, m.h.get)

	huma.Register(api, huma.Operation{
		OperationID: "create-setting", Method: http.MethodPost, Path: "/settings",
		Summary: "Create a setting", Tags: tags, Metadata: auth.Require(PermWrite),
		DefaultStatus: http.StatusCreated, Errors: []int{http.StatusConflict},
	}, m.h.create)

	huma.Register(api, huma.Operation{
		OperationID: "update-setting", Method: http.MethodPut, Path: "/settings/{key}",
		Summary: "Replace a setting's value and description", Tags: tags, Metadata: auth.Require(PermWrite),
		Errors: []int{http.StatusNotFound},
	}, m.h.update)

	huma.Register(api, huma.Operation{
		OperationID: "export-settings", Method: http.MethodPost, Path: "/settings/export",
		Summary: "Export all settings to a file (background job)", Tags: tags, Metadata: auth.Require(PermRead),
		DefaultStatus: http.StatusAccepted,
	}, m.h.export)

	huma.Register(api, huma.Operation{
		OperationID: "delete-setting", Method: http.MethodDelete, Path: "/settings/{key}",
		Summary: "Delete a setting", Tags: tags, Metadata: auth.Require(PermWrite),
		Errors: []int{http.StatusNotFound},
	}, m.h.delete)
}
