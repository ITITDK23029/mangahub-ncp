package shared

import (
	"database/sql"
	_ "github.com/mattn/go-sqlite3"
	"os"
)

func Env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

var HTTP = Env("HTTP_ADDR", "127.0.0.1:8080")
var TCP = Env("TCP_ADDR", "127.0.0.1:9090")
var UDP = Env("UDP_ADDR", "127.0.0.1:9091")
var RPC = Env("RPC_ADDR", "127.0.0.1:9092")

func DB(file, schema string) *sql.DB {
	d, e := sql.Open("sqlite3", file+"?_foreign_keys=on&_busy_timeout=3000")
	Must(e)
	d.SetMaxOpenConns(1)
	_, e = d.Exec(schema)
	Must(e)
	return d
}
func Must(e error) {
	if e != nil {
		panic(e)
	}
}

type Event struct {
	Type    string `json:"type"`
	Token   string `json:"token,omitempty"`
	ID      string `json:"manga_id,omitempty"`
	Chapter int    `json:"chapter"`
	Version int    `json:"version,omitempty"`
	Status  string `json:"status,omitempty"`
	Room    string `json:"room,omitempty"`
	Text    string `json:"text,omitempty"`
	User    string `json:"user,omitempty"`
}
