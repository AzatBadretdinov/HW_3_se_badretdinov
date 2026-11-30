package analysis

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hw3kpo/internal/domain"
	"hw3kpo/internal/files"
	"hw3kpo/internal/httpx"
)

type Service struct {
	dir   string
	store httpx.Client
	mu    sync.Mutex
}

func New(dir string, store httpx.Client) (http.Handler, error) {
	if err := os.MkdirAll(dir, 0750); err != nil {
		return nil, err
	}
	s := &Service{dir: dir, store: store}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", httpx.Health)
	mux.HandleFunc("PUT /reports/{id}", s.build)
	mux.HandleFunc("GET /reports/{id}", s.get)
	mux.HandleFunc("GET /assignments/{id}/reports", s.list)
	return mux, nil
}

func (s *Service) build(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !domain.ValidSubmissionID(id) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_submission_id", "Некорректный идентификатор сдачи.")
		return
	}
	report, err := s.read(id)
	if err == nil {
		httpx.JSON(w, http.StatusOK, report)
		return
	}
	if !errors.Is(err, os.ErrNotExist) {
		httpx.Internal(w, err)
		return
	}

	submission, problem := httpx.ReadJSON[domain.Submission](s.store, r.Context(), http.MethodGet, "/submissions/"+id, "", nil)
	if problem != nil {
		httpx.JSON(w, problem.Status, problem.Body)
		return
	}
	artifact, problem := s.store.Do(r.Context(), http.MethodGet, "/submissions/"+id+"/artifact", "", nil)
	if problem != nil {
		httpx.JSON(w, problem.Status, problem.Body)
		return
	}
	defer artifact.Body.Close()
	data, err := io.ReadAll(io.LimitReader(artifact.Body, domain.MaxArtifactBytes+1))
	if err != nil || len(data) > domain.MaxArtifactBytes || int64(len(data)) != submission.SizeBytes {
		httpx.JSON(w, http.StatusBadGateway, httpx.Error{
			Code: "artifact_read_error", Message: "Store не передал артефакт целиком.", Service: "store",
		})
		return
	}

	success, details := check(submission.Filename, data)
	status := domain.Failed
	if success {
		status = domain.Passed
	}
	report = domain.Report{
		SubmissionID: id, AssignmentID: submission.AssignmentID, CheckedAt: time.Now().UTC(),
		Status: status, Success: success, Details: details,
	}
	report, err = s.save(report)
	if err != nil {
		httpx.Internal(w, fmt.Errorf("save report %s: %w", id, err))
		return
	}
	httpx.JSON(w, http.StatusOK, report)
}

func (s *Service) read(id string) (domain.Report, error) {
	return files.ReadJSON[domain.Report](filepath.Join(s.dir, id+".json"))
}

func (s *Service) save(report domain.Report) (domain.Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := s.read(report.SubmissionID)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return domain.Report{}, err
	}
	return report, files.WriteJSON(filepath.Join(s.dir, report.SubmissionID+".json"), report)
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !domain.ValidSubmissionID(id) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_submission_id", "Некорректный идентификатор сдачи.")
		return
	}
	report, err := s.read(id)
	if errors.Is(err, os.ErrNotExist) {
		httpx.Fail(w, http.StatusNotFound, "report_not_found", "Для этой сдачи пока нет отчёта.")
		return
	}
	if err != nil {
		httpx.Internal(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, report)
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	assignment := r.PathValue("id")
	if !domain.ValidAssignmentID(assignment) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_assignment_id", "Некорректный идентификатор задания.")
		return
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		httpx.Internal(w, err)
		return
	}
	reports := make([]domain.Report, 0)
	for _, entry := range entries {
		name := entry.Name()
		id, valid := strings.CutSuffix(name, ".json")
		if entry.IsDir() || !valid || !domain.ValidSubmissionID(id) {
			continue
		}
		report, err := files.ReadJSON[domain.Report](filepath.Join(s.dir, name))
		if err != nil {
			httpx.Internal(w, err)
			return
		}
		if report.AssignmentID == assignment {
			reports = append(reports, report)
		}
	}
	httpx.JSON(w, http.StatusOK, reports)
}
