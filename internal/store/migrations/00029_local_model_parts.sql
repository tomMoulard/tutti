-- +goose Up
-- The files of each model that a download started. Ollama keeps the files of a
-- download that stopped, and does not tell which model they belong to.
CREATE TABLE local_model_part (
    owner_id text NOT NULL REFERENCES owner (id),
    local_model_id text NOT NULL,
    digest text NOT NULL,
    PRIMARY KEY (owner_id, local_model_id, digest)
);

-- +goose Down
DROP TABLE local_model_part;
