-- +goose Up
CREATE TABLE reserved_issues (
    id             uuid   PRIMARY KEY,
    reservation_id uuid   NOT NULL REFERENCES reservations (id),
    quantity       bigint NOT NULL CHECK (quantity > 0)
);

-- +goose Down
DROP TABLE reserved_issues;
