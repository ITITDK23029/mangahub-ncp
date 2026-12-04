package handlers

import (
	"manga-hub/app/db"
	"manga-hub/app/views/manga"

	"github.com/anthdm/superkit/kit"
)

func HandleMangaIndex(kit *kit.Kit) error {
	var list []db.Manga
	if err := db.Get().Order("title").Find(&list).Error; err != nil {
		return err
	}
	return kit.Render(manga.Index(list))
}
