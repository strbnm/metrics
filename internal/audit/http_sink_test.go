package audit

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// Тесты HTTPSink используют synctest.Test: паузы ретраев идут в виртуальном
// времени без реального ожидания. httptest-серверы создаются ВНЕ bubble:
// их accept-loop заблокирован в syscall и не является «durably blocked»,
// поэтому внутри bubble он заблокировал бы продвижение виртуального времени
// (см. doc testing/synctest: «avoid using the network»).

func TestHTTPSink_SendsEvent(t *testing.T) {
	type received struct {
		method      string
		contentType string
		event       Event
	}

	recv := make(chan received, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		var ev Event
		if err := json.Unmarshal(body, &ev); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		recv <- received{
			method:      r.Method,
			contentType: r.Header.Get("Content-Type"),
			event:       ev,
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	synctest.Test(t, func(t *testing.T) {
		testLogger := zap.NewNop().Sugar()
		sink := NewHTTPSink(srv.URL, testLogger)
		defer sink.client.CloseIdleConnections()

		ev := NewEvent([]string{"Alloc", "Frees"}, "192.168.0.42")
		require.NoError(t, sink.Sink(ev))

		select {
		case got := <-recv:
			assert.Equal(t, http.MethodPost, got.method)
			assert.Equal(t, "application/json", got.contentType)
			assert.Equal(t, ev.Metrics, got.event.Metrics)
			assert.Equal(t, ev.IPAddress, got.event.IPAddress)
			assert.Equal(t, ev.TS, got.event.TS)
		case <-time.After(2 * time.Second):
			t.Fatal("сервер не получил событие аудита")
		}
	})
}

func TestHTTPSink_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	synctest.Test(t, func(t *testing.T) {
		testLogger := zap.NewNop().Sugar()
		sink := NewHTTPSink(srv.URL, testLogger)
		defer sink.client.CloseIdleConnections()

		err := sink.Sink(NewEvent([]string{"Alloc"}, "127.0.0.1"))

		require.Error(t, err)
		assert.Contains(t, err.Error(), "500")
	})
}

func TestHTTPSink_UnreachableServer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Адрес закрытого сервера — соединение отклоняется; сервера нет,
		// поэтому паузы ретраев (100/300/500 мс) виртуализуются полностью
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()

		testLogger := zap.NewNop().Sugar()
		sink := NewHTTPSink(url, testLogger)
		assert.Error(t, sink.Sink(NewEvent([]string{"Alloc"}, "127.0.0.1")))
	})
}

func TestHTTPSink_RetriesOnNetworkError(t *testing.T) {
	var attempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Первая попытка: рвём соединение без ответа — клиент получает
		// сетевую ошибку и должен повторить запрос
		if attempts.Add(1) == 1 {
			hj, ok := w.(http.Hijacker)
			require.True(t, ok)
			conn, _, err := hj.Hijack()
			require.NoError(t, err)
			conn.Close()
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	synctest.Test(t, func(t *testing.T) {
		testLogger := zap.NewNop().Sugar()
		sink := NewHTTPSink(srv.URL, testLogger)
		defer sink.client.CloseIdleConnections()

		// Кратковременный сбой пережит: событие доставлено со второй
		// попытки; пауза 100 мс между ними прошла в виртуальном времени
		require.NoError(t, sink.Sink(NewEvent([]string{"Alloc"}, "127.0.0.1")))
		assert.EqualValues(t, 2, attempts.Load())
	})
}
