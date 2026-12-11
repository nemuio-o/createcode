// Package taskgraph provides dependency validation and ordering for task DAGs.
package taskgraph

import "fmt"

// Task is a unit of work with optional dependencies on other task IDs.
type Task struct {
	ID   string
	Deps []string
}

// Validate rejects duplicate IDs, unknown dependencies and dependency cycles.
func Validate(tasks []Task) error {
	byID := make(map[string]Task, len(tasks))
	for _, t := range tasks {
		if t.ID == "" {
			return fmt.Errorf("task with empty id")
		}
		if _, ok := byID[t.ID]; ok {
			return fmt.Errorf("duplicate task id: %s", t.ID)
		}
		byID[t.ID] = t
	}
	for _, t := range tasks {
		for _, d := range t.Deps {
			if _, ok := byID[d]; !ok {
				return fmt.Errorf("task %s depends on unknown task %s", t.ID, d)
			}
			if d == t.ID {
				return fmt.Errorf("task %s depends on itself", t.ID)
			}
		}
	}
	_, err := Order(tasks)
	return err
}

// Order returns a topological order of task IDs (Kahn). It errors on a cycle.
func Order(tasks []Task) ([]string, error) {
	indegree := make(map[string]int, len(tasks))
	adj := make(map[string][]string, len(tasks))
	for _, t := range tasks {
		if _, ok := indegree[t.ID]; !ok {
			indegree[t.ID] = 0
		}
		for _, d := range t.Deps {
			adj[d] = append(adj[d], t.ID)
			indegree[t.ID]++
		}
	}
	var queue []string
	for _, t := range tasks {
		if indegree[t.ID] == 0 {
			queue = append(queue, t.ID)
		}
	}
	var order []string
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		for _, next := range adj[id] {
			indegree[next]--
			if indegree[next] == 0 {
				queue = append(queue, next)
			}
		}
	}
	if len(order) != len(tasks) {
		return nil, fmt.Errorf("dependency cycle detected")
	}
	return order, nil
}

// Dependents returns, for each task, the tasks that depend on it.
func Dependents(tasks []Task) map[string][]string {
	out := make(map[string][]string, len(tasks))
	for _, t := range tasks {
		for _, d := range t.Deps {
			out[d] = append(out[d], t.ID)
		}
	}
	return out
}
