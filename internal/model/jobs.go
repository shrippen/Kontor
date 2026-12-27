package model

// StoredJob is a job of a queue as it is kept over a restart.
type StoredJob struct {
	Seq   int64 // its place in the queue
	Kind  string
	Key   string
	Data  []byte
	Tries int // how often it began
}
