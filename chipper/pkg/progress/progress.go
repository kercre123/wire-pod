package progress

import (
	"maps"
	"sync"
)

const (
	Running = "running"
	Done    = "done"
	Failed  = "failed"
)

type Task struct {
	ID      int    `json:"id"`
	State   string `json:"state"`
	Message string `json:"message"`
	Code    string `json:"code,omitempty"`
}

var (
	mu     sync.Mutex
	lastID int
	tasks  = map[string]Task{}
)

func Start(name, message string) {
	mu.Lock()
	defer mu.Unlock()
	lastID++
	tasks[name] = Task{ID: lastID, State: Running, Message: message}
}

func Update(name, message string) {
	change(name, Running, "", message)
}

func Finish(name, message string) {
	change(name, Done, "", message)
}

func Fail(name, code, message string) {
	change(name, Failed, code, message)
}

func change(name, state, code, message string) {
	mu.Lock()
	defer mu.Unlock()
	task := tasks[name]
	if task.State != Running {
		return
	}
	task.State = state
	task.Code = code
	task.Message = message
	tasks[name] = task
}

func Get(name string) Task {
	mu.Lock()
	defer mu.Unlock()
	return tasks[name]
}

func All() map[string]Task {
	mu.Lock()
	defer mu.Unlock()
	return maps.Clone(tasks)
}
