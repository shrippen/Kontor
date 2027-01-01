package lyrics

import "encoding/json"

// Words is what a run over many albums does to the lyrics of an album. The run
// is that of services/albumcare, so that all is taken back as one: web hands it
// the tasks (albumcare.Task), what an album gets and how that is kept is here,
// and cmd/kontor registers ManyTask with it.
type Words string

const (
	WordsSure    Words = "sure"    // write the sure texts found
	WordsConvert Words = "convert" // turn its .txt into .lrc
)

// wordsTask is what is kept of the task of an album.
type wordsTask struct {
	Do    Words  `json:"do"`
	Stamp string `json:"stamp"` // of what the page showed
}

// TaskData is the task of an album as the run keeps it over a restart; stamp is
// that of what the page showed.
func TaskData(do Words, stamp string) ([]byte, error) {
	return json.Marshal(wordsTask{Do: do, Stamp: stamp})
}

// ManyTask makes the task of an album from that, asked for now or back after a
// restart.
func (s *Service) ManyTask(folder string, data []byte) func(run int64) error {
	return func(run int64) error {
		var task wordsTask
		if err := json.Unmarshal(data, &task); err != nil {
			return err
		}
		if task.Do == WordsConvert {
			return s.Convert(folder, task.Stamp, run)
		}
		return s.WriteSure(folder, task.Stamp, run)
	}
}
