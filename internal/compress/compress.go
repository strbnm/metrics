// Package compress предоставляет общие для агента и сервера утилиты
// сжатия gzip.
//
// Основные возможности: разовое сжатие данных (Compress), переиспользуемые
// через sync.Pool gzip-писатели и читатели (GetWriter/PutWriter,
// GetReader/PutReader — самый дорогой ресурс здесь не само сжатие, а
// создание Writer/Reader), а также проверка Content-Type (IsCompressible)
// для middleware сжатия HTTP-ответов.
package compress

import (
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"sync"
)

// CompressionLevel — уровень сжатия gzip, общий для сервера и агента.
const CompressionLevel = gzip.DefaultCompression

// AllowedTypes — Content-Type, тела которых разрешено сжимать в middleware
// (проверка по типу без параметров, см. IsCompressible).
var AllowedTypes = map[string]bool{
	"application/json": true,
	"text/html":        true,
}

// Создание gzip.Writer — самая дорогая часть сжатия: внутри выделяются
// словарь компрессора и хеш-таблицы (сотни КБ на вызов при уровне по
// умолчанию). Поэтому писатели и читатели переиспользуются через sync.Pool:
// Reset восстанавливает состояние, не пересоздавая внутренние буферы.
var gzipWriterPool = sync.Pool{
	New: func() any {
		w, err := gzip.NewWriterLevel(nil, CompressionLevel)
		if err != nil {
			panic(err) // недостижимо: уровень задан константой
		}
		return w
	},
}

var gzipReaderPool = sync.Pool{
	New: func() any {
		return new(gzip.Reader)
	},
}

// GetWriter берёт писатель из пула и настраивает его на запись в dst.
func GetWriter(dst io.Writer) *gzip.Writer {
	w := gzipWriterPool.Get().(*gzip.Writer)
	w.Reset(dst)
	return w
}

// PutWriter возвращает писатель в пул.
func PutWriter(w *gzip.Writer) {
	if w == nil {
		return
	}
	// Reset(nil) снимает ссылку на целевой буфер, чтобы пул не удерживал
	// память; внутреннее состояние переиспользуется при следующем Get.
	w.Reset(nil)
	gzipWriterPool.Put(w)
}

// GetReader берёт читатель из пула и настраивает его на чтение из src.
func GetReader(src io.Reader) (*gzip.Reader, error) {
	zr := gzipReaderPool.Get().(*gzip.Reader)
	if err := zr.Reset(src); err != nil {
		gzipReaderPool.Put(zr)
		return nil, err
	}
	return zr, nil
}

// PutReader возвращает читатель в пул.
func PutReader(zr *gzip.Reader) {
	if zr == nil {
		return
	}
	// У gzip.Reader, в отличие от писателя, Reset сразу читает заголовок
	// из источника, поэтому nil нельзя. Пустой источник сбрасывает ссылку
	// на предыдущее тело запроса; ошибка ожидаема (у пустого ввода нет
	// gzip-заголовка), состояние пересоздаётся при следующем GetReader.
	_ = zr.Reset(bytes.NewReader(nil))
	gzipReaderPool.Put(zr)
}

// Compress сжимает data gzip-писателем из пула и возвращает результат.
func Compress(data []byte) ([]byte, error) {
	// Одно выделение буфера под результат: сжатые данные не превосходят
	// исходные, что дешевле серии ростов буфера при записи.
	buf := bytes.NewBuffer(make([]byte, 0, len(data)))

	gz := GetWriter(buf)
	if _, err := gz.Write(data); err != nil {
		PutWriter(gz)
		return nil, err
	}
	if err := gz.Close(); err != nil {
		PutWriter(gz)
		return nil, err
	}
	PutWriter(gz)
	return buf.Bytes(), nil
}

// NewWriter возвращает gzip-писатель из пула, настроенный на запись в w.
// Писатель всегда должен освобождаться вызовом PutWriter.
func NewWriter(w io.Writer) (*gzip.Writer, error) {
	return GetWriter(w), nil
}

// NewReader возвращает gzip-читатель из пула, настроенный на чтение из r.
// Читатель всегда должен освобождаться вызовом PutReader.
func NewReader(r io.Reader) (*gzip.Reader, error) {
	return GetReader(r)
}

// IsCompressible проверяет Content-Type без параметров
func IsCompressible(contentType string) bool {
	if idx := strings.Index(contentType, ";"); idx != -1 {
		contentType = contentType[:idx]
	}
	contentType = strings.TrimSpace(contentType)
	return AllowedTypes[contentType]
}
