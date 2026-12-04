package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"manga-hub/app/cache"
	"manga-hub/app/db"

	"gorm.io/gorm/clause"
)

type mdResp struct {
	Data []struct {
		ID         string `json:"id"`
		Attributes struct {
			Title       map[string]string `json:"title"`
			Description map[string]string `json:"description"`
		} `json:"attributes"`
		Relationships []struct {
			Type       string `json:"type"`
			Attributes struct {
				Name     string `json:"name"`
				FileName string `json:"fileName"`
			} `json:"attributes"`
		} `json:"relationships"`
	} `json:"data"`
}

func pick(m map[string]string) string {
	if v, ok := m["en"]; ok {
		return v
	}
	for _, v := range m {
		return v
	}
	return ""
}

func get(url string) ([]byte, error) {
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "mangahub-student-project/1.0")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("status %d for %s", res.StatusCode, url)
	}
	return io.ReadAll(res.Body)
}

func main() {
	coversDir := os.Getenv("COVERS_DIR")
	if coversDir == "" {
		coversDir = "public/covers"
	}
	os.MkdirAll(coversDir, 0o755)
	for offset := 0; offset < 100; offset += 50 {
		url := fmt.Sprintf("https://api.mangadex.org/manga?limit=50&offset=%d&includes[]=cover_art&includes[]=author&order[followedCount]=desc&contentRating[]=safe&availableTranslatedLanguage[]=en", offset)
		body, err := get(url)
		if err != nil {
			log.Fatal(err)
		}
		var r mdResp
		if err := json.Unmarshal(body, &r); err != nil {
			log.Fatal(err)
		}
		for _, d := range r.Data {
			m := db.Manga{
				MangadexID:  d.ID,
				Title:       pick(d.Attributes.Title),
				Description: pick(d.Attributes.Description),
			}
			for _, rel := range d.Relationships {
				switch rel.Type {
				case "author":
					if m.Author == "" {
						m.Author = rel.Attributes.Name
					}
				case "cover_art":
					img, err := get(fmt.Sprintf("https://uploads.mangadex.org/covers/%s/%s.256.jpg", d.ID, rel.Attributes.FileName))
					time.Sleep(300 * time.Millisecond)
					if err == nil {
						path := coversDir + "/" + d.ID + ".jpg"
						if os.WriteFile(path, img, 0o644) == nil {
							m.CoverURL = "/public/covers/" + d.ID + ".jpg"
						}
					}
				}
			}
			db.Get().Clauses(clause.OnConflict{DoNothing: true}).Create(&m)
			fmt.Println("imported:", m.Title)
		}
		time.Sleep(500 * time.Millisecond)
	}
	cache.Delete("manga:list")
}
