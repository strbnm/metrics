package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/strbnm/metrics/internal/retry"
	"go.uber.org/zap"
)

const (
	// sinkTimeout — таймаут одного запроса.
	sinkTimeout = 2 * time.Second
	// sinkMaxTotalTime — суммарный бюджет на все попытки одного события:
	// зависший сервер не должен надолго занимать горутину приёмника.
	sinkMaxTotalTime = 5 * time.Second
	// sinkRetryWait — базовая пауза между попытками (следующие — ×3, ×5).
	sinkRetryWait = 100 * time.Millisecond
)

// HTTPSink отправляет события аудита POST-запросом с JSON-телом на заданный URL.
type HTTPSink struct {
	client *http.Client
	url    string
	logger *zap.SugaredLogger
}

// NewHTTPSink создаёт отправителя событий на url; таймаут одного запроса —
// sinkTimeout, суммарный бюджет на событие — sinkMaxTotalTime.
func NewHTTPSink(url string, logger *zap.SugaredLogger) *HTTPSink {
	return &HTTPSink{
		client: &http.Client{Timeout: sinkTimeout},
		url:    url,
		logger: logger,
	}
}

// Sink отправляет событие POST-запросом; ответ с кодом 4xx/5xx считается
// ошибкой доставки. Сетевые сбои (рестарт принимающего сервиса,
// кратковременная потеря сети) повторяются с короткими паузами
// (retry.IsNetError); ошибка статуса — нет: сервер уже ответил.
// Суммарное время на событие ограничено sinkMaxTotalTime независимо от
// числа попыток. Мьютекс не нужен: http.Client безопасен для конкурентного
// использования.
func (s *HTTPSink) Sink(event Event) error {
	body, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal audit event: %w", err)
	}

	// Бюджет на все попытки; каждый запрос дополнительно ограничен
	// клиентским таймаутом sinkTimeout
	ctx, cancel := context.WithTimeout(context.Background(), sinkMaxTotalTime)
	defer cancel()

	return retry.Do(ctx, s.logger, func() error {
		// Запрос собирается на каждую попытку: тело читается из нового
		// ридера, а ctx к моменту повтора может быть уже исчерпан
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("build audit request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := s.client.Do(req)
		if err != nil {
			return fmt.Errorf("send audit event: %w", err)
		}
		defer resp.Body.Close()

		// Тело ответа нужно прочитать и закрыть, чтобы переиспользовать соединение
		_, err = io.Copy(io.Discard, resp.Body)
		if err != nil {
			return err
		}

		if resp.StatusCode >= 400 {
			return fmt.Errorf("audit server returned status: %d", resp.StatusCode)
		}
		return nil
	}, []time.Duration{sinkRetryWait, sinkRetryWait * 3, sinkRetryWait * 5}, retry.IsNetError)
}
