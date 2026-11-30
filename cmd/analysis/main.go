package main

import (
	"log"
	"time"

	"hw3kpo/internal/analysis"
	"hw3kpo/internal/httpx"
)

func main() {
	store := httpx.NewClient(httpx.Env("STORE_URL", "http://localhost:8081"), "store", 4*time.Second)
	handler, err := analysis.New(httpx.Env("DATA_DIR", "data/analysis"), store)
	if err != nil {
		log.Fatal(err)
	}
	httpx.Serve(httpx.Env("ADDR", ":8082"), handler)
}
