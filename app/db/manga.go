package db

type Manga struct {
	ID          int
	MangadexID  string
	Title       string
	Author      string
	Description string
	CoverURL    string
}

func (Manga) TableName() string { return "manga" }
