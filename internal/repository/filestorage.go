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
