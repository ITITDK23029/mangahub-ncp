package handlers

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"manga-hub/app/cache"
	"manga-hub/app/db"
	"manga-hub/app/views/manga"
	"manga-hub/plugins/auth"

	"github.com/anthdm/superkit/kit"
	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func HandleMangaIndex(kit *kit.Kit) error {
	q := kit.Request.URL.Query().Get("q")
	var list []db.Manga
	if q == "" && cache.Get("manga:list", &list) {
		return kit.Render(manga.Index(list))
	}
	tx := db.Get().Order("title")
	if q != "" {
		like := "%" + q + "%"
		tx = tx.Where("title LIKE ? OR author LIKE ?", like, like)
	}
	if err := tx.Find(&list).Error; err != nil {
		return err
	}
	if q == "" {
		cache.Set("manga:list", list, 5*time.Minute)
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

func currentUserID(kit *kit.Kit) (uint, error) {
	a, ok := kit.Auth().(auth.Auth)
	if !ok || !a.Check() || a.UserID == 0 {
		return 0, errors.New("authenticated user is unavailable")
	}
	return a.UserID, nil
}

func parseMangaID(kit *kit.Kit) (uint, bool) {
	id, err := strconv.Atoi(chi.URLParam(kit.Request, "id"))
	return uint(id), err == nil && id > 0
}

func HandleMangaSave(kit *kit.Kit) error {
	id, ok := parseMangaID(kit)
	if !ok {
		return kit.Text(http.StatusBadRequest, "invalid manga ID")
	}
	userID, err := currentUserID(kit)
	if err != nil {
		return err
	}

	var item db.Manga
	if err := db.Get().First(&item, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kit.Text(http.StatusNotFound, "manga not found")
		}
		return err
	}

	row := db.ReadingList{UserID: userID, MangaID: id, Status: "plan"}
	if err := db.Get().Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return err
	}
	return kit.Redirect(http.StatusSeeOther, "/my-list")
}

func HandleMangaRemove(kit *kit.Kit) error {
	id, ok := parseMangaID(kit)
	if !ok {
		return kit.Text(http.StatusBadRequest, "invalid manga ID")
	}
	userID, err := currentUserID(kit)
	if err != nil {
		return err
	}

	if err := db.Get().Delete(&db.ReadingList{}, "user_id = ? AND manga_id = ?", userID, id).Error; err != nil {
		return err
	}
	return kit.Redirect(http.StatusSeeOther, "/my-list")
}

func HandleMyList(kit *kit.Kit) error {
	userID, err := currentUserID(kit)
	if err != nil {
		return err
	}

	var list []db.Manga
	err = db.Get().
		Joins("JOIN reading_list ON reading_list.manga_id = manga.id").
		Where("reading_list.user_id = ?", userID).
		Order("manga.title").
		Find(&list).Error
	if err != nil {
		return err
	}
	return kit.Render(manga.MyList(list))
}
