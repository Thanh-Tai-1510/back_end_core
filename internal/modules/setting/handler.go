package setting

import (
	"context"

	"github.com/Thanh-Tai-1510/back_end_core/internal/platform/httpx"
)

// handler only does HTTP: take the bound input → call service → wrap the response.
// huma has already validated every field against the struct tags in dto.go.
type handler struct {
	svc *service
}

type listInput struct {
	httpx.PageQuery
}

func (h *handler) list(ctx context.Context, in *listInput) (*httpx.Response[httpx.PageResult[settingResponse]], error) {
	items, total, err := h.svc.list(ctx, in.PageSize, in.Offset())
	if err != nil {
		return nil, err
	}
	return httpx.OK(httpx.NewPageResult(items, in.PageQuery, total)), nil
}

func (h *handler) get(ctx context.Context, in *keyPath) (*httpx.Response[settingResponse], error) {
	res, err := h.svc.get(ctx, in.Key)
	if err != nil {
		return nil, err
	}
	return httpx.OK(res), nil
}

type createInput struct {
	Body createSettingRequest
}

func (h *handler) create(ctx context.Context, in *createInput) (*httpx.Response[settingResponse], error) {
	res, err := h.svc.create(ctx, in.Body)
	if err != nil {
		return nil, err
	}
	return httpx.OK(res), nil
}

type updateInput struct {
	keyPath
	Body updateSettingRequest
}

func (h *handler) update(ctx context.Context, in *updateInput) (*httpx.Response[settingResponse], error) {
	res, err := h.svc.update(ctx, in.Key, in.Body)
	if err != nil {
		return nil, err
	}
	return httpx.OK(res), nil
}

func (h *handler) delete(ctx context.Context, in *keyPath) (*httpx.Response[deleteSettingResponse], error) {
	if err := h.svc.delete(ctx, in.Key); err != nil {
		return nil, err
	}
	return httpx.OK(deleteSettingResponse{Key: in.Key}), nil
}
