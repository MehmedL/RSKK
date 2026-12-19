package main

import (
	"flag"
	"log"
	"net"
	"path/filepath"
	"time"

	"rskk-wc/apps"
	"rskk-wc/mr"
)

const (
	addr   = ":7000"
	outDir = "out"
)

func main() {
	app := flag.String("app", "wordcount", "application to run: wordcount or index")
	nReduce := flag.Int("nreduce", 4, "number of reduce tasks (= output files)")
	workers := flag.Int("workers", 1, "wait for this many workers before starting")
	input := flag.String("input", "input/*.txt", "input files (glob, quote it); one map task per file")
	flag.Parse()

	for flag.NArg() > 0 {
		*input = flag.Arg(0)
		if err := flag.CommandLine.Parse(flag.Args()[1:]); err != nil {
			log.Fatal(err)
		}
	}

	if _, ok := apps.All[*app]; !ok {
		log.Fatalf("unknown app %q", *app)
	}
	files, _ := filepath.Glob(*input)
	if len(files) == 0 {
		log.Fatalf("no input files match %s", *input)
	}
	//Абсолютни пътища. Работниците може да са в различна директория.
	for i := range files {
		files[i], _ = filepath.Abs(files[i])
	}
	out, _ := filepath.Abs(outDir)
	if err := mr.CleanDir(out); err != nil {
		log.Fatal(err)
	}

	l, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	c := mr.NewCoordinator(*app, files, *nReduce, *workers, out)
	if err := c.Serve(l); err != nil {
		log.Fatal(err)
	}
	log.Printf("job %s: %d map tasks, %d reduce tasks; waiting for %d worker(s) on %s",
		*app, len(files), *nReduce, *workers, addr)

	<-c.Done()
	log.Printf("job done, results in %s/mr-out-*", outDir)
	time.Sleep(time.Second)
}
