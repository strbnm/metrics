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

Снятие профиля памяти (результат — в `result.pprof`):

```bash
go test ./internal/benchmarks -run=^$ -bench=. -benchtime=100x \
    -memprofile=profiles/result.pprof
```

Внимание: `profiles/base.pprof` — неизменяемый до-оптимизационный базовый профиль, дифф считается от него.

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
Showing nodes accounting for -216.40MB, 91.38% of 236.81MB total
Dropped 66 nodes (cum <= 1.18MB)
Showing top 30 nodes out of 44
      flat  flat%   sum%        cum   cum%
  -77.28MB 32.63% 32.63%   -77.28MB 32.63%  compress/flate.newFastEnc (inline)
  -71.95MB 30.38% 63.02%   -71.95MB 30.38%  compress/flate.(*fastGen).addBlock
  -49.91MB 21.08% 84.09%  -138.31MB 58.40%  compress/flate.NewWriter (inline)
  -10.11MB  4.27% 88.36%   -88.39MB 37.33%  compress/flate.(*compressor).init
   -3.56MB  1.50% 89.87%    -3.56MB  1.50%  github.com/strbnm/metrics/internal/repository.(*MemStorage).SaveBatch
   -3.09MB  1.31% 91.17%    -3.09MB  1.31%  compress/flate.(*dictDecoder).init (inline)
    3.02MB  1.27% 89.90%     3.02MB  1.27%  github.com/strbnm/metrics/internal/repository.(*MemStorage).List
   -2.51MB  1.06% 90.96%    -2.51MB  1.06%  bufio.NewReaderSize (inline)
    1.50MB  0.64% 90.32%     1.50MB  0.64%  internal/bytealg.MakeNoZero
   -1.50MB  0.63% 90.96%    -1.50MB  0.63%  strings.(*Builder).WriteString (inline)
      -1MB  0.42% 91.38%    -4.10MB  1.73%  compress/flate.NewReader
         0     0% 91.38%    -2.51MB  1.06%  bufio.NewReader (inline)
         0     0% 91.38%   -71.28MB 30.10%  compress/flate.(*Writer).Close (inline)
         0     0% 91.38%   -71.28MB 30.10%  compress/flate.(*compressor).close
         0     0% 91.38%   -71.28MB 30.10%  compress/flate.(*compressor).deflateFast
         0     0% 91.38%   -71.95MB 30.38%  compress/flate.(*fastEncL6).encode
         0     0% 91.38%    -5.10MB  2.15%  compress/gzip.(*Reader).Reset
         0     0% 91.38%    -4.10MB  1.73%  compress/gzip.(*Reader).readHeader
         0     0% 91.38%   -71.28MB 30.10%  compress/gzip.(*Writer).Close
         0     0% 91.38%  -138.31MB 58.40%  compress/gzip.(*Writer).Write
         0     0% 91.38%    -8.70MB  3.67%  compress/gzip.NewReader (inline)
         0     0% 91.38%  -112.53MB 47.52%  github.com/go-chi/chi/v5.(*Mux).ServeHTTP
         0     0% 91.38%   -73.63MB 31.09%  github.com/go-chi/chi/v5.(*Mux).routeHTTP
         0     0% 91.38%   -97.94MB 41.36%  github.com/strbnm/metrics/internal/benchmarks.BenchmarkCompress
         0     0% 91.38%    -1.49MB  0.63%  github.com/strbnm/metrics/internal/benchmarks.BenchmarkListAllMetricsHandler
         0     0% 91.38%  -108.42MB 45.78%  github.com/strbnm/metrics/internal/benchmarks.BenchmarkListAllMetricsHandlerGzip
         0     0% 91.38%    -2.55MB  1.08%  github.com/strbnm/metrics/internal/benchmarks.BenchmarkMemStorage_SaveBatch
         0     0% 91.38%     1.49MB  0.63%  github.com/strbnm/metrics/internal/benchmarks.BenchmarkUpdateBatchJSONHandler
         0     0% 91.38%    -7.31MB  3.09%  github.com/strbnm/metrics/internal/benchmarks.BenchmarkUpdateJSONHandlerGzip
         0     0% 91.38%  -100.16MB 42.29%  github.com/strbnm/metrics/internal/compress.Compress
```

Отрицательные значения — потребление памяти уменьшилось. Положительные значения — артефакты атрибуции аллокаций при изменении решений инлайнера, а не регрессии: `MemStorage.List` (+3.02MB) по метрикам на операцию идентичен (6 528 B/op, 1 alloc/op в свежем прогоне), `UpdateBatchJSONHandler` (+1.49MB) — те же 11 183 B/op, что и в исходном прогоне, `bytealg.MakeNoZero` (+1.50MB) — смещение атрибуции внутренних буферов стандартной библиотеки.

### Бенчмарки до/после (benchmem, benchtime=100x)

| Бенчмарк | B/op было → стало | allocs/op было → стало | ns/op было → стало |
|---|---|---|---|
| BenchmarkCompress | 1 076 793 → 12 412 (87×) | 18 → 2 | 90 352 → 12 399 (7×) |
| BenchmarkMemStorage_SaveBatch | 22 437 → 272 (82×) | 24 → 0 | 4 332 → 651 (7×) |
| BenchmarkMemStorage_Save | 16 → 0 | 1 → 0 | 51 → 51 |
| BenchmarkListAllMetricsHandler | 27 100 → 18 820 (1.4×) | 463 → 63 (7×) | 22 863 → 17 245 (1.3×) |
| BenchmarkListAllMetricsHandlerGzip | 1 104 975 → 29 391 (38×) | 485 → 69 (7×) | 108 877 → 28 909 (3.8×) |
| BenchmarkUpdateJSONHandlerGzip | 53 106 → 12 352 (4.3×) | 42 → 37 | 6 185 → 3 885 (1.6×) |
| BenchmarkUpdateBatchJSONHandler | 22 311 → 11 183 (2×) | 89 → 75 | 11 266 → 9 040 |
| BenchmarkUpdateJSONHandler | 7 335 → 7 323 | 31 → 30 | 2 216 → 2 954 |
| BenchmarkDecompress (эталон) | 41 356 → 41 396 | 6 → 6 | 10 840 → 12 097 |
| BenchmarkSign / Verify (эталон) | 656 → 656 | 9 → 9 | без изменений |

Бенчмарки `Decompress`, `Sign`, `Verify`, `MetricsUnmarshalJSON`, `MetricsMarshalJSON` показаны как эталонные: их код не менялся, значения остались на уровне базового профиля.
