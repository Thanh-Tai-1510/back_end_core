package setting

import "time"

// settingResponse is the API shape of a setting. Changing it changes the contract
// with clients: regenerate the OpenAPI document in the same PR (rule GO10).
type settingResponse struct {
	Key         string    `json:"key" example:"site_name"`
	Value       string    `json:"value" example:"FN_SASS"`
	Description string    `json:"description" example:"Display name of the system"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Keys follow ^[a-z0-9][a-z0-9_.-]*$ (lowercase letters, digits, '_', '.', '-', starting
// with a letter or digit), so they are URL-safe and unambiguous. Struct tags must be
// literals, so the pattern is repeated in each tag below.

// createSettingRequest is the body of POST /settings.
type createSettingRequest struct {
	Key         string `json:"key" maxLength:"100" pattern:"^[a-z0-9][a-z0-9_.-]*$" example:"site_name"`
	Value       string `json:"value" minLength:"1" maxLength:"10000" example:"FN_SASS"`
	Description string `json:"description,omitempty" maxLength:"500" example:"Display name of the system"`
}

// updateSettingRequest is the body of PUT /settings/{key}.
// PUT is a full replace: an omitted description becomes "".
type updateSettingRequest struct {
	Value       string `json:"value" minLength:"1" maxLength:"10000" example:"FN_SASS v2"`
	Description string `json:"description,omitempty" maxLength:"500" example:"Display name of the system"`
}

// keyPath binds the {key} path parameter, with the same rule as createSettingRequest.Key.
type keyPath struct {
	Key string `path:"key" maxLength:"100" pattern:"^[a-z0-9][a-z0-9_.-]*$" example:"site_name"`
}

// deleteSettingResponse confirms which key was deleted, keeping the {"data": ...} shape.
type deleteSettingResponse struct {
	Key string `json:"key" example:"site_name"`
}
