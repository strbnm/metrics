package audit

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

var errSinkFailed = errors.New("sink failed")

// recordingSink складывает полученные события в канал.
type recordingSink struct {
	events chan Event
}

func newRecordingSink() *recordingSink {
	return &recordingSink{events: make(chan Event, 64)}
}

func (s *recordingSink) Sink(event Event) error {
	s.events <- event
	return nil
}

// failingSink всегда возвращает ошибку.
type failingSink struct{}

func (failingSink) Sink(event Event) error {
	return errSinkFailed
}

// gatedSink блокирует вызвавший воркер, пока не открыт gate —
// позволяет контролировать наполнение очереди издателя в тесте.
type gatedSink struct {
	gate    chan struct{}
	started chan struct{}
}

func (s *gatedSink) Sink(event Event) error {
	select {
	case s.started <- struct{}{}:
	default:
	}
	<-s.gate
	return nil
}

func TestAsyncPublisher_DeliversToAllSinks(t *testing.T) {
	sink1 := newRecordingSink()
	sink2 := newRecordingSink()

	p := NewAsyncPublisher(8, 1, 2, zap.NewNop().Sugar(), sink1, sink2)
	defer p.Stop()

	ev := NewEvent([]string{"Alloc"}, "192.168.0.42")
	p.Publish(ev)

	for _, s := range []*recordingSink{sink1, sink2} {
		select {
		case got := <-s.events:
			assert.Equal(t, ev, got)
		case <-time.After(2 * time.Second):
			t.Fatal("приёмник не получил событие")
		}
	}
}

func TestAsyncPublisher_SinkErrorDoesNotStopOthers(t *testing.T) {
	good := newRecordingSink()

	// Первый приёмник падает на каждом событии
	p := NewAsyncPublisher(8, 1, 2, zap.NewNop().Sugar(), failingSink{}, good)
	defer p.Stop()

	ev := NewEvent([]string{"Alloc"}, "192.168.0.42")
	p.Publish(ev)

	select {
	case got := <-good.events:
		assert.Equal(t, ev, got)
	case <-time.After(2 * time.Second):
		t.Fatal("ошибка одного приёмника не должна мешать остальным")
	}
}

func TestAsyncPublisher_StopDrainsQueue(t *testing.T) {
	sink := newRecordingSink()

	p := NewAsyncPublisher(64, 2, 2, zap.NewNop().Sugar(), sink)

	const n = 20
	ev := NewEvent([]string{"Alloc"}, "192.168.0.42")
	for i := 0; i < n; i++ {
		p.Publish(ev)
	}

	// Stop обязана дочитать очередь до конца
	p.Stop()

	close(sink.events)
	var count int
	for range sink.events {
		count++
	}
	assert.Equal(t, n, count)
}

func TestAsyncPublisher_DropsEventsAfterStop(t *testing.T) {
	sink := newRecordingSink()

	p := NewAsyncPublisher(8, 1, 1, zap.NewNop().Sugar(), sink)
	p.Stop()

	// Публикация после Stop не паникует, события дропаются
	assert.NotPanics(t, func() {
		p.Publish(NewEvent([]string{"Alloc"}, "192.168.0.42"))
	})

	select {
	case ev := <-sink.events:
		t.Fatalf("после Stop событие не ожидалось: %v", ev)
	default:
	}
}

func TestAsyncPublisher_NoSinks(t *testing.T) {
	p := NewAsyncPublisher(8, 1, 1, zap.NewNop().Sugar())

	assert.NotPanics(t, func() {
		p.Publish(NewEvent([]string{"Alloc"}, "192.168.0.42"))
	})

	p.Stop()
}

func TestAsyncPublisher_DropsEventWhenQueueIsFull(t *testing.T) {
	// Первый приёмник блокирует воркер, пока gate не закрыт
	gate := make(chan struct{})
	started := make(chan struct{}, 1)
	background := newRecordingSink()

	p := NewAsyncPublisher(1, 1, 1, zap.NewNop().Sugar(),
		&gatedSink{gate: gate, started: started}, background)
	defer p.Stop()

	p.Publish(NewEvent([]string{"first"}, "127.0.0.1"))

	// Ждём, пока воркер заберёт событие из очереди и застрянет в Sink
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("воркер не начал обработку события")
	}

	// Очередь (размер 1) заполнена вторым событием
	p.Publish(NewEvent([]string{"second"}, "127.0.0.1"))
	// Третье событие не помещается и дропается
	p.Publish(NewEvent([]string{"third"}, "127.0.0.1"))

	close(gate) // отпускаем воркер

	// В рабочий приёмник должны попасть ровно first и second, по порядку
	var metrics []string
	for i := 0; i < 2; i++ {
		select {
		case got := <-background.events:
			metrics = append(metrics, got.Metrics...)
		case <-time.After(2 * time.Second):
			t.Fatal("доставлено меньше событий, чем ожидалось")
		}
	}
	assert.Equal(t, []string{"first", "second"}, metrics)
}
