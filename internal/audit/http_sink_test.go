package audit

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

	sink := NewHTTPSink(srv.URL)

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
}

func TestHTTPSink_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	sink := NewHTTPSink(srv.URL)
	err := sink.Sink(NewEvent([]string{"Alloc"}, "127.0.0.1"))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "500")
}

func TestHTTPSink_UnreachableServer(t *testing.T) {
	// Адрес закрытого сервера — соединение отклоняется
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()

	sink := NewHTTPSink(url)
	assert.Error(t, sink.Sink(NewEvent([]string{"Alloc"}, "127.0.0.1")))
}
