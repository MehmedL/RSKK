// RESTful приложен интерфейс върху категории
//
//	GET    /categories          -> 200 + JSON масив (никога null)
//	GET    /categories?name=X   -> 200 + филтриран масив (филтрите са query параметри)
//	POST   /categories          -> 201 + Location хедър + създадения обект
//	GET    /categories/{id}     -> 200 | 400 невалидно id | 404 не е намерена
//	PUT    /categories/{id}     -> 200 | 400 | 404 | 409 | 422
//	DELETE /categories/{id}     -> 204 (без тяло) | 400 | 404 | 409 има продукти
//
// Всеки друг метод по тези пътища автоматично връща 405 Method Not Allowed
package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type Category struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func registerCategoryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /categories", listCategories)
	mux.HandleFunc("POST /categories", createCategory)
	mux.HandleFunc("GET /categories/{id}", getCategory)
	mux.HandleFunc("PUT /categories/{id}", updateCategory)
	mux.HandleFunc("DELETE /categories/{id}", deleteCategory)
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
	// Базата не позволява изтриване на категория, към която сочат продукти.
	// Състоянието на ресурса спира на заявката -> 409 Conflict.
	if isForeignKeyViolation(err) {
		writeError(w, http.StatusConflict, "category still has products")
		return
	} else if err != nil {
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
