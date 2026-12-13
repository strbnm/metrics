package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
)

// FileSink пишет события аудита в файл построчно в формате JSON Lines
// (по одной JSON-строке на событие).
type FileSink struct {
	file    *os.File
	encoder *json.Encoder
	mu      sync.Mutex
}

// NewFileSink открывает (или создаёт) файл в режиме дозаписи.
func NewFileSink(path string) (*FileSink, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open audit file: %w", err)
	}
	return &FileSink{
		file:    f,
		encoder: json.NewEncoder(f),
	}, nil
}

// Sink дописывает событие в конец файла одной JSON-строкой.
// Потокобезопасно.
func (s *FileSink) Sink(event Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.encoder.Encode(event); err != nil {
		return fmt.Errorf("write audit event: %w", err)
	}
	return nil
}

// Close закрывает файл приёмника.
func (s *FileSink) Close() error {
	return s.file.Close()
}
