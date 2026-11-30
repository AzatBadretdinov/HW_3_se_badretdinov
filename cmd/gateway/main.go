package main

import (
	"time"

	"hw3kpo/internal/gateway"
	"hw3kpo/internal/httpx"
)

func main() {
	store := httpx.NewClient(httpx.Env("STORE_URL", "http://localhost:8081"), "store", 10*time.Second)
	analysis := httpx.NewClient(httpx.Env("ANALYSIS_URL", "http://localhost:8082"), "analysis", 12*time.Second)
	httpx.Serve(httpx.Env("ADDR", ":8080"), gateway.New(store, analysis))
}
