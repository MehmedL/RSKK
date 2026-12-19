package main

import (
	"database/sql"
	"log"
	"net/http"

	_ "github.com/mattn/go-sqlite3"
)

var db *sql.DB

func main() {
	port := getenv("PORT", "9080")
	dbPath := getenv("DB_PATH", "./catalog.db")

	var err error
	// SQLite не проверява foreign key ограниченията по подразбиране;
	// _foreign_keys=on ги включва за всички връзки.
	db, err = sql.Open("sqlite3", dbPath+"?_foreign_keys=on")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if err := initDB(); err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	registerCategoryRoutes(mux)
	registerProductRoutes(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	log.Printf("Catalog listening on :%s (db: %s)", port, dbPath)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

// initDB създава схемата и вмъква началните данни САМО ако таблиците още
// не съществуват. Рестартът на приложението никога не дублира началните
// редове, а потребител, изтрил всички данни, не ги получава обратно при
// рестарт. Всичко е в една транзакция: или се създава цялата схема с
// данните, или нищо.
func initDB() error {
	var exists int
	err := db.QueryRow(
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'categories'",
	).Scan(&exists)
	if err != nil {
		return err
	}
	if exists == 1 {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() // не прави нищо след успешен Commit

	statements := []string{
		`CREATE TABLE categories (
			id   INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE
		)`,
		`CREATE TABLE products (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			name        TEXT    NOT NULL,
			price       REAL    NOT NULL,
			category_id INTEGER NOT NULL REFERENCES categories(id)
		)`,
		`INSERT INTO categories (name) VALUES ('Electronics'), ('Books'), ('Clothing')`,
		`INSERT INTO products (name, price, category_id) VALUES
			('Laptop', 999.99, 1), ('Book', 19.99, 2), ('T-Shirt', 29.99, 3)`,
	}
	for _, s := range statements {
		if _, err := tx.Exec(s); err != nil {
			return err
		}
	}

	log.Println("Database initialised with seed data")
	return tx.Commit()
}
