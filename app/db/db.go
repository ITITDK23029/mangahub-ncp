package db

import (
	"database/sql"
	"log"
	"net"
	"net/url"
	"os"

	"github.com/anthdm/superkit/db"
	"github.com/joho/godotenv"

	_ "modernc.org/sqlite"

	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// By default this is a pre-configured Gorm DB instance.
// Change this type based on the database package of your likings.
var dbInstance *gorm.DB

// Get returns the instantiated DB instance.
func Get() *gorm.DB {
	return dbInstance
}

func init() {
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		log.Printf("failed to load .env: %v", err)
	}

	// Create a default *sql.DB exposed by the superkit/db package
	// based on the given configuration.
	config := db.Config{
		Driver:   os.Getenv("DB_DRIVER"),
		Name:     os.Getenv("DB_NAME"),
		Password: os.Getenv("DB_PASSWORD"),
		User:     os.Getenv("DB_USER"),
		Host:     os.Getenv("DB_HOST"),
	}
	// Based on the driver create the corresponding DB instance.
	// By default, the SuperKit boilerplate comes with a pre-configured
	// ORM called Gorm. https://gorm.io.
	//
	// You can change this to any other DB interaction tool
	// of your liking. EG:
	// - uptrace bun -> https://bun.uptrace.dev
	// - SQLC -> https://github.com/sqlc-dev/sqlc
	// - gojet -> https://github.com/go-jet/jet
	var err error
	switch config.Driver {
	case db.DriverSqlite3:
		name := config.Name
		if name == "" {
			name = "app_db"
		}
		dbinst, err := sql.Open("sqlite", name)
		if err != nil {
			log.Fatal(err)
		}
		dbInstance, err = gorm.Open(sqlite.New(sqlite.Config{
			Conn: dbinst,
		}))
	case "postgres":
		port := os.Getenv("DB_PORT")
		if port == "" {
			port = "5432"
		}
		sslmode := os.Getenv("DB_SSLMODE")
		if sslmode == "" {
			sslmode = "disable"
		}
		dsn := url.URL{
			Scheme: "postgres",
			User:   url.UserPassword(config.User, config.Password),
			Host:   net.JoinHostPort(config.Host, port),
			Path:   "/" + config.Name,
		}
		query := dsn.Query()
		query.Set("sslmode", sslmode)
		dsn.RawQuery = query.Encode()
		dbInstance, err = gorm.Open(postgres.Open(dsn.String()), &gorm.Config{})
	default:
		log.Fatal("invalid driver:", config.Driver)
	}
	if err != nil {
		log.Fatal(err)
	}
}
