package main

import (
	"log"

	"hw3kpo/internal/httpx"
	"hw3kpo/internal/store"
)

func main() {
	handler, err := store.New(httpx.Env("DATA_DIR", "data/store"))
	if err != nil {
		log.Fatal(err)
	}
	httpx.Serve(httpx.Env("ADDR", ":8081"), handler)
}
