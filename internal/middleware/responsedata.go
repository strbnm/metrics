package middleware

import "net/http"

type (
	responseData struct {
		status int
		size   int
	}

	// LoggingResponseWriter оборачивает http.ResponseWriter и запоминает
	// статус ответа и суммарный размер записанного тела — данные для логов.
	LoggingResponseWriter struct {
		http.ResponseWriter
		responseData *responseData
	}
)

// Write записывает тело в реальный ResponseWriter, увеличивая счётчик
// размера; первый вызов без WriteHeader фиксирует статус 200.
func (r *LoggingResponseWriter) Write(b []byte) (int, error) {
	if r.responseData.status == 0 {
		r.WriteHeader(http.StatusOK)
	}
	size, err := r.ResponseWriter.Write(b)
	r.responseData.size += size
	return size, err
}

// WriteHeader отправляет статус клиенту и запоминает его для логов.
func (r *LoggingResponseWriter) WriteHeader(statusCode int) {
	r.ResponseWriter.WriteHeader(statusCode)
	r.responseData.status = statusCode
}

// NewLoggingResponseWriter оборачивает w писателем со сбором статистики
// ответа (статус, размер тела).
func NewLoggingResponseWriter(w http.ResponseWriter) *LoggingResponseWriter {
	return &LoggingResponseWriter{
		ResponseWriter: w,
		responseData: &responseData{
			status: 0,
			size:   0,
		},
	}
}
