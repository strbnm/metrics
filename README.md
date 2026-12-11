# go-musthave-metrics-tpl

Шаблон репозитория для трека «Сервер сбора метрик и алертинга».

## Начало работы

1. Склонируйте репозиторий в любую подходящую директорию на вашем компьютере.
2. В корне репозитория выполните команду `go mod init <name>` (где `<name>` — адрес вашего репозитория на GitHub без префикса `https://`) для создания модуля.

## Обновление шаблона

Чтобы иметь возможность получать обновления автотестов и других частей шаблона, выполните команду:

```
git remote add -m v2 template https://github.com/Yandex-Practicum/go-musthave-metrics-tpl.git
```

Для обновления кода автотестов выполните команду:

```
git fetch template && git checkout template/v2 .github
```

Затем добавьте полученные изменения в свой репозиторий.

## Запуск автотестов

Для успешного запуска автотестов называйте ветки `iter<number>`, где `<number>` — порядковый номер инкремента. Например, в ветке с названием `iter4` запустятся автотесты для инкрементов с первого по четвёртый.

При мёрже ветки с инкрементом в основную ветку `main` будут запускаться все автотесты.

Подробнее про локальный и автоматический запуск читайте в [README автотестов](https://github.com/Yandex-Practicum/go-autotests).

## Структура проекта

Приведённая в этом репозитории структура проекта является рекомендуемой, но не обязательной.

Это лишь пример организации кода, который поможет вам в реализации сервиса.

При необходимости можно вносить изменения в структуру проекта, использовать любые библиотеки и предпочитаемые структурные паттерны организации кода приложения, например:
- **DDD** (Domain-Driven Design)
- **Clean Architecture**
- **Hexagonal Architecture**
- **Layered Architecture**

## Бенчмарки и профилирование памяти

Бенчмарки важнейших компонентов собраны в `internal/benchmarks` (единый пакет — `go test` не умеет объединять `-memprofile` нескольких пакетов): компрессия gzip, подписи HMAC, модель метрик, хранилище, HTTP-хендлеры и сквозные пути запросов с gzip.

Запуск:

```bash
go test ./internal/benchmarks -run=^$ -bench=. -benchmem -benchtime=100x
```

Снятие профиля памяти:

```bash
go test ./internal/benchmarks -run=^$ -bench=. -benchtime=100x \
    -memprofile=profiles/base.pprof
```

### Анализ базового профиля (profiles/base.pprof)

Профиль исследован командами `pprof -top`, `-peek`, `-list`.

`pprof -top -sample_index=alloc_space profiles/base.pprof` показал:

- **~58% всех байт** — `compress/flate.NewWriter`: каждый вызов `compress.Compress` и каждая gzip-мiddleware создавали новый компрессор с внутренними таблицами (~700 КБ на вызов);
- **`MemStorage.SaveBatch`** — на каждый батч копировалась вся карта хранилища (`tmp := make(map[...], len(...))` + перелив всех элементов);
- **`repository.buildKey`** — 60% всех объектов (`alloc_objects`): аллокация конкатенации `id + mType` на каждой операции Save/Get/SaveBatch;
- **`generateMetricsText`** — `fmt.Sprintf` на каждую метрику и `sort.Slice` на reflect; в сумме 463 аллокации на запрос `GET /`.

### Внесённые оптимизации

1. `internal/compress` — `sync.Pool` для `gzip.Writer` и `gzip.Reader` (`GetWriter/PutWriter/GetReader/PutReader`): `Reset` в стандартной библиотеке переиспользует внутренние буферы; буфер результата предвыделен под размер исходных данных; gzip-мiddleware возвращает писатели и читатели в пул при `Close` (Close стал идемпотентным — тело запроса закрывается и middleware, и `net/http`).
2. `internal/repository` — ключ карты хранилища заменён со склеенной строки на составную структуру `storageKey{id, mType}` (без аллокации); `SaveBatch` применяет батч на месте: валидация всего батча до изменения хранилища вместо копии карты.
3. `internal/handler` — `generateMetricsText` переписана на `strconv.FormatFloat/FormatInt` и `slices.SortFunc` (без reflect), Builder предварительно растянут.

### Результат: pprof -top -diff_base

```
File: benchmarks.test
Type: alloc_space
Time: 2026-12-11 23:13:30 MSK
Showing nodes accounting for -211.63MB, 89.37% of 236.81MB total
Dropped 72 nodes (cum <= 1.18MB)
      flat  flat%   sum%        cum   cum%
  -74.42MB 31.43% 31.43%   -74.42MB 31.43%  compress/flate.newFastEnc (inline)
  -70.60MB 29.81% 61.24%   -70.60MB 29.81%  compress/flate.(*fastGen).addBlock
  -49.91MB 21.08% 82.32%  -134.91MB 56.97%  compress/flate.NewWriter (inline)
   -9.57MB  4.04% 86.36%      -85MB 35.89%  compress/flate.(*compressor).init
   -3.56MB  1.50% 87.87%    -3.56MB  1.50%  github.com/strbnm/metrics/internal/repository.(*MemStorage).SaveBatch
   -2.06MB  0.87% 88.74%    -2.06MB  0.87%  compress/flate.(*dictDecoder).init (inline)
    2.01MB  0.85% 87.89%     2.01MB  0.85%  github.com/strbnm/metrics/internal/repository.(*MemStorage).List
   -1.50MB  0.63% 88.52%    -1.50MB  0.63%  strings.(*Builder).WriteString (inline)
      -1MB  0.42% 88.95%    -3.07MB  1.30%  compress/flate.NewReader
      -1MB  0.42% 89.37%    -2.50MB  1.06%  github.com/strbnm/metrics/internal/handler.generateMetricsText
         0     0% 89.37%   -70.10MB 29.60%  compress/flate.(*Writer).Close (inline)
         0     0% 89.37%   -70.10MB 29.60%  compress/flate.(*compressor).close
         0     0% 89.37%   -70.10MB 29.60%  compress/flate.(*compressor).deflateFast
         0     0% 89.37%   -70.60MB 29.81%  compress/flate.(*fastEncL6).encode
         0     0% 89.37%    -4.07MB  1.72%  compress/gzip.(*Reader).Reset
         0     0% 89.37%    -3.07MB  1.30%  compress/gzip.(*Reader).readHeader
         0     0% 89.37%   -70.10MB 29.60%  compress/gzip.(*Writer).Close
         0     0% 89.37%  -134.91MB 56.97%  compress/gzip.(*Writer).Write
         0     0% 89.37%    -8.70MB  3.67%  compress/gzip.NewReader (inline)
         0     0% 89.37%  -114.76MB 48.46%  github.com/go-chi/chi/v5.(*Mux).ServeHTTP
         0     0% 89.37%   -76.53MB 32.31%  github.com/go-chi/chi/v5.(*Mux).routeHTTP
         0     0% 89.37%   -95.88MB 40.49%  github.com/strbnm/metrics/internal/benchmarks.BenchmarkCompress
         0     0% 89.37%    -1.17MB  0.49%  github.com/strbnm/metrics/internal/benchmarks.BenchmarkDecompress
         0     0% 89.37%  -109.15MB 46.09%  github.com/strbnm/metrics/internal/benchmarks.BenchmarkListAllMetricsHandlerGzip
```

Отрицательные значения — потребление памяти уменьшилось. Положительные `+2.01MB` у `MemStorage.List` — артефакт атрибуции аллокаций при изменении решений инлайнера: сам бенчмарк `List` идентичен в обоих профилях (6528 B/op, 1 alloc/op).

### Бенчмарки до/после (benchmem, benchtime=100x)

| Бенчмарк | B/op было → стало | allocs/op было → стало | ns/op было → стало |
|---|---|---|---|
| BenchmarkCompress | 1 076 793 → 12 364 (87×) | 18 → 2 | 90 352 → 10 925 (8×) |
| BenchmarkMemStorage_SaveBatch | 22 437 → 272 (82×) | 24 → 0 | 4 332 → 547 (8×) |
| BenchmarkMemStorage_Save | 16 → 0 | 1 → 0 | 51 → 43 |
| BenchmarkListAllMetricsHandler | 27 100 → 18 820 (1.4×) | 463 → 63 (7×) | 22 863 → 18 067 (1.3×) |
| BenchmarkListAllMetricsHandlerGzip | 1 104 975 → 29 392 (38×) | 485 → 69 (7×) | 108 877 → 28 510 (3.8×) |
| BenchmarkUpdateJSONHandlerGzip | 53 106 → 12 461 (4.3×) | 42 → 37 | 6 185 → 5 603 |
| BenchmarkUpdateBatchJSONHandler | 22 311 → 11 183 (2×) | 89 → 75 | 11 266 → 9 018 |
| BenchmarkUpdateJSONHandler | 7 335 → 7 320 | 31 → 30 | 2 216 → 2 472 |
| BenchmarkDecompress (эталон) | 41 356 → 41 520 | 6 → 6 | 10 840 → 10 675 |
| BenchmarkSign / Verify (эталон) | 656 → 656 | 9 → 9 | без изменений |

Бенчмарки `Decompress`, `Sign`, `Verify`, `MetricsUnmarshalJSON`, `MetricsMarshalJSON` показаны как эталонные: их код не менялся, значения остались на уровне базового профиля.
