package store

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"hw3kpo/internal/domain"
	"hw3kpo/internal/files"
	"hw3kpo/internal/httpx"
)

type Service struct {
	dir string
}

func New(dir string) (http.Handler, error) {
	if err := os.MkdirAll(dir, 0750); err != nil {
		return nil, err
	}
	s := Service{dir: dir}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", httpx.Health)
	mux.HandleFunc("POST /submissions", s.create)
	mux.HandleFunc("GET /submissions/{id}", s.get)
	mux.HandleFunc("GET /submissions/{id}/artifact", s.artifact)
	mux.HandleFunc("GET /assignments/{id}/submissions", s.list)
	return mux, nil
}

func (s Service) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxUploadBytes)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			httpx.Fail(w, http.StatusRequestEntityTooLarge, "upload_too_large", "Превышен допустимый размер запроса.")
			return
		}
		httpx.Fail(w, http.StatusBadRequest, "invalid_upload", "Ожидается multipart/form-data с полями student, assignment_id и file.")
		return
	}
	defer r.MultipartForm.RemoveAll()

	form := r.MultipartForm
	if len(form.Value["student"]) != 1 || len(form.Value["assignment_id"]) != 1 || len(form.File["file"]) != 1 ||
		len(form.Value) != 2 || len(form.File) != 1 {
		httpx.Fail(w, http.StatusBadRequest, "invalid_upload", "Передайте student, assignment_id и один файл в поле file.")
		return
	}
	student := strings.TrimSpace(form.Value["student"][0])
	assignment := strings.TrimSpace(form.Value["assignment_id"][0])
	if !domain.ValidText(student, 200) || !domain.ValidAssignmentID(assignment) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_metadata", "Проверьте имя студента и идентификатор задания.")
		return
	}
	file := form.File["file"][0]
	filename := strings.TrimSpace(path.Base(strings.ReplaceAll(file.Filename, "\\", "/")))
	if !domain.ValidText(filename, 255) || filename == "." || filename == ".." || filename == "/" {
		httpx.Fail(w, http.StatusBadRequest, "invalid_filename", "Имя файла должно содержать от 1 до 255 символов.")
		return
	}
	if file.Size > domain.MaxArtifactBytes {
		httpx.Fail(w, http.StatusRequestEntityTooLarge, "file_too_large", "Размер файла ограничен 10 МиБ.")
		return
	}
	content, err := file.Open()
	if err != nil {
		httpx.Internal(w, err)
		return
	}
	defer content.Close()
	id, err := domain.NewSubmissionID()
	if err != nil {
		httpx.Internal(w, err)
		return
	}
	submission := domain.Submission{
		ID: id, Student: student, AssignmentID: assignment, SubmittedAt: time.Now().UTC(),
		Filename: filename, SizeBytes: file.Size,
	}
	if err := s.save(submission, content); err != nil {
		httpx.Internal(w, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, submission)
}

func (s Service) save(submission domain.Submission, content io.Reader) error {
	tempDir, err := os.MkdirTemp(s.dir, ".submission-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)
	file, err := os.Create(filepath.Join(tempDir, "artifact"))
	if err != nil {
		return err
	}
	size, err := io.Copy(file, content)
	if err == nil && size != submission.SizeBytes {
		err = fmt.Errorf("saved %d of %d bytes", size, submission.SizeBytes)
	}
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err := files.WriteJSON(filepath.Join(tempDir, "submission.json"), submission); err != nil {
		return err
	}
	return os.Rename(tempDir, filepath.Join(s.dir, submission.ID))
}

func (s Service) lookup(w http.ResponseWriter, id string) (domain.Submission, bool) {
	if !domain.ValidSubmissionID(id) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_submission_id", "Некорректный идентификатор сдачи.")
		return domain.Submission{}, false
	}
	submission, err := s.read(id)
	if errors.Is(err, os.ErrNotExist) {
		httpx.Fail(w, http.StatusNotFound, "submission_not_found", "Сдача не найдена.")
		return domain.Submission{}, false
	}
	if err != nil {
		httpx.Internal(w, err)
		return domain.Submission{}, false
	}
	return submission, true
}

func (s Service) read(id string) (domain.Submission, error) {
	return files.ReadJSON[domain.Submission](filepath.Join(s.dir, id, "submission.json"))
}

func (s Service) get(w http.ResponseWriter, r *http.Request) {
	if submission, ok := s.lookup(w, r.PathValue("id")); ok {
		httpx.JSON(w, http.StatusOK, submission)
	}
}

func (s Service) artifact(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	submission, ok := s.lookup(w, id)
	if !ok {
		return
	}
	file, err := os.Open(filepath.Join(s.dir, id, "artifact"))
	if err != nil {
		httpx.Internal(w, err)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": submission.Filename}))
	http.ServeContent(w, r, submission.Filename, submission.SubmittedAt, file)
}

func (s Service) list(w http.ResponseWriter, r *http.Request) {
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
	submissions := make([]domain.Submission, 0)
	for _, entry := range entries {
		if !entry.IsDir() || !domain.ValidSubmissionID(entry.Name()) {
			continue
		}
		submission, err := s.read(entry.Name())
		if err != nil {
			httpx.Internal(w, err)
			return
		}
		if submission.AssignmentID == assignment {
			submissions = append(submissions, submission)
		}
	}
	sort.SliceStable(submissions, func(i, j int) bool {
		return submissions[i].SubmittedAt.After(submissions[j].SubmittedAt)
	})
	httpx.JSON(w, http.StatusOK, submissions)
}
