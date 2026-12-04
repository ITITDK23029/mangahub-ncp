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

type ReadingList struct {
	UserID  uint   `gorm:"primaryKey"`
	MangaID uint   `gorm:"primaryKey"`
	Status  string
}

func (ReadingList) TableName() string { return "reading_list" }
