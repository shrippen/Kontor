package jobs

// Failure is a job whose last run failed.
type Failure struct {
	Kind Kind
	Err  error
}

// Failures are those Err knows of, in no order.
func (q *Queue) Failures() (out []Failure) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for n, err := range q.failed {
		out = append(out, Failure{n.kind, err})
	}
	return out
}
