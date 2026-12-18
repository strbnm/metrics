package handler_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/strbnm/metrics/internal/handler"
	"github.com/strbnm/metrics/internal/repository"
	"github.com/strbnm/metrics/internal/service"
	"go.uber.org/zap"
)

// newExampleServer поднимает тестовый HTTP-сервер с полным набором маршрутов
// API поверх хранилища в памяти. Аудит и подпись запросов отключены
// (auditor == nil, ключ не задан).
func newExampleServer() *httptest.Server {
	storage := repository.NewMemStorage()
	svc := service.NewMetricsService(storage, zap.NewNop().Sugar())
	h := handler.NewHandler(svc, nil, nil, zap.NewNop().Sugar())

	r := chi.NewRouter()
	r.Get("/", h.ListAllMetricsHandler)
	r.Get("/value/{metricType}/{metricName}", h.ValueHandler)
	r.Get("/ping", h.Ping)
	r.Post("/update/{metricType}/{metricName}/{metricValue}", h.UpdateHandler)
	r.Post("/update", h.UpdateJSONHandler)
	r.Post("/updates", h.UpdateBatchJSONHandler)
	r.Post("/value", h.ValueJSONHandler)

	return httptest.NewServer(r)
}

// get отправляет GET-запрос и возвращает статус и тело ответа.
func get(url string) (int, string) {
	resp, err := http.Get(url)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(body))
}

// post отправляет POST-запрос без тела и возвращает статус и тело ответа.
func post(url string) (int, string) {
	return postJSON(url, "")
}

// postJSON отправляет POST-запрос с телом и возвращает статус и тело ответа.
func postJSON(url, body string) (int, string) {
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(b))
}

// ExampleHandler_UpdateHandler демонстрирует обновление метрик запросами
// с параметрами в URL: датчик (gauge) перезаписывается, счётчик (counter)
// увеличивается на дельту при каждом запросе. Некорректный тип метрики
// отклоняется с кодом 400.
//
// Эквивалент через curl:
//
//	curl -X POST http://localhost:8080/update/gauge/Alloc/1.5
//	curl -X POST http://localhost:8080/update/counter/PollCount/10
func ExampleHandler_UpdateHandler() {
	srv := newExampleServer()
	defer srv.Close()

	// Обновление датчика Alloc значением 1.5
	status, body := post(srv.URL + "/update/gauge/Alloc/1.5")
	fmt.Printf("gauge: %d %s\n", status, body)

	// Три увеличения счётчика PollCount по 10
	for range 3 {
		status, body = post(srv.URL + "/update/counter/PollCount/10")
		fmt.Printf("counter: %d %s\n", status, body)
	}

	// Неизвестный тип метрики — 400
	status, body = post(srv.URL + "/update/histogram/SomeHist/1")
	fmt.Printf("invalid type: %d %s\n", status, body)

	// Output:
	// gauge: 200 OK
	// counter: 200 OK
	// counter: 200 OK
	// counter: 200 OK
	// invalid type: 400 Invalid metric type
}

// ExampleHandler_ValueHandler демонстрирует получение значения метрики
// в текстовом виде: GET /value/{type}/{name}.
//
// Эквивалент через curl:
//
//	curl http://localhost:8080/value/gauge/Alloc
func ExampleHandler_ValueHandler() {
	srv := newExampleServer()
	defer srv.Close()

	post(srv.URL + "/update/gauge/Alloc/1.5")
	post(srv.URL + "/update/counter/PollCount/10")
	post(srv.URL + "/update/counter/PollCount/5")

	// Значение датчика возвращается как есть...
	status, body := get(srv.URL + "/value/gauge/Alloc")
	fmt.Printf("gauge Alloc: %d %s\n", status, body)

	// ...а у счётчика — накопленная сумма дельт
	status, body = get(srv.URL + "/value/counter/PollCount")
	fmt.Printf("counter PollCount: %d %s\n", status, body)

	// Несохранённая метрика — 404
	status, body = get(srv.URL + "/value/gauge/Unknown")
	fmt.Printf("unknown: %d %s\n", status, body)

	// Output:
	// gauge Alloc: 200 1.5
	// counter PollCount: 200 15
	// unknown: 404 repository: metric not found
}

// ExampleHandler_UpdateJSONHandler демонстрирует обновление метрики
// JSON-запросом: POST /update с моделью {"id", "type", "delta"|"value"}.
//
// Эквивалент через curl:
//
//	curl -X POST http://localhost:8080/update \
//	  -H 'Content-Type: application/json' \
//	  -d '{"id":"Requests","type":"counter","delta":42}'
func ExampleHandler_UpdateJSONHandler() {
	srv := newExampleServer()
	defer srv.Close()

	// Счётчик передаётся в поле delta, датчик — в поле value
	status, body := postJSON(srv.URL+"/update", `{"id":"Requests","type":"counter","delta":42}`)
	fmt.Printf("counter: %d %s\n", status, body)

	status, body = postJSON(srv.URL+"/update", `{"id":"Alloc","type":"gauge","value":1.5}`)
	fmt.Printf("gauge: %d %s\n", status, body)

	// Модель валидируется при десериализации: неизвестный тип — 400
	status, body = postJSON(srv.URL+"/update", `{"id":"Bad","type":"histogram","delta":1}`)
	fmt.Printf("invalid: %d %s\n", status, body)

	// Output:
	// counter: 200 OK
	// gauge: 200 OK
	// invalid: 400 field "type": invalid value "histogram", must be "counter" or "gauge"
}

// ExampleHandler_ValueJSONHandler демонстрирует получение метрики в JSON:
// POST /value — тип и имя в теле запроса, метрика в теле ответа.
//
// Эквивалент через curl:
//
//	curl -X POST http://localhost:8080/value \
//	  -H 'Content-Type: application/json' \
//	  -d '{"id":"Alloc","type":"gauge"}'
func ExampleHandler_ValueJSONHandler() {
	srv := newExampleServer()
	defer srv.Close()

	post(srv.URL + "/update/gauge/Alloc/1.5")
	post(srv.URL + "/update/counter/PollCount/10")

	status, body := postJSON(srv.URL+"/value", `{"id":"Alloc","type":"gauge"}`)
	fmt.Printf("%d %s\n", status, body)

	status, body = postJSON(srv.URL+"/value", `{"id":"PollCount","type":"counter"}`)
	fmt.Printf("%d %s\n", status, body)

	// Output:
	// 200 {"id":"Alloc","type":"gauge","value":1.5}
	// 200 {"id":"PollCount","type":"counter","delta":10}
}

// ExampleHandler_UpdateBatchJSONHandler демонстрирует пакетное обновление:
// POST /updates принимает JSON-массив метрик и применяет его атомарно.
//
// Эквивалент через curl:
//
//	curl -X POST http://localhost:8080/updates \
//	  -H 'Content-Type: application/json' \
//	  -d '[{"id":"Alloc","type":"gauge","value":1.5},
//	       {"id":"PollCount","type":"counter","delta":10}]'
func ExampleHandler_UpdateBatchJSONHandler() {
	srv := newExampleServer()
	defer srv.Close()

	batch := `[
		{"id":"Alloc","type":"gauge","value":1.5},
		{"id":"PollCount","type":"counter","delta":10}
	]`
	status, body := postJSON(srv.URL+"/updates", batch)
	fmt.Printf("batch: %d %s\n", status, body)

	// Обе метрики батча сохранились
	status, body = postJSON(srv.URL+"/value", `{"id":"PollCount","type":"counter"}`)
	fmt.Printf("%d %s\n", status, body)

	// Пустой батч отклоняется — 400
	status, body = postJSON(srv.URL+"/updates", `[]`)
	fmt.Printf("empty: %d %s\n", status, body)

	// Output:
	// batch: 200 OK
	// 200 {"id":"PollCount","type":"counter","delta":10}
	// empty: 400 empty batch
}

// ExampleHandler_ListAllMetricsHandler демонстрирует получение списка всех
// сохранённых метрик: GET /. Метрики отдаются по одной на строку
// в формате «имя - значение», отсортированные по имени.
//
// Эквивалент через curl:
//
//	curl http://localhost:8080/
func ExampleHandler_ListAllMetricsHandler() {
	srv := newExampleServer()
	defer srv.Close()

	post(srv.URL + "/update/counter/PollCount/10")
	post(srv.URL + "/update/gauge/HeapAlloc/10.1")
	post(srv.URL + "/update/gauge/Alloc/1.5")

	status, body := get(srv.URL + "/")
	fmt.Printf("%d\n%s\n", status, body)

	// Output:
	// 200
	// Alloc - 1.5
	// HeapAlloc - 10.1
	// PollCount - 10
}

// okPinger — заглушка handler.Pinger для примера: хранилище считается
// доступным. В реальном сервере это DBStorage, а без настроенной БД
// /ping всегда отвечает 500.
type okPinger struct{}

func (okPinger) Ping(context.Context) error { return nil }

// ExampleHandler_Ping демонстрирует проверку доступности хранилища:
// GET /ping отвечает 200, если хранилище (БД) доступно.
//
// Эквивалент через curl:
//
//	curl http://localhost:8080/ping
func ExampleHandler_Ping() {
	storage := repository.NewMemStorage()
	svc := service.NewMetricsService(storage, zap.NewNop().Sugar())
	h := handler.NewHandler(svc, okPinger{}, nil, zap.NewNop().Sugar())

	r := chi.NewRouter()
	r.Get("/ping", h.Ping)
	srv := httptest.NewServer(r)
	defer srv.Close()

	status, body := get(srv.URL + "/ping")
	fmt.Printf("ping: %d %q\n", status, body)

	// Output:
	// ping: 200 ""
}
