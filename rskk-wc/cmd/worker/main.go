package main

import (
	"flag"
	"log"

	"rskk-wc/apps"
	"rskk-wc/mr"
)

func main() {
	addr := flag.String("coordinator", "localhost:7000", "coordinator address")
	flag.Parse()
	if err := mr.RunWorker(*addr, apps.All); err != nil {
		log.Fatal(err)
	}
	log.Print("job done, exiting")
}
