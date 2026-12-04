-- +goose Up
CREATE TABLE manga (
    id BIGSERIAL PRIMARY KEY,
    mangadex_id TEXT UNIQUE,
    title TEXT NOT NULL,
    author TEXT,
    description TEXT,
    cover_url TEXT
);

INSERT INTO manga (title, author, description) VALUES
    ('One Piece', 'Eiichiro Oda', 'Pirates search for the ultimate treasure.'),
    ('Naruto', 'Masashi Kishimoto', 'A young ninja dreams of becoming Hokage.'),
    ('Berserk', 'Kentaro Miura', 'A lone mercenary fights a dark fate.');

-- +goose Down
DROP TABLE manga;
