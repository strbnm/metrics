package compress

import (
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"sync"
)

const CompressionLevel = gzip.DefaultCompression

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

func NewWriter(w io.Writer) (*gzip.Writer, error) {
	return GetWriter(w), nil
}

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
