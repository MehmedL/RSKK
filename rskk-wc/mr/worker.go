package mr

import (
	"fmt"
	"log"
	"net/rpc"
	"os"
	"sync/atomic"
	"time"
)

var workerSeq atomic.Int32

func RunWorker(addr string, apps map[string]App) error {
	client, err := rpc.Dial("tcp", addr)
	if err != nil {
		return err
	}
	defer client.Close()

	host, _ := os.Hostname()
	id := fmt.Sprintf("%s-%d-%d", host, os.Getpid(), workerSeq.Add(1))

	for {
		var t Task
		if err := client.Call("Coordinator.GetTask", id, &t); err != nil {
			return err
		}
		switch t.Kind {
		case Wait:
			time.Sleep(200 * time.Millisecond)
			continue
		case Exit:
			return nil
		}

		app, ok := apps[t.App]
		if !ok {
			return fmt.Errorf("unknown app %q", t.App)
		}
		if t.Kind == Map {
			err = doMap(app, t)
		} else {
			err = doReduce(app, t)
		}
		if err != nil {
			return err
		}
		log.Printf("%s task %d done", kindName[t.Kind], t.ID)

		if err := client.Call("Coordinator.TaskDone", DoneArgs{t.Kind, t.ID}, &struct{}{}); err != nil {
			return err
		}
	}
}
