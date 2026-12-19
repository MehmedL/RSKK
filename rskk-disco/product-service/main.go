// RESTful приложен интерфейс върху продукти
//
//	GET    /products                 -> 200 + JSON масив
//	GET    /products?category_id=N   -> 200 + филтриран масив
//	POST   /products                 -> 201 + Location
//	GET    /products/{id}            -> 200 | 400 | 404
//	PUT    /products/{id}            -> 200 | 400 | 404 | 422  (пълна замяна)
//	PATCH  /products/{id}            -> 200 | 400 | 404 | 422  (частична промяна)
//	DELETE /products/{id}            -> 204 | 400 | 404
//
// Всеки друг метод по тези пътища автоматично връща 405 Method Not Allowed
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

	_ "github.com/mattn/go-sqlite3"
)

type Product struct {
	ID         int     `json:"id"`
	Name       string  `json:"name"`
	Price      float64 `json:"price"`
	CategoryID int     `json:"category_id"`
}

// ProductPatch (за "закърпване" на подукти) - използва указатели, за да се
// позволят празни ст-ти за полето които не искаме да променим
type ProductPatch struct {
	Name       *string  `json:"name"`
	Price      *float64 `json:"price"`
	CategoryID *int     `json:"category_id"`
}

var (
	db *sql.DB
	// Логическо име, а не адрес: discovery.Transport го превръща в адрес на
	// здрав екземпляр от Consul при всяка заявка.
	categoryServiceURL = "http://category-service"
	httpClient         *http.Client
)

func main() {
	dbPath := getenv("DB_PATH", "./products.db")

	httpClient = &http.Client{
		Timeout:   2 * time.Second,
		Transport: &discovery.Transport{Resolver: discovery.NewResolver(), Retries: 2},
	}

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
	mux.HandleFunc("GET /products", listProducts)
	mux.HandleFunc("POST /products", createProduct)
	mux.HandleFunc("GET /products/{id}", getProduct)
	mux.HandleFunc("PUT /products/{id}", replaceProduct)
	mux.HandleFunc("PATCH /products/{id}", patchProduct)
	mux.HandleFunc("DELETE /products/{id}", deleteProduct)

	log.Printf("Product service db: %s", dbPath)
	if err := discovery.Serve(discovery.ServeOptions{
		Name:        "product-service",
		DefaultPort: "9081",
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
		"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'products'",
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
	defer tx.Rollback()

	if _, err := tx.Exec(`CREATE TABLE products (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		name        TEXT    NOT NULL,
		price       REAL    NOT NULL,
		category_id INTEGER NOT NULL
	)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO products (name, price, category_id) VALUES
		('Laptop', 999.99, 1), ('Book', 19.99, 2), ('T-Shirt', 29.99, 3)`); err != nil {
		return err
	}

	log.Println("Database initialised with seed data")
	return tx.Commit()
}

func listProducts(w http.ResponseWriter, r *http.Request) {
	query := "SELECT id, name, price, category_id FROM products"
	var args []any

	if cat := r.URL.Query().Get("category_id"); cat != "" {
		categoryID, err := strconv.Atoi(cat)
		if err != nil {
			writeError(w, http.StatusBadRequest, "category_id must be an integer")
			return
		}
		query += " WHERE category_id = ?"
		args = append(args, categoryID)
	}
	query += " ORDER BY id"

	rows, err := db.Query(query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	products := []Product{}
	for rows.Next() {
		var p Product
		if err := rows.Scan(&p.ID, &p.Name, &p.Price, &p.CategoryID); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		products = append(products, p)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, products)
}

func getProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	p, err := findProduct(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "product not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, p)
}

func createProduct(w http.ResponseWriter, r *http.Request) {
	var p Product
	if !decodeJSON(w, r, &p) {
		return
	}
	if !validateProduct(w, &p) || !checkCategoryExists(w, r, p.CategoryID) {
		return
	}

	result, err := db.Exec("INSERT INTO products (name, price, category_id) VALUES (?, ?, ?)",
		p.Name, p.Price, p.CategoryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	id, _ := result.LastInsertId()
	p.ID = int(id)

	w.Header().Set("Location", fmt.Sprintf("/products/%d", p.ID))
	writeJSON(w, http.StatusCreated, p)
}

// replaceProduct реализира PUT: клиентът изпраща ЦЕЛИЯ ресурс.
func replaceProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	var p Product
	if !decodeJSON(w, r, &p) {
		return
	}
	if !validateProduct(w, &p) || !checkCategoryExists(w, r, p.CategoryID) {
		return
	}

	result, err := db.Exec("UPDATE products SET name = ?, price = ?, category_id = ? WHERE id = ?",
		p.Name, p.Price, p.CategoryID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if n, _ := result.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}

	p.ID = id
	writeJSON(w, http.StatusOK, p)
}

// patchProduct реализира PATCH: променят се само полетата, налични в тялото.
func patchProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	var patch ProductPatch
	if !decodeJSON(w, r, &patch) {
		return
	}

	p, err := findProduct(id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "product not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if patch.Name != nil {
		p.Name = *patch.Name
	}
	if patch.Price != nil {
		p.Price = *patch.Price
	}
	if patch.CategoryID != nil {
		p.CategoryID = *patch.CategoryID
	}
	if !validateProduct(w, &p) || !checkCategoryExists(w, r, p.CategoryID) {
		return
	}

	_, err = db.Exec("UPDATE products SET name = ?, price = ?, category_id = ? WHERE id = ?",
		p.Name, p.Price, p.CategoryID, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, p)
}

func deleteProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	result, err := db.Exec("DELETE FROM products WHERE id = ?", id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if n, _ := result.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// checkCategoryExists проверява в category-service дали категорията съществува
func checkCategoryExists(w http.ResponseWriter, r *http.Request, categoryID int) bool {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet,
		fmt.Sprintf("%s/categories/%d", categoryServiceURL, categoryID), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return false
	}
	// Препращаме request id, за да проследим извикванията
	req.Header.Set("X-Request-ID", r.Header.Get("X-Request-ID"))

	resp, err := httpClient.Do(req)
	if err != nil {
		// Мрежова грешка или таймаут
		writeError(w, http.StatusServiceUnavailable, "category service unavailable")
		return false
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		return true
	case http.StatusNotFound:
		writeError(w, http.StatusUnprocessableEntity, fmt.Sprintf("category %d does not exist", categoryID))
	default:
		writeError(w, http.StatusBadGateway, fmt.Sprintf("category service returned %d", resp.StatusCode))
	}
	return false
}

func findProduct(id int) (Product, error) {
	var p Product
	err := db.QueryRow("SELECT id, name, price, category_id FROM products WHERE id = ?", id).
		Scan(&p.ID, &p.Name, &p.Price, &p.CategoryID)
	return p, err
}

func validateProduct(w http.ResponseWriter, p *Product) bool {
	p.Name = strings.TrimSpace(p.Name)
	switch {
	case p.Name == "":
		writeError(w, http.StatusUnprocessableEntity, "name is required")
	case p.Price < 0:
		writeError(w, http.StatusUnprocessableEntity, "price must be >= 0")
	case p.CategoryID <= 0:
		writeError(w, http.StatusUnprocessableEntity, "category_id must be a positive integer")
	default:
		return true
	}
	return false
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
