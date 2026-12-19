package mr

import (
	"bufio"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// Записване на файлове за проследяване на изпълнението
//	mr-<m>-<r> по еди файл за всяка комбинация от worker и partition - всички key-value двойки в JSON
//	mr-out-<r> крайните резултати от reduce операциите във формат "key<TAB>value"

func intermediateFile(dir string, m, r int) string {
	return filepath.Join(dir, fmt.Sprintf("mr-%d-%d", m, r))
}

func outputFile(dir string, r int) string {
	return filepath.Join(dir, fmt.Sprintf("mr-out-%d", r))
}

func partition(key string, nReduce int) int {
	h := fnv.New32a()
	h.Write([]byte(key))
	return int(h.Sum32() % uint32(nReduce))
}

func doMap(app App, t Task) error {
	contents, err := os.ReadFile(t.File)
	if err != nil {
		return err
	}
	partitions := make([][]KeyValue, t.NReduce)
	for _, kv := range app.Map(t.File, string(contents)) {
		r := partition(kv.Key, t.NReduce)
		partitions[r] = append(partitions[r], kv)
	}
	for r, kvs := range partitions {
		if err := writeFile(intermediateFile(t.OutDir, t.ID, r), func(w io.Writer) error {
			enc := json.NewEncoder(w)
			for _, kv := range kvs {
				if err := enc.Encode(kv); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func doReduce(app App, t Task) error {
	var kvs []KeyValue
	for m := 0; m < t.NMap; m++ {
		f, err := os.Open(intermediateFile(t.OutDir, m, t.ID))
		if err != nil {
			return err
		}
		dec := json.NewDecoder(f)
		for {
			var kv KeyValue
			if err := dec.Decode(&kv); err == io.EOF {
				break
			} else if err != nil {
				f.Close()
				return err
			}
			kvs = append(kvs, kv)
		}
		f.Close()
	}
	return writeFile(outputFile(t.OutDir, t.ID), func(w io.Writer) error {
		return reduceAll(app, kvs, w)
	})
}

func reduceAll(app App, kvs []KeyValue, w io.Writer) error {
	groups := map[string][]string{}
	for _, kv := range kvs {
		groups[kv.Key] = append(groups[kv.Key], kv.Value)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, err := fmt.Fprintf(w, "%s\t%s\n", k, app.Reduce(k, groups[k])); err != nil {
			return err
		}
	}
	return nil
}

func writeFile(path string, write func(io.Writer) error) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(f)
	if err := write(bw); err != nil {
		f.Close()
		return err
	}
	if err := bw.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func CleanDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "mr-*"))
	for _, f := range old {
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	return nil
}
