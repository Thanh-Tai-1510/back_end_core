package setting

import "time"

// settingResponse is the API shape of a setting. Changing it changes the contract with n8n.
// Response DTOs carry no binding tags: they are written, never bound from input.
type settingResponse struct {
	Key         string    `json:"key" example:"site_name"`
	Value       string    `json:"value" example:"FN_SASS"`
	Description string    `json:"description" example:"Display name of the system"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// createSettingRequest is the body of POST /settings.
// identifier keeps key URL-safe and unambiguous: lowercase letters, digits, '_', '.', '-'.
type createSettingRequest struct {
	Key         string `json:"key" binding:"required,max=100,identifier" example:"site_name"`
	Value       string `json:"value" binding:"required,max=10000" example:"FN_SASS"`
	Description string `json:"description" binding:"max=500" example:"Display name of the system"`
}

// updateSettingRequest is the body of PUT /settings/:key.
// PUT is a full replace: an omitted description becomes "".
type updateSettingRequest struct {
	Value       string `json:"value" binding:"required,max=10000" example:"FN_SASS v2"`
	Description string `json:"description" binding:"max=500" example:"Display name of the system"`
}

// settingKeyURI binds the :key path parameter, with the same rule as createSettingRequest.Key.
type settingKeyURI struct {
	Key string `uri:"key" binding:"required,max=100,identifier"`
}

// deleteSettingResponse confirms which key was deleted, keeping the {"data": ...} shape (rule 9).
type deleteSettingResponse struct {
	Key string `json:"key" example:"site_name"`
}
