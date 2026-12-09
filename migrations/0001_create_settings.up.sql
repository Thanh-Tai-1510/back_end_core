-- settings stores app-wide key/value configuration that admins can change at runtime.
-- key is the natural identifier (used in the URL: /settings/:key), so it is the primary key.
CREATE TABLE settings (
    key         TEXT        PRIMARY KEY,
    value       TEXT        NOT NULL,
    -- NOT NULL DEFAULT '' lets Go scan into a plain string instead of *string.
    description TEXT        NOT NULL DEFAULT '',
    -- TIMESTAMPTZ stores an absolute instant: no timezone bugs between server and n8n.
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
