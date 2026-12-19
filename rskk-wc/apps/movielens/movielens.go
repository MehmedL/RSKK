package movielens

import (
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"

	"rskk-wc/mr"
)

func readCSV(filename, contents string) [][]string {
	r := csv.NewReader(strings.NewReader(contents))
	r.FieldsPerRecord = -1 // пропускаме проверката на хедъра
	records, err := r.ReadAll()
	if err != nil {
		panic(fmt.Sprintf("%s: %v", filename, err))
	}
	return records
}

// Извлича movieId и rating от .csv файла
func rating(rec []string) (movieID string, value float64, ok bool) {
	if len(rec) != 4 {
		return "", 0, false
	}
	v, err := strconv.ParseFloat(rec[2], 64)
	if err != nil {
		return "", 0, false // header: "rating" is not a number
	}
	return rec[1], v, true
}

// Задача 1
type Ratings struct{}

func (Ratings) Map(filename, contents string) []mr.KeyValue {
	var kvs []mr.KeyValue

	//TODO

	return kvs
}

func (Ratings) Reduce(_ string, values []string) string {
	sum := 0.0

	//ТОДО

	return fmt.Sprintf("%.2f %d", sum/float64(len(values)), len(values))
}

// Задача 2
type Movies struct{}

func (Movies) Map(filename, contents string) []mr.KeyValue {
	var kvs []mr.KeyValue

	//TODO

	return kvs
}

func (Movies) Reduce(_ string, values []string) string {
	genreAndTitle := "\t" // празно име и жанрове (има такива)
	count, sum := 0, 0.0
	avg := "-"

	// TODO

	return fmt.Sprintf("%d\t%s\t%s\t%s", count, strconv.FormatFloat(sum, 'f', -1, 64), avg, genreAndTitle)
}
