package web

import "net/http"

const (
	diagnosisPage = healthPage + "/diagnose"
	diagnosisFile = diagnosisPage + ".yaml"
	// diagnosisName is that of the downloaded file.
	diagnosisName = "kontor-diagnosis.yaml"
)

func (s *server) diagnosisRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET "+diagnosisPage, s.diagnosisPage)
	mux.HandleFunc("GET "+diagnosisFile, s.diagnosisDownload)
}

func (s *server) diagnosisPage(w http.ResponseWriter, r *http.Request) {
	text, err := s.health.Diagnose()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, "diagnose", "diagnosis.title", string(text))
}

func (s *server) diagnosisDownload(w http.ResponseWriter, r *http.Request) {
	text, err := s.health.Diagnose()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+diagnosisName+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(text)
}
