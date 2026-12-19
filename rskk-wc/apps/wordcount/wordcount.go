package wordcount

import (
	"strconv"

	"rskk-wc/apps/text"
	"rskk-wc/mr"
)

type App struct{}

func (App) Map(_, contents string) []mr.KeyValue {
	var kvs []mr.KeyValue
	for _, w := range text.Words(contents) {
		kvs = append(kvs, mr.KeyValue{Key: w, Value: "1"})
	}
	return kvs
}

func (App) Reduce(_ string, values []string) string {
	return strconv.Itoa(len(values))
}
