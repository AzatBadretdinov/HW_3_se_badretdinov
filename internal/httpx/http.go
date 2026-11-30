package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

type Error struct {
	Code         string `json:"error"`
	Message      string `json:"message"`
	Service      string `json:"service,omitempty"`
	SubmissionID string `json:"submission_id,omitempty"`
}

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func Fail(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, Error{Code: code, Message: message})
}

func Internal(w http.ResponseWriter, err error) {
	log.Print(err)
	Fail(w, http.StatusInternalServerError, "storage_error", "Не удалось прочитать или сохранить данные.")
}

func Health(w http.ResponseWriter, _ *http.Request) {
	JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func Env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func Serve(addr string, handler http.Handler) {
	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      45 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("listening on %s", addr)
	log.Fatal(server.ListenAndServe())
}

type Client struct {
	BaseURL string
	Service string
	HTTP    *http.Client
}

type UpstreamError struct {
	Status int
	Body   Error
}

func (e *UpstreamError) Error() string {
	return e.Body.Message
}

func NewClient(baseURL, service string, timeout time.Duration) Client {
	return Client{
		BaseURL: baseURL,
		Service: service,
		HTTP: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c Client) Do(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Response, *UpstreamError) {
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, c.invalidResponse(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		log.Printf("%s: %v", c.Service, err)
		var timeout net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
			return nil, c.problem(http.StatusGatewayTimeout, "service_timeout", "Сервис не ответил вовремя.")
		}
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			return nil, c.problem(http.StatusRequestEntityTooLarge, "upload_too_large", "Превышен допустимый размер запроса.")
		}
		return nil, c.problem(http.StatusServiceUnavailable, "service_unavailable", "Не удалось связаться с сервисом.")
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return res, nil
	}
	defer res.Body.Close()
	var bodyError Error
	if err := json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&bodyError); err != nil {
		return nil, c.invalidResponse(err)
	}
	status := res.StatusCode
	if status == http.StatusInternalServerError {
		status = http.StatusBadGateway
	}
	if bodyError.Service == "" {
		bodyError.Service = c.Service
	}
	return nil, &UpstreamError{Status: status, Body: bodyError}
}

func ReadJSON[T any](c Client, ctx context.Context, method, path, contentType string, body io.Reader) (T, *UpstreamError) {
	var value T
	res, problem := c.Do(ctx, method, path, contentType, body)
	if problem != nil {
		return value, problem
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&value); err != nil {
		return value, c.invalidResponse(err)
	}
	return value, nil
}

func (c Client) problem(status int, code, message string) *UpstreamError {
	return &UpstreamError{Status: status, Body: Error{Code: code, Message: message, Service: c.Service}}
}

func (c Client) invalidResponse(err error) *UpstreamError {
	log.Printf("%s: %v", c.Service, err)
	return c.problem(http.StatusBadGateway, "invalid_service_response", "Получен некорректный ответ сервиса.")
}
