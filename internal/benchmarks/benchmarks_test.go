// Package benchmarks — единый набор бенчмарков важнейших компонентов системы.
//
// Все бенчмарки собраны в одном пакете сознательно: go test не умеет
// объединять -memprofile нескольких пакетов, а для профилирования памяти
// (profiles/base.pprof → profiles/result.pprof) нужен один прогон,
// покрывающий все горячие пути: компрессию, подписи, модель, хранилище
// и HTTP-хендлеры.
//
// Запуск:
//
//	go test ./internal/benchmarks -run=^$ -bench=. -benchmem -benchtime=100x
//
// Профиль памяти:
//
//	go test ./internal/benchmarks -run=^$ -bench=. -benchtime=100x \
//	    -memprofile=profiles/base.pprof
package benchmarks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/strbnm/metrics/internal/compress"
	"github.com/strbnm/metrics/internal/handler"
	"github.com/strbnm/metrics/internal/middleware"
	models "github.com/strbnm/metrics/internal/model"
	"github.com/strbnm/metrics/internal/repository"
	"github.com/strbnm/metrics/internal/service"
	"github.com/strbnm/metrics/internal/signer"
	"go.uber.org/zap"
)

const (
	seedMetrics    = 50 // метрик в хранилище для HTTP- и storage-бенчмарков
	batchSize      = 20 // размер батча для SaveBatch
	payloadMetrics = 30 // метрик в «типичном» JSON-полезном грузе
)

func benchLogger() *zap.SugaredLogger {
	return zap.NewNop().Sugar()
}

func gauge(id string, v float64) models.Metrics {
	return models.Metrics{ID: id, MType: models.Gauge, Value: &v}
}

func counter(id string, d int64) models.Metrics {
	return models.Metrics{ID: id, MType: models.Counter, Delta: &d}
}

// compressPayload — типичный JSON-полезный груз (батч метрик) для
// бенчмарков компрессии и подписей.
func compressPayload() []byte {
	metrics := make([]models.Metrics, 0, payloadMetrics)
	for i := 0; i < payloadMetrics; i++ {
		metrics = append(metrics, gauge(fmt.Sprintf("Metric_%d", i), float64(i)+0.0001))
	}
	data, err := json.Marshal(metrics)
	if err != nil {
		panic(err)
	}
	return data
}

// batchJSON — батч из 10 метрик для /updates.
func batchJSON() []byte {
	metrics := make([]models.Metrics, 0, 10)
	for i := 0; i < 9; i++ {
		metrics = append(metrics, gauge(fmt.Sprintf("Gauge_%d", i), float64(i)+0.5))
	}
	metrics = append(metrics, counter("PollCount", 1))
	data, err := json.Marshal(metrics)
	if err != nil {
		panic(err)
	}
	return data
}

// seedStorage наполняет хранилище count гейджей и count счётчиков.
func seedStorage(count int) *repository.MemStorage {
	storage := repository.NewMemStorage()
	ctx := context.Background()
	for i := 0; i < count; i++ {
		if err := storage.Save(ctx, gauge(fmt.Sprintf("Gauge_%d", i), float64(i))); err != nil {
			panic(err)
		}
		if err := storage.Save(ctx, counter(fmt.Sprintf("Counter_%d", i), int64(i))); err != nil {
			panic(err)
		}
	}
	return storage
}

// newBenchRouter собирает роутер с реальным сервисом и хранилищем.
func newBenchRouter() *chi.Mux {
	storage := seedStorage(seedMetrics)
	srv := service.NewMetricsService(storage, benchLogger())
	h := handler.NewHandler(srv, nil, nil, benchLogger())

	r := chi.NewRouter()
	// Как в продовом newRouter: gzip-мiddleware участвует в измерениях
	r.Use(middleware.GzipMiddleware)
	r.Get("/", h.ListAllMetricsHandler)
	r.Post("/update", h.UpdateJSONHandler)
	r.Post("/updates", h.UpdateBatchJSONHandler)
	return r
}

// --- Компрессия ---

func BenchmarkCompress(b *testing.B) {
	data := compressPayload()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := compress.Compress(data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecompress(b *testing.B) {
	data, err := compress.Compress(compressPayload())
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		zr, err := compress.NewReader(bytes.NewReader(data))
		if err != nil {
			b.Fatal(err)
		}
		if _, err := io.Copy(io.Discard, zr); err != nil {
			b.Fatal(err)
		}
		if err := zr.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

// --- Подписи ---

func BenchmarkSign(b *testing.B) {
	payload := compressPayload()
	const key = "bench-key"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		signer.Sign(payload, key)
	}
}

func BenchmarkVerify(b *testing.B) {
	payload := compressPayload()
	const key = "bench-key"
	sig := signer.Sign(payload, key)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !signer.Verify(payload, key, sig) {
			b.Fatal("подпись должна быть валидной")
		}
	}
}

// --- Модель метрик ---

func BenchmarkMetricsUnmarshalJSON(b *testing.B) {
	data := []byte(`{"id":"Alloc","type":"gauge","value":1.000001}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var m models.Metrics
		if err := m.UnmarshalJSON(data); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMetricsMarshalJSON(b *testing.B) {
	m := gauge("Alloc", 1.000001)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := json.Marshal(m); err != nil {
			b.Fatal(err)
		}
	}
}

// --- Хранилище в памяти ---

func BenchmarkMemStorage_Save(b *testing.B) {
	storage := seedStorage(seedMetrics)
	ctx := context.Background()
	m := gauge("BenchGauge", 1.0)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := storage.Save(ctx, m); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMemStorage_Get(b *testing.B) {
	storage := seedStorage(seedMetrics)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := storage.Get(ctx, "Gauge_10", models.Gauge); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMemStorage_List(b *testing.B) {
	storage := seedStorage(seedMetrics)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := storage.List(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMemStorage_SaveBatch(b *testing.B) {
	storage := seedStorage(seedMetrics)
	ctx := context.Background()
	batch := make([]models.Metrics, 0, batchSize)
	for i := 0; i < batchSize; i++ {
		batch = append(batch, gauge(fmt.Sprintf("BenchGauge_%d", i), float64(i)))
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := storage.SaveBatch(ctx, batch); err != nil {
			b.Fatal(err)
		}
	}
}

// --- HTTP-хендлеры (сквозной путь запроса) ---

func BenchmarkListAllMetricsHandler(b *testing.B) {
	r := newBenchRouter()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if w.Code != http.StatusOK {
			b.Fatalf("status: %d", w.Code)
		}
	}
}

func BenchmarkUpdateJSONHandler(b *testing.B) {
	r := newBenchRouter()
	body := []byte(`{"type":"gauge","id":"Alloc","value":1.000001}`)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/update", bytes.NewReader(body)))
		if w.Code != http.StatusOK {
			b.Fatalf("status: %d", w.Code)
		}
	}
}

func BenchmarkUpdateBatchJSONHandler(b *testing.B) {
	r := newBenchRouter()
	payload := batchJSON()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/updates", bytes.NewReader(payload)))
		if w.Code != http.StatusOK {
			b.Fatalf("status: %d", w.Code)
		}
	}
}

// BenchmarkUpdateJSONHandlerGzip — сквозной путь с gzip-запросом:
// измеряет декомпрессию тела запроса в gzip-мiddleware.
func BenchmarkUpdateJSONHandlerGzip(b *testing.B) {
	r := newBenchRouter()
	body, err := compress.Compress([]byte(`{"type":"gauge","id":"Alloc","value":1.000001}`))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/update", bytes.NewReader(body))
		req.Header.Set("Content-Encoding", "gzip")
		req.Header.Set("Accept-Encoding", "identity") // ответ без сжатия — изолируем декомпрессию

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("status: %d", w.Code)
		}
	}
}

// BenchmarkListAllMetricsHandlerGzip — сквозной путь с gzip-ответом:
// измеряет сжатие ответа в gzip-мiddleware.
func BenchmarkListAllMetricsHandlerGzip(b *testing.B) {
	r := newBenchRouter()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Accept-Encoding", "gzip")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			b.Fatalf("status: %d", w.Code)
		}
	}
}
