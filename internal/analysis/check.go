package analysis

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"
)

var sourceExtensions = map[string]bool{
	".c": true, ".cpp": true, ".cs": true, ".go": true, ".java": true,
	".js": true, ".py": true, ".rs": true, ".ts": true,
}

func check(filename string, data []byte) (bool, []string) {
	if len(data) == 0 {
		return false, []string{"Файл пустой."}
	}
	ext := strings.ToLower(path.Ext(filename))
	if ext == ".zip" {
		return checkZip(data)
	}
	if !sourceExtensions[ext] {
		return false, []string{"Приложите ZIP-архив или отдельный файл исходного кода."}
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || len(bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))) == 0 {
		return false, []string{"Исходник должен содержать непустой текст в UTF-8."}
	}
	return true, []string{fmt.Sprintf("Найден непустой исходник %s в UTF-8.", ext)}
}

func checkZip(data []byte) (bool, []string) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false, []string{"Не удалось открыть ZIP-архив."}
	}
	if len(archive.File) > 1000 {
		return false, []string{"В ZIP-архиве больше 1000 записей."}
	}
	names := make(map[string]bool, len(archive.File))
	var sourceCount int
	for _, file := range archive.File {
		name := strings.TrimSuffix(file.Name, "/")
		if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:") {
			return false, []string{"В архиве найден недопустимый путь."}
		}
		if file.FileInfo().IsDir() {
			continue
		}
		if !file.Mode().IsRegular() {
			return false, []string{"Архив должен содержать обычные файлы и каталоги."}
		}
		if file.Flags&1 != 0 {
			return false, []string{"Зашифрованные файлы в архиве не поддерживаются."}
		}
		if names[name] {
			return false, []string{"В архиве есть повторяющиеся пути к файлам."}
		}
		names[name] = true
		if file.UncompressedSize64 > 0 && sourceExtensions[strings.ToLower(path.Ext(name))] {
			sourceCount++
		}
	}
	if sourceCount == 0 {
		return false, []string{"В архиве нет непустых исходников поддерживаемого формата."}
	}
	return true, []string{fmt.Sprintf("По каталогу ZIP найдено непустых исходников: %d.", sourceCount)}
}
