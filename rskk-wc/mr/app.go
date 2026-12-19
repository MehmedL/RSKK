// Този файл предоставя интерфейс за импелентация от приложението
package mr

type KeyValue struct {
	Key   string
	Value string
}

type App interface {
	Map(filename, contents string) []KeyValue
	Reduce(key string, values []string) string
}
