package gateway

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"hw3kpo/internal/analysis"
	"hw3kpo/internal/domain"
	"hw3kpo/internal/httpx"
	"hw3kpo/internal/store"
)

func TestSubmissionSurvivesUnavailableAnalysis(t *testing.T) {
	storeHandler, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	storage := httptest.NewServer(storeHandler)
	defer storage.Close()
	storeClient := httpx.NewClient(storage.URL, "store", time.Second)

	analysisHandler, err := analysis.New(t.TempDir(), storeClient)
	if err != nil {
		t.Fatal(err)
	}
	var available atomic.Bool
	build := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !available.Load() {
			httpx.Fail(w, http.StatusServiceUnavailable, "service_unavailable", "Analysis остановлен.")
			return
		}
		analysisHandler.ServeHTTP(w, r)
	}))
	defer build.Close()
	handler := New(storeClient, httpx.NewClient(build.URL, "analysis", time.Second))

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("student", "Анна Иванова"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("assignment_id", "hw3"); err != nil {
		t.Fatal(err)
	}
	file, err := writer.CreateFormFile("file", "main.go")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte("package main\nfunc main() {}")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/submissions", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	problem := readResponse[httpx.Error](t, response, http.StatusServiceUnavailable)
	if problem.Service != "analysis" || !domain.ValidSubmissionID(problem.SubmissionID) {
		t.Fatalf("incorrect failure response: %+v", problem)
	}

	available.Store(true)
	summaryPath := "/assignments/hw3/reports"
	summary := readResponse[domain.Summary](t, serve(handler, http.MethodGet, summaryPath), http.StatusOK)
	if summary.Total != 1 || summary.Pending != 1 || len(summary.Items) != 1 ||
		summary.Items[0].Submission.ID != problem.SubmissionID || summary.Items[0].Report != nil {
		t.Fatalf("incorrect pending summary: %+v", summary)
	}

	buildPath := "/submissions/" + problem.SubmissionID + "/build"
	first := readResponse[domain.Result](t, serve(handler, http.MethodPost, buildPath), http.StatusOK)
	repeated := readResponse[domain.Result](t, serve(handler, http.MethodPost, buildPath), http.StatusOK)
	if first.Status != domain.Passed || first.Report == nil || repeated.Report == nil ||
		!first.Report.Success || !first.Report.CheckedAt.Equal(repeated.Report.CheckedAt) {
		t.Fatalf("incorrect build reports: %+v, %+v", first, repeated)
	}
	summary = readResponse[domain.Summary](t, serve(handler, http.MethodGet, summaryPath), http.StatusOK)
	if summary.Total != 1 || summary.Passed != 1 || summary.Pending != 0 {
		t.Fatalf("incorrect final summary: %+v", summary)
	}
}

func serve(handler http.Handler, method, path string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(method, path, nil))
	return response
}

func readResponse[T any](t *testing.T, response *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if response.Code != status {
		t.Fatalf("want status %d, got %d: %s", status, response.Code, response.Body)
	}
	var value T
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	return value
}
