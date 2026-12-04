-- +goose Up
CREATE TABLE reading_list (
  user_id INTEGER NOT NULL,
  manga_id INTEGER NOT NULL,
  status TEXT NOT NULL DEFAULT 'plan',
  PRIMARY KEY (user_id, manga_id)
);

-- +goose Down
DROP TABLE reading_list;
