package handlers

import (
	"manga-hub/app/db"
	"manga-hub/app/views/manga"

	"github.com/anthdm/superkit/kit"
)

func HandleMangaIndex(kit *kit.Kit) error {
	q := kit.Request.URL.Query().Get("q")
	var list []db.Manga
	tx := db.Get().Order("title")
	if q != "" {
		like := "%" + q + "%"
		tx = tx.Where("title LIKE ? OR author LIKE ?", like, like)
	}
	if err := tx.Find(&list).Error; err != nil {
		return err
	}
	return kit.Render(manga.Index(list))
}
