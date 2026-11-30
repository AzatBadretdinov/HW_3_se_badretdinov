package analysis

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestCheck(t *testing.T) {
	cases := []struct {
		name     string
		filename string
		data     []byte
		passed   bool
	}{
		{"source", "main.GO", []byte("package main"), true},
		{"empty", "main.go", nil, false},
		{"whitespace", "main.go", []byte("  \n"), false},
		{"binary", "main.go", []byte{0, 1, 2}, false},
		{"unknown extension", "README.md", []byte("Описание"), false},
		{"broken ZIP", "source.zip", []byte("not a ZIP"), false},
		{"source inside ZIP", "source.zip", makeZip(t, "src/main.go", "package main"), true},
		{"README only", "source.zip", makeZip(t, "README.md", "Описание"), false},
		{"invalid archive path", "source.zip", makeZip(t, "../main.go", "package main"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			passed, details := check(tc.filename, tc.data)
			if passed != tc.passed || len(details) == 0 {
				t.Fatalf("want passed=%t with details, got %t: %v", tc.passed, passed, details)
			}
		})
	}
}

func makeZip(t *testing.T, name, content string) []byte {
	t.Helper()
	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	entry, err := writer.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}
