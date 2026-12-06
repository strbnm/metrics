package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	sinkTimeout = 5 * time.Second
)

type HTTPSink struct {
	client  *http.Client
	url     string
	mu      sync.Mutex
	encoder *json.Encoder
	buf     bytes.Buffer
}

func NewHTTPSink(url string) *HTTPSink {
	return &HTTPSink{
		client: &http.Client{Timeout: sinkTimeout},
		url:    url,
	}
}

func (s *HTTPSink) Sink(event Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	body, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal audit event: %w", err)
	}

	resp, err := s.client.Post(s.url, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("send audit event: %w", err)
	}
	defer func(Body io.ReadCloser) {
		err := Body.Close()
		if err != nil {

		}
	}(resp.Body)

	// Тело ответа нужно прочитать и закрыть, чтобы переиспользовать соединение
	_, err = io.Copy(io.Discard, resp.Body)
	if err != nil {
		return err
	}

	if resp.StatusCode >= 400 {
		return fmt.Errorf("audit server returned status: %d", resp.StatusCode)
	}
	return nil
}
