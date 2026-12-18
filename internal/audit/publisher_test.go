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

// gatedSink блокирует вызвавшую горутину, пока не открыт gate —
// имитирует медленный приёмник. Первые элементы Metrics обработанных
// событий складывает в seen.
type gatedSink struct {
	gate    chan struct{}
	started chan struct{}
	seen    chan string
}

func (s *gatedSink) Sink(event Event) error {
	select {
	case s.started <- struct{}{}:
	default:
	}
	<-s.gate
	select {
	case s.seen <- event.Metrics[0]:
	default:
	}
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
	// Медленный приёмник блокирует свою горутину, пока gate не закрыт;
	// быстрый (background) доставляет события без задержек
	gate := make(chan struct{})
	started := make(chan struct{}, 1)
	seen := make(chan string, 4)
	background := newRecordingSink()

	p := NewAsyncPublisher(1, 1, 1, zap.NewNop().Sugar(),
		&gatedSink{gate: gate, started: started, seen: seen}, background)
	defer p.Stop()

	p.Publish(NewEvent([]string{"first"}, "127.0.0.1"))

	// Ждём, пока горутина медленного приёмника заберёт событие из своего
	// канала и застрянет в Sink: его личный канал опустел
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("медленный приёмник не начал обработку события")
	}

	// Личный канал медленного приёмника (размер 1) занимает второе событие
	p.Publish(NewEvent([]string{"second"}, "127.0.0.1"))
	// Третье в него уже не помещается и дропается — только для медленного
	p.Publish(NewEvent([]string{"third"}, "127.0.0.1"))

	close(gate) // отпускаем медленный приёмник

	// Быстрый приёмник получил все три события, несмотря на застрявший
	// медленный: приёмники не зависят друг от друга по скорости
	var fast []string
	for i := 0; i < 3; i++ {
		select {
		case got := <-background.events:
			fast = append(fast, got.Metrics...)
		case <-time.After(2 * time.Second):
			t.Fatal("быстрому приёмнику доставлено меньше трёх событий")
		}
	}
	assert.Equal(t, []string{"first", "second", "third"}, fast)

	// Медленный приёмник получил ровно first и second
	var slow []string
	for i := 0; i < 2; i++ {
		select {
		case m := <-seen:
			slow = append(slow, m)
		case <-time.After(2 * time.Second):
			t.Fatal("медленному приёмнику доставлено меньше двух событий")
		}
	}
	assert.Equal(t, []string{"first", "second"}, slow)
}
