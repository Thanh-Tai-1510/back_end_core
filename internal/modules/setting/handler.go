package setting

import (
	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
	"github.com/gin-gonic/gin"
)

// handler only does HTTP: bind input → call service → write response.
type handler struct {
	svc *service
}

// list godoc
// @Summary  List settings
// @Tags     settings
// @Produce  json
// @Param    page       query  int  false  "Page number (default 1)"
// @Param    page_size  query  int  false  "Items per page (default 20, max 100)"
// @Success  200  {object}  object{data=object{items=[]settingResponse,page=int,page_size=int,total=int}}
// @Router   /settings [get]
func (h *handler) list(c *gin.Context) {
	q, err := httpx.BindPage(c)
	if err != nil {
		httpx.Error(c, err)
		return
	}

	items, total, err := h.svc.list(c.Request.Context(), q.PageSize, q.Offset())
	if err != nil {
		httpx.Error(c, err)
		return
	}
	httpx.OK(c, httpx.NewPageResult(items, q, total))
}

// get godoc
// @Summary  Get one setting by key
// @Tags     settings
// @Produce  json
// @Param    key  path  string  true  "Setting key"
// @Success  200  {object}  object{data=settingResponse}
// @Router   /settings/{key} [get]
func (h *handler) get(c *gin.Context) {
	var uri settingKeyURI
	if err := httpx.BindURI(c, &uri); err != nil {
		httpx.Error(c, err)
		return
	}

	res, err := h.svc.get(c.Request.Context(), uri.Key)
	if err != nil {
		httpx.Error(c, err)
		return
	}
	httpx.OK(c, res)
}

// create godoc
// @Summary  Create a setting
// @Tags     settings
// @Accept   json
// @Produce  json
// @Param    body  body  createSettingRequest  true  "New setting"
// @Success  201  {object}  object{data=settingResponse}
// @Router   /settings [post]
func (h *handler) create(c *gin.Context) {
	var req createSettingRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		httpx.Error(c, err)
		return
	}

	res, err := h.svc.create(c.Request.Context(), req)
	if err != nil {
		httpx.Error(c, err)
		return
	}
	httpx.Created(c, res)
}

// update godoc
// @Summary  Replace a setting's value and description
// @Tags     settings
// @Accept   json
// @Produce  json
// @Param    key   path  string                true  "Setting key"
// @Param    body  body  updateSettingRequest  true  "New value"
// @Success  200  {object}  object{data=settingResponse}
// @Router   /settings/{key} [put]
func (h *handler) update(c *gin.Context) {
	var uri settingKeyURI
	if err := httpx.BindURI(c, &uri); err != nil {
		httpx.Error(c, err)
		return
	}
	var req updateSettingRequest
	if err := httpx.BindJSON(c, &req); err != nil {
		httpx.Error(c, err)
		return
	}

	res, err := h.svc.update(c.Request.Context(), uri.Key, req)
	if err != nil {
		httpx.Error(c, err)
		return
	}
	httpx.OK(c, res)
}

// delete godoc
// @Summary  Delete a setting
// @Tags     settings
// @Produce  json
// @Param    key  path  string  true  "Setting key"
// @Success  200  {object}  object{data=deleteSettingResponse}
// @Router   /settings/{key} [delete]
func (h *handler) delete(c *gin.Context) {
	var uri settingKeyURI
	if err := httpx.BindURI(c, &uri); err != nil {
		httpx.Error(c, err)
		return
	}

	if err := h.svc.delete(c.Request.Context(), uri.Key); err != nil {
		httpx.Error(c, err)
		return
	}
	httpx.OK(c, deleteSettingResponse{Key: uri.Key})
}
