-- +goose Up
-- The list of the devices where a user is logged in. The token stays a secret,
-- so a device has a separate ID.
ALTER TABLE session ADD COLUMN id text NOT NULL DEFAULT gen_random_uuid()::text;
ALTER TABLE session ADD COLUMN device text NOT NULL DEFAULT '';
ALTER TABLE session ADD COLUMN seen_at timestamptz NOT NULL DEFAULT now();
UPDATE session SET seen_at = created_at;
CREATE UNIQUE INDEX session_id ON session (id);

-- NULL for a user who never logged in.
ALTER TABLE owner ADD COLUMN seen_at timestamptz;
UPDATE owner SET seen_at = (SELECT max(created_at) FROM session WHERE owner_id = owner.id);
-- NULL for a password from before this version.
ALTER TABLE owner ADD COLUMN password_at timestamptz;
-- Only the value of the first user has an effect: new people cannot sign up.
ALTER TABLE owner ADD COLUMN sign_up_closed boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE owner DROP COLUMN sign_up_closed, DROP COLUMN password_at, DROP COLUMN seen_at;
ALTER TABLE session DROP COLUMN seen_at, DROP COLUMN device, DROP COLUMN id;
