// Package middleware содержит HTTP-middleware сервера метрик.
//
// Три независимых middleware, собираемых в цепочку в cmd/server
// (порядок: StripSlashes → HashSign → Gzip → WithLogging):
//
//   - HashSign — проверка подписи тела запроса и подпись ответа
//     HMAC-SHA256 (ключ -k / KEY);
//   - GzipMiddleware — прозрачное сжатие ответов и распаковка запросов
//     (Content-Encoding/Accept-Encoding: gzip);
//   - WithLogging — логирование запросов: URI, метод, статус,
//     длительность, размер ответа.
package middleware
