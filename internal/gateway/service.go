package gateway

import (
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"

	"hw3kpo/internal/domain"
	"hw3kpo/internal/httpx"
)

type Service struct {
	store    httpx.Client
	analysis httpx.Client
}

func New(store, analysis httpx.Client) http.Handler {
	s := Service{store: store, analysis: analysis}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", httpx.Health)
	mux.HandleFunc("POST /submissions", s.submit)
	mux.HandleFunc("POST /submissions/{id}/build", s.rebuild)
	mux.HandleFunc("GET /submissions/{id}", func(w http.ResponseWriter, r *http.Request) {
		s.relay(w, r, s.store, "/submissions/"+url.PathEscape(r.PathValue("id")))
	})
	mux.HandleFunc("GET /submissions/{id}/artifact", func(w http.ResponseWriter, r *http.Request) {
		s.relay(w, r, s.store, "/submissions/"+url.PathEscape(r.PathValue("id"))+"/artifact")
	})
	mux.HandleFunc("GET /submissions/{id}/report", func(w http.ResponseWriter, r *http.Request) {
		s.relay(w, r, s.analysis, "/reports/"+url.PathEscape(r.PathValue("id")))
	})
	mux.HandleFunc("GET /assignments/{id}/reports", s.summary)
	return mux
}

func (s Service) submit(w http.ResponseWriter, r *http.Request) {
	contentType := r.Header.Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		httpx.Fail(w, http.StatusBadRequest, "invalid_upload", "Ожидается multipart/form-data с полями student, assignment_id и file.")
		return
	}
	if r.ContentLength > domain.MaxUploadBytes {
		httpx.Fail(w, http.StatusRequestEntityTooLarge, "upload_too_large", "Превышен допустимый размер запроса.")
		return
	}
	body := http.MaxBytesReader(w, r.Body, domain.MaxUploadBytes)
	submission, problem := httpx.ReadJSON[domain.Submission](s.store, r.Context(), http.MethodPost, "/submissions", contentType, body)
	if problem != nil {
		httpx.JSON(w, problem.Status, problem.Body)
		return
	}
	w.Header().Set("Location", "/submissions/"+submission.ID)
	s.build(w, r, submission, http.StatusCreated)
}

func (s Service) rebuild(w http.ResponseWriter, r *http.Request) {
	id := url.PathEscape(r.PathValue("id"))
	submission, problem := httpx.ReadJSON[domain.Submission](s.store, r.Context(), http.MethodGet, "/submissions/"+id, "", nil)
	if problem != nil {
		httpx.JSON(w, problem.Status, problem.Body)
		return
	}
	s.build(w, r, submission, http.StatusOK)
}

func (s Service) build(w http.ResponseWriter, r *http.Request, submission domain.Submission, successStatus int) {
	report, problem := httpx.ReadJSON[domain.Report](s.analysis, r.Context(), http.MethodPut, "/reports/"+submission.ID, "", nil)
	if problem != nil {
		problem.Body.SubmissionID = submission.ID
		problem.Body.Message = "Сдача сохранена. Не удалось получить результат проверки. " + problem.Body.Message
		httpx.JSON(w, problem.Status, problem.Body)
		return
	}
	httpx.JSON(w, successStatus, domain.Result{Submission: submission, Status: report.Status, Report: &report})
}

func (s Service) relay(w http.ResponseWriter, r *http.Request, client httpx.Client, path string) {
	res, problem := client.Do(r.Context(), http.MethodGet, path, "", nil)
	if problem != nil {
		httpx.JSON(w, problem.Status, problem.Body)
		return
	}
	defer res.Body.Close()
	for _, key := range []string{"Content-Type", "Content-Disposition", "Content-Length"} {
		if value := res.Header.Get(key); value != "" {
			w.Header().Set(key, value)
		}
	}
	w.WriteHeader(res.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	if _, err := io.Copy(w, res.Body); err != nil {
		log.Printf("%s: %v", client.Service, err)
	}
}

func (s Service) summary(w http.ResponseWriter, r *http.Request) {
	assignment := r.PathValue("id")
	if !domain.ValidAssignmentID(assignment) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_assignment_id", "Некорректный идентификатор задания.")
		return
	}
	path := "/assignments/" + url.PathEscape(assignment)
	submissions, problem := httpx.ReadJSON[[]domain.Submission](s.store, r.Context(), http.MethodGet, path+"/submissions", "", nil)
	if problem != nil {
		httpx.JSON(w, problem.Status, problem.Body)
		return
	}
	reports, problem := httpx.ReadJSON[[]domain.Report](s.analysis, r.Context(), http.MethodGet, path+"/reports", "", nil)
	if problem != nil {
		httpx.JSON(w, problem.Status, problem.Body)
		return
	}
	bySubmission := make(map[string]*domain.Report, len(reports))
	for i := range reports {
		bySubmission[reports[i].SubmissionID] = &reports[i]
	}
	summary := domain.Summary{AssignmentID: assignment, Total: len(submissions), Items: make([]domain.Result, 0, len(submissions))}
	for _, submission := range submissions {
		item := domain.Result{Submission: submission, Status: domain.Pending, Report: bySubmission[submission.ID]}
		switch {
		case item.Report == nil:
			summary.Pending++
		case item.Report.Success:
			item.Status = domain.Passed
			summary.Passed++
		default:
			item.Status = domain.Failed
			summary.Failed++
		}
		summary.Items = append(summary.Items, item)
	}
	httpx.JSON(w, http.StatusOK, summary)
}
