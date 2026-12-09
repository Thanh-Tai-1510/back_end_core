package setting

import "time"

// setting maps one row of the settings table.
// Unexported (rule 13): nothing outside this package should touch DB rows.
type setting struct {
	Key         string
	Value       string
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
