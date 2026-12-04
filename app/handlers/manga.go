package handlers

import (
	"manga-hub/app/db"
	"manga-hub/app/views/manga"

	"github.com/anthdm/superkit/kit"
	"github.com/go-chi/chi/v5"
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
func HandleMangaShow(kit *kit.Kit) error {
	var m db.Manga
	if err := db.Get().First(&m, chi.URLParam(kit.Request, "id")).Error; err != nil {
		return kit.Redirect(302, "/manga")
	}
	return kit.Render(manga.Show(m))
}
