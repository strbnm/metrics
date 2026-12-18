package agent

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// CollectorConfig — параметры сбора и отправки метрик агентом.
type CollectorConfig struct {
	// PollInterval — период опроса метрик.
	PollInterval time.Duration
	// ReportInterval — период отправки отчёта на сервер.
	ReportInterval time.Duration
	// RateLimit — максимальное число одновременных исходящих запросов.
	RateLimit int
}

// ServerConfig — адрес сервера и ключ подписи.
type ServerConfig struct {
	// Schema — схема URL сервера (http или https).
	Schema string
	// ServerAddr — адрес сервера в формате host:port.
	ServerAddr string
	// SignKey — ключ подписи HMAC-SHA256; пусто — подпись не отправляется.
	SignKey string
}

// ServerURL возвращает базовый URL сервера в виде schema://addr.
func (cfg *ServerConfig) ServerURL() string {
	return cfg.Schema + "://" + cfg.ServerAddr
}

// Config — конфигурация агента. Собирается из флагов командной строки
// и переменных окружения (см. ParseFlags).
type Config struct {
	ServerConfig    ServerConfig
	CollectorConfig CollectorConfig
}

// NewAgentConfig создаёт конфигурацию со значениями по умолчанию
func NewAgentConfig() *Config {
	return &Config{
		ServerConfig: ServerConfig{
			Schema:     "http",
			ServerAddr: "localhost:8080",
		},
		CollectorConfig: CollectorConfig{
			PollInterval:   2 * time.Second,
			ReportInterval: 10 * time.Second,
			RateLimit:      2,
		},
	}
}

// ParseFlags обрабатывает аргументы командной строки и возвращает конфигурацию
func ParseFlags() (*Config, error) {
	cfg := NewAgentConfig()

	// Регистрируем флаги
	flag.StringVar(&cfg.ServerConfig.ServerAddr, "a", cfg.ServerConfig.ServerAddr, "address and port to run server")

	pollInterval := flag.Int64("p", int64(cfg.CollectorConfig.PollInterval/time.Second),
		"time interval between polls in seconds")
	reportInterval := flag.Int64("r", int64(cfg.CollectorConfig.ReportInterval/time.Second),
		"time interval between reports in seconds")

	flag.StringVar(&cfg.ServerConfig.SignKey, "k", cfg.ServerConfig.SignKey, "key for sign response data")

	rateLimit := flag.Int("l", cfg.CollectorConfig.RateLimit, "max parallel requests")

	flag.Parse()

	if envAddr, ok := os.LookupEnv("ADDRESS"); ok && envAddr != "" {
		cfg.ServerConfig.ServerAddr = strings.TrimSpace(envAddr)
	}

	if envPollInterval, ok := os.LookupEnv("POLL_INTERVAL"); ok && envPollInterval != "" {
		value, err := strconv.ParseInt(envPollInterval, 10, 64)
		if err != nil {
			fmt.Printf("invalid value for system environment POLL_INTERVAL: %s. Will use default value or value of cmd argument -p if present.\n", envPollInterval)
		} else {
			pollInterval = &value
		}
	}

	if envReportInterval, ok := os.LookupEnv("REPORT_INTERVAL"); ok && envReportInterval != "" {
		value, err := strconv.ParseInt(envReportInterval, 10, 64)
		if err != nil {
			fmt.Printf("invalid value for system environment REPORT_INTERVAL: %s. Will use default value or value of cmd argument -r if present.\n", envReportInterval)
		} else {
			reportInterval = &value
		}
	}

	if envSignKey, ok := os.LookupEnv("KEY"); ok && envSignKey != "" {
		cfg.ServerConfig.SignKey = strings.TrimSpace(envSignKey)
	}

	if envRateLimit, ok := os.LookupEnv("RATE_LIMIT"); ok && envRateLimit != "" {
		value, err := strconv.Atoi(envRateLimit)
		if err != nil {
			fmt.Printf("invalid value for system environment RATE_LIMIT: %s. Will use default value or value of cmd argument -l if present.\n", envRateLimit)
		} else {
			rateLimit = &value
		}
	}

	// Применяем и валидируем значения
	if err := applyAndValidateIntervals(cfg, *pollInterval, *reportInterval); err != nil {
		return nil, err
	}

	if *rateLimit < 0 {
		return nil, fmt.Errorf("rate limit cannot be negative: %d", *rateLimit)
	}
	cfg.CollectorConfig.RateLimit = *rateLimit

	return cfg, nil
}

// applyAndValidateIntervals применяет значения интервалов и проверяет их корректность
func applyAndValidateIntervals(cfg *Config, pollSec, reportSec int64) error {
	if pollSec < 0 {
		return fmt.Errorf("poll interval cannot be negative")
	}
	if reportSec < 0 {
		return fmt.Errorf("report interval cannot be negative")
	}

	cfg.CollectorConfig.PollInterval = time.Duration(pollSec) * time.Second
	cfg.CollectorConfig.ReportInterval = time.Duration(reportSec) * time.Second

	return nil
}
