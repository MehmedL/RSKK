package mr

import (
	"log"
	"net"
	"net/rpc"
	"sync"
)

// Изпълнява рапределянето на задачите межфу работниците
// GetTask(worker id) връща задача кото трябва да се изпулни от работника
//	TaskDone(kind, task id) задачата се маркира като приключена

type TaskKind int

// състояния на крайния автомат
const (
	Wait TaskKind = iota
	Map
	Reduce
	Exit
)

type Task struct {
	Kind    TaskKind
	ID      int
	App     string
	File    string
	NMap    int
	NReduce int
	OutDir  string
}

type DoneArgs struct {
	Kind TaskKind
	ID   int
}

type state int

const (
	idle state = iota
	running
	done
)

type Coordinator struct {
	app        string
	files      []string
	nReduce    int
	outDir     string
	minWorkers int

	mu       sync.Mutex
	workers  map[string]bool // workers seen so far
	maps     []state
	reduces  []state
	finished chan struct{}
}

func NewCoordinator(app string, files []string, nReduce, minWorkers int, outDir string) *Coordinator {
	return &Coordinator{
		app: app, files: files, nReduce: nReduce, outDir: outDir, minWorkers: minWorkers,
		workers:  map[string]bool{},
		maps:     make([]state, len(files)),
		reduces:  make([]state, nReduce),
		finished: make(chan struct{}),
	}
}

func (c *Coordinator) Serve(l net.Listener) error {
	srv := rpc.NewServer()
	if err := srv.Register(c); err != nil {
		return err
	}
	go srv.Accept(l)
	return nil
}

func (c *Coordinator) Done() <-chan struct{} { return c.finished }

func (c *Coordinator) GetTask(workerID string, t *Task) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// стартова линия: не започва разпределяне на задачи преди всички работници да се присъединият
	if !c.workers[workerID] {
		c.workers[workerID] = true
		log.Printf("worker %s joined (%d/%d)", workerID, len(c.workers), c.minWorkers)
	}
	if len(c.workers) < c.minWorkers {
		t.Kind = Wait
		return nil
	}

	*t = Task{App: c.app, NMap: len(c.files), NReduce: c.nReduce, OutDir: c.outDir}
	switch {
	case !allDone(c.maps):
		// Map фаза. Reduce фазата трябва да изчака всички да приключат
		t.Kind, t.ID = Map, pick(c.maps)
		if t.ID >= 0 {
			t.File = c.files[t.ID]
		}
	case !allDone(c.reduces):
		t.Kind, t.ID = Reduce, pick(c.reduces)
	default:
		t.Kind = Exit
		return nil
	}
	if t.ID < 0 { // всички задачи вече за разпределени на други работници
		t.Kind = Wait
		return nil
	}
	log.Printf("%s task %d -> %s", kindName[t.Kind], t.ID, workerID)
	return nil
}

func (c *Coordinator) TaskDone(args DoneArgs, _ *struct{}) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if args.Kind == Map {
		c.maps[args.ID] = done
		if allDone(c.maps) {
			log.Printf("all %d map tasks done, starting reduce", len(c.maps))
		}
	} else {
		c.reduces[args.ID] = done
		if allDone(c.reduces) {
			log.Printf("all %d reduce tasks done", len(c.reduces))
			close(c.finished)
		}
	}
	return nil
}

var kindName = map[TaskKind]string{Map: "map", Reduce: "reduce"}

func pick(tasks []state) int {
	for i, s := range tasks {
		if s == idle {
			tasks[i] = running
			return i
		}
	}
	return -1
}

func allDone(tasks []state) bool {
	for _, s := range tasks {
		if s != done {
			return false
		}
	}
	return true
}
