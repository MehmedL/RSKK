// Създава инвертиран индекс на думите и докумантите в които се срещат
package index

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"rskk-wc/apps/text"
	"rskk-wc/mr"
)

type App struct{}

func (App) Map(filename, contents string) []mr.KeyValue {
	doc := filepath.Base(filename)
	seen := map[string]bool{}
	var kvs []mr.KeyValue
	for _, w := range text.Words(contents) {
		if !seen[w] {
			seen[w] = true
			kvs = append(kvs, mr.KeyValue{Key: w, Value: doc})
		}
	}
	return kvs
}

func (App) Reduce(_ string, docs []string) string {
	slices.Sort(docs)
	return fmt.Sprintf("%d %s", len(docs), strings.Join(docs, ","))
}
