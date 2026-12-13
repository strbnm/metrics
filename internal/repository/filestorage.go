package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"

	models "github.com/strbnm/metrics/internal/model"
	"go.uber.org/zap"
)

// FileStorage — хранилище в памяти с выгрузкой в JSON-файл.
// Наследует поведение MemStorage; при isSyncFlush == true данные сбрасываются
// в файл после каждого Save/SaveBatch, иначе выгрузка выполняется извне
// по таймеру (cmd/server) или явно вызовом Flush.
type FileStorage struct {
	*MemStorage
	fileName    string
	isSyncFlush bool
	logger      *zap.SugaredLogger
}

func NewFileStorage(fileName string, isSyncFlush, restore bool, logger *zap.SugaredLogger) *FileStorage {
	fileStorage := &FileStorage{
		MemStorage:  NewMemStorage(),
		fileName:    fileName,
		isSyncFlush: isSyncFlush,
		logger:      logger,
	}
	// Загрузка из файла если restore == true
	if restore {
		if err := fileStorage.Load(); err != nil {
			logger.Errorf("failed to load metrics: %v", err)
		} else {
			logger.Infow("metrics restored from file", "filename", fileName)
		}
	}
	return fileStorage
}

// Save сохраняет метрику в память и, если включена синхронная запись
// (isSyncFlush), выгружает её в файл.
func (r *FileStorage) Save(ctx context.Context, metric models.Metrics) error {
	err := r.MemStorage.Save(ctx, metric)
	if err != nil {
		return err
	}
	if r.isSyncFlush {
		err = r.Flush(ctx)
		if err != nil {
			return err
		}
	}
	return nil
}

// Load загружает метрики из JSON-файла, заменяя текущее содержимое памяти.
// Отсутствующий или пустой файл ошибкой не считается.
func (r *FileStorage) Load() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	file, err := os.Open(r.fileName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil // файла нет — это нормально при первом запуске
		}
		return fmt.Errorf("repository: open file: %w", err)
	}
	defer file.Close()

	var loaded []models.Metrics
	decoder := json.NewDecoder(file)
	if errDecode := decoder.Decode(&loaded); errDecode != nil {
		if errors.Is(errDecode, io.EOF) {
			return nil // пустой файл — ничего не загружаем
		}
		return fmt.Errorf("repository: decode metrics: %w", errDecode)
	}

	metrics := make(map[storageKey]models.Metrics, len(loaded))
	for _, metric := range loaded {
		metrics[storageKey{id: metric.ID, mType: metric.MType}] = metric
	}
	r.MemStorage.metrics = metrics
	r.logger.Debugf("loaded %d metrics", len(loaded))
	return nil
}

// Flush атомарно выгружает все метрики в файл: запись во временный файл
// и переименование (запись либо происходит целиком, либо не происходит).
func (r *FileStorage) Flush(ctx context.Context) error {
	listMetrics, err := r.MemStorage.List(ctx)
	if err != nil {
		return err
	}
	sort.Slice(listMetrics, func(i, j int) bool {
		return listMetrics[i].ID < listMetrics[j].ID
	})
	data, err := json.MarshalIndent(listMetrics, "", "  ")
	if err != nil {
		return fmt.Errorf("repository: error marshal metrics: %w", err)
	}

	// Пишем во временный файл, затем переименовываем — атомарно
	tmpPath := r.fileName + ".tmp"
	if errWrite := os.WriteFile(tmpPath, data, 0644); errWrite != nil {
		return fmt.Errorf("repository: write temp file: %w", errWrite)
	}
	if errRename := os.Rename(tmpPath, r.fileName); errRename != nil {
		return fmt.Errorf("repository: rename temp file: %w", errRename)
	}

	return nil
}

// SaveBatch применяет пакет метрик в память и, если включена синхронная
// запись (isSyncFlush), выгружает его в файл.
func (r *FileStorage) SaveBatch(ctx context.Context, metrics []models.Metrics) error {
	err := r.MemStorage.SaveBatch(ctx, metrics)
	if err != nil {
		return err
	}
	if r.isSyncFlush {
		err = r.Flush(ctx)
		if err != nil {
			return err
		}
	}
	return nil
}
