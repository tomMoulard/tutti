-- +goose Up
-- The user can have many accounts on one network. The address is empty for a
-- simulated network, and for an old account until the hub reads its login.
ALTER TABLE account ADD COLUMN address text NOT NULL DEFAULT '';
ALTER TABLE account DROP CONSTRAINT account_owner_id_network_key;
ALTER TABLE account ADD UNIQUE (owner_id, network, address);
ALTER TABLE call ADD COLUMN account_id text REFERENCES account (id);

-- +goose Down
ALTER TABLE call DROP COLUMN account_id;
ALTER TABLE account DROP CONSTRAINT account_owner_id_network_address_key;
ALTER TABLE account DROP COLUMN address;
ALTER TABLE account ADD UNIQUE (owner_id, network);
