// RESTful приложен интерфейс върху категории
//
//	GET    /categories          -> 200 + JSON масив (никога null)
//	GET    /categories?name=X   -> 200 + филтриран масив (филтрите са query параметри)
//	POST   /categories          -> 201 + Location хедър + създадения обект
//	GET    /categories/{id}     -> 200 | 400 невалидно id | 404 не е намерена
//	PUT    /categories/{id}     -> 200 | 400 | 404 | 409 | 422
//	DELETE /categories/{id}     -> 204 (без тяло) | 400 | 404
//
// Всеки друг метод по тези пътища автоматично връща 405 Method Not Allowed
// (ServeMux в Go 1.22+ прави това сам, когато шаблоните съдържат метод).
package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"discovery"

	"github.com/mattn/go-sqlite3"
)

type Category struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

var db *sql.DB

func main() {
	// Услугата има собствена БД
	dbPath := getenv("DB_PATH", "./categories.db")

	var err error
	// busy_timeout: няколко екземпляра на услугата делят един файл с БД.
	db, err = sql.Open("sqlite3", dbPath+"?_busy_timeout=5000")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if err := initDB(); err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /categories", listCategories)
	mux.HandleFunc("POST /categories", createCategory)
	mux.HandleFunc("GET /categories/{id}", getCategory)
	mux.HandleFunc("PUT /categories/{id}", updateCategory)
	mux.HandleFunc("DELETE /categories/{id}", deleteCategory)

	log.Printf("Category service db: %s", dbPath)
	if err := discovery.Serve(discovery.ServeOptions{
		Name:        "category-service",
		DefaultPort: "9082",
		Handler:     logRequests(mux),
		Health:      db.PingContext, // GET /healthz проверява и БД
	}); err != nil {
		log.Fatal(err)
	}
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

	if _, err := tx.Exec(`CREATE TABLE categories (
		id   INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL UNIQUE
	)`); err != nil {
		return err
	}
	if _, err := tx.Exec(
		"INSERT INTO categories (name) VALUES ('Electronics'), ('Books'), ('Clothing')",
	); err != nil {
		return err
	}

	log.Println("Database initialised with seed data")
	return tx.Commit()
}

func listCategories(w http.ResponseWriter, r *http.Request) {
	query := "SELECT id, name FROM categories"
	var args []any

	// Филтрирането става с query параметри, а не с допълнителни сегменти
	// в URI на ересурса като /categories/name/Books
	if name := r.URL.Query().Get("name"); name != "" {
		query += " WHERE name = ?"
		args = append(args, name)
	}
	query += " ORDER BY id"

	rows, err := db.Query(query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	// Създаване като празен slice, за да може празен резултат да се представи
	// като [], а не като null.
	categories := []Category{}
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		categories = append(categories, c)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, categories)
}

func getCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	var c Category
	err := db.QueryRow("SELECT id, name FROM categories WHERE id = ?", id).Scan(&c.ID, &c.Name)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "category not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, c)
}

func createCategory(w http.ResponseWriter, r *http.Request) {
	var c Category
	if !decodeJSON(w, r, &c) {
		return
	}
	if !validateCategory(w, &c) {
		return
	}

	result, err := db.Exec("INSERT INTO categories (name) VALUES (?)", c.Name)
	if isUniqueViolation(err) {
		writeError(w, http.StatusConflict, "category with this name already exists")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	id, _ := result.LastInsertId()
	c.ID = int(id)

	// 201 Created + Location казва на клиента къде се намира новият ресурс.
	w.Header().Set("Location", fmt.Sprintf("/categories/%d", c.ID))
	writeJSON(w, http.StatusCreated, c)
}

func updateCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	var c Category
	if !decodeJSON(w, r, &c) {
		return
	}
	if !validateCategory(w, &c) {
		return
	}

	result, err := db.Exec("UPDATE categories SET name = ? WHERE id = ?", c.Name, id)
	if isUniqueViolation(err) {
		writeError(w, http.StatusConflict, "category with this name already exists")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if n, _ := result.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "category not found")
		return
	}

	// id от URL-а има предимство пред id в тялото.
	c.ID = id
	writeJSON(w, http.StatusOK, c)
}

func deleteCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	result, err := db.Exec("DELETE FROM categories WHERE id = ?", id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if n, _ := result.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "category not found")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// validateCategory връща 422 Unprocessable Entity, когато JSON-ът е
// валиден, но данните в него не са грешни.
func validateCategory(w http.ResponseWriter, c *Category) bool {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "name is required")
		return false
	}
	return true
}

func isUniqueViolation(err error) bool {
	var sqliteErr sqlite3.Error
	return errors.As(err, &sqliteErr) && sqliteErr.ExtendedCode == sqlite3.ErrConstraintUnique
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// parseID чете параметъра {id} от пътя. Записва 400 Bad Request и връща ok=false, ако id не е положително цяло число.
func parseID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return 0, false
	}
	return id, true
}

// decodeJSON парсва тялото на заявката във v. Невалиден JSON или непознати полета водят до 400 Bad Request.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// writeError изпраща всяка грешка в един и същ JSON формат: {"error": "..."}. Единният формат на грешките е част от добрия API договор.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// logRequests отпечатва по един ред за всяка заявка заедно с хедъра X-Request-ID, зададен от gateway-я
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s request_id=%s (%s)",
			r.Method, r.URL.RequestURI(), r.Header.Get("X-Request-ID"), time.Since(start))
	})
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
