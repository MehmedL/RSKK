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
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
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

func registerProductRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /products", listProducts)
	mux.HandleFunc("POST /products", createProduct)
	mux.HandleFunc("GET /products/{id}", getProduct)
	mux.HandleFunc("PUT /products/{id}", replaceProduct)
	mux.HandleFunc("PATCH /products/{id}", patchProduct)
	mux.HandleFunc("DELETE /products/{id}", deleteProduct)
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
	if !validateProduct(w, &p) {
		return
	}

	result, err := db.Exec("INSERT INTO products (name, price, category_id) VALUES (?, ?, ?)",
		p.Name, p.Price, p.CategoryID)
	if !handleWriteError(w, err) {
		return
	}

	id, _ := result.LastInsertId()
	p.ID = int(id)

	w.Header().Set("Location", fmt.Sprintf("/products/%d", p.ID))
	writeJSON(w, http.StatusCreated, p)
}

// replaceProduct реализира PUT: клиентът изпраща ЦЕЛИЯ продукт.
func replaceProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	var p Product
	if !decodeJSON(w, r, &p) {
		return
	}
	if !validateProduct(w, &p) {
		return
	}

	result, err := db.Exec("UPDATE products SET name = ?, price = ?, category_id = ? WHERE id = ?",
		p.Name, p.Price, p.CategoryID, id)
	if !handleWriteError(w, err) {
		return
	}

	if n, _ := result.RowsAffected(); n == 0 {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}

	p.ID = id
	writeJSON(w, http.StatusOK, p)
}

// patchProduct реализира PATCH("кръпка"): променят се само полетата, налични в тялото.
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
	if !validateProduct(w, &p) {
		return
	}

	_, err = db.Exec("UPDATE products SET name = ?, price = ?, category_id = ? WHERE id = ?",
		p.Name, p.Price, p.CategoryID, id)
	if !handleWriteError(w, err) {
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

func findProduct(id int) (Product, error) {
	var p Product
	err := db.QueryRow("SELECT id, name, price, category_id FROM products WHERE id = ?", id).
		Scan(&p.ID, &p.Name, &p.Price, &p.CategoryID)
	return p, err
}

// handleWriteError превръща грешка от INSERT/UPDATE в HTTP отговор.
// Несъществуваща категория нарушава FOREIGN KEY ограничението връща статус 422.
func handleWriteError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return true
	case isForeignKeyViolation(err):
		writeError(w, http.StatusUnprocessableEntity, "category does not exist")
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
	return false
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
