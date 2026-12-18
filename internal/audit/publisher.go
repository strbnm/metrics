// Package audit реализует аудит сервера: публикацию событий о полученных
// метриках (имена метрик + IP клиента) во внешние приёмники.
//
// Событие (Event) асинхронно рассылается всем подписанным приёмникам
// (Sink): файлу в формате JSON Lines (FileSink) и/или HTTP-адресу
// (HTTPSink). Приёмники включаются настройками сервера AUDIT_FILE
// и AUDIT_URL (см. cmd/server); их отсутствие означает, что аудит отключён.
// У каждого приёмника личный канал и горутина, поэтому медленный приёмник
// не задерживает остальные. Издатель (AsyncPublisher) не блокирует
// обработку запросов: при переполнении очереди события отбрасываются
// с записью в лог.
package audit

import (
	"fmt"
	"sync"

	"go.uber.org/zap"
)

// Sink — наблюдатель (приёмник аудита).
type Sink interface {
	// Sink обрабатывает одно событие аудита. Ошибка означает неудачную
	// доставку: издатель залогирует её и продолжит работу.
	Sink(event Event) error
}

// sinkConsumer — приёмник с личным каналом: горутина-потребитель доставляет
// попавшие в канал события только в свой Sink.
type sinkConsumer struct {
	sink Sink
	ch   chan Event
}

// AsyncPublisher — асинхронный издатель событий аудита.
//
// Publish кладёт событие в общую очередь и не блокирует вызывающего. Пул
// воркеров (от minWorkers до maxWorkers, масштабируется по глубине очереди)
// раскладывает события по личным каналам приёмников; у каждого Sink своя
// горутина-потребитель. Медленный приёмник (например, HTTPSink с таймаутом)
// заполняет только свой канал и не задерживает остальные: при переполнении
// личного канала событие отбрасывается для этого приёмника, остальные
// продолжают работать в своём темпе. При переполнении общей очереди событие
// отбрасывается целиком — аудит не замедляет основной поток.
type AsyncPublisher struct {
	mu     sync.Mutex
	closed bool
	ch     chan Event

	consumers []*sinkConsumer       // по одному на каждый Sink
	workers   map[int]chan struct{} // id воркера -> его канал остановки
	nextID    int

	minWorkers     int
	maxWorkers     int
	scaleThreshold int // глубина очереди, при которой добавляем воркера

	wg     sync.WaitGroup // воркеры распределения
	sinkWG sync.WaitGroup // горутины-потребители приёмников
	logger *zap.SugaredLogger
}

// NewAsyncPublisher создаёт издателя с очередью bufferSize и пулом воркеров
// от minWorkers до maxWorkers, подписанным на sinks. Некорректные значения
// параметров приводятся к минимально допустимым.
func NewAsyncPublisher(bufferSize, minWorkers, maxWorkers int, logger *zap.SugaredLogger, sinks ...Sink) *AsyncPublisher {
	if minWorkers < 1 {
		minWorkers = 1
	}
	if maxWorkers < minWorkers {
		maxWorkers = minWorkers
	}
	if bufferSize < 1 {
		bufferSize = 1
	}

	p := &AsyncPublisher{
		ch:             make(chan Event, bufferSize),
		workers:        make(map[int]chan struct{}),
		minWorkers:     minWorkers,
		maxWorkers:     maxWorkers,
		scaleThreshold: max(bufferSize/2, 1),
		logger:         logger,
	}

	// Личный канал и горутина на каждый приёмник: приёмники изолированы
	// друг от друга по скорости доставки
	for _, s := range sinks {
		c := &sinkConsumer{sink: s, ch: make(chan Event, bufferSize)}
		p.consumers = append(p.consumers, c)
		p.sinkWG.Add(1)
		go p.consume(c)
	}

	// Запускаем базовый набор воркеров
	for i := 0; i < minWorkers; i++ {
		p.spawnWorker()
	}
	return p
}

// spawnWorker добавляет воркера. Вызывается с удержанием p.mu.
func (p *AsyncPublisher) spawnWorker() {
	p.nextID++
	id := p.nextID
	stop := make(chan struct{})
	p.workers[id] = stop

	p.wg.Add(1)
	go p.worker(id, stop)
}

func (p *AsyncPublisher) worker(id int, stop chan struct{}) {
	defer p.wg.Done()

	for {
		select {
		case event, ok := <-p.ch:
			if !ok {
				// канал закрыт и очередь слита — выходим
				return
			}
			p.distribute(event)

			if p.tryScaleDown(id) {
				return
			}
		case <-stop:
			return
		}
	}
}

// tryScaleDown удаляет воркера, если очередь пуста и воркеров больше минимума.
// Вызывается самим воркером после обработки события.
func (p *AsyncPublisher) tryScaleDown(id int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.workers) <= p.minWorkers || len(p.ch) > 0 {
		return false
	}
	stop, ok := p.workers[id]
	if !ok {
		return false
	}
	delete(p.workers, id)
	close(stop)

	p.logger.Debugw("audit worker removed", "workers", len(p.workers))
	return true
}

// maybeScaleUp добавляет воркера, если очередь перегружена.
func (p *AsyncPublisher) maybeScaleUp() {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed || len(p.workers) >= p.maxWorkers {
		return
	}
	if len(p.ch) < p.scaleThreshold {
		return
	}

	p.spawnWorker()
	p.logger.Debugw("audit worker added",
		"workers", len(p.workers), "queued", len(p.ch))
}

// Publish кладёт событие в очередь и не блокирует вызывающего.
func (p *AsyncPublisher) Publish(event Event) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		p.logger.Warnw("audit publisher is closed, event dropped", "metrics", event.Metrics)
		return
	}

	var queued bool
	select {
	case p.ch <- event:
		queued = true
	default:
	}
	p.mu.Unlock()

	if queued {
		p.maybeScaleUp()
	} else {
		p.logger.Warnw("audit queue is full, event dropped", "metrics", event.Metrics)
	}
}

// distribute раскладывает событие по личным каналам приёмников и не
// блокирует воркера: если канал приёмника переполнен, событие отбрасывается
// для него одного, а остальные приёмники продолжают работать в своём темпе.
func (p *AsyncPublisher) distribute(event Event) {
	for _, c := range p.consumers {
		select {
		case c.ch <- event:
		default:
			p.logger.Warnw("audit sink queue is full, event dropped",
				"sink", fmt.Sprintf("%T", c.sink), "metrics", event.Metrics)
		}
	}
}

// consume доставляет события из личного канала приёмника до его закрытия.
// Выполняется в отдельной горутине на каждый Sink.
func (p *AsyncPublisher) consume(c *sinkConsumer) {
	defer p.sinkWG.Done()
	for event := range c.ch {
		if err := c.sink.Sink(event); err != nil {
			p.logger.Errorw("audit sink failed",
				"sink", fmt.Sprintf("%T", c.sink), "error", err)
		}
	}
}

// Stop прекращает приём событий, дожидается распределения оставшейся общей
// очереди и доставки всех событий приёмниками.
func (p *AsyncPublisher) Stop() {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.ch) // воркеры дочитывают остатки и выходят по ok == false
	}
	p.mu.Unlock()

	p.wg.Wait() // воркеры разложили всё из общей очереди

	// Общая очередь пуста: закрываем личные каналы — горутины приёмников
	// дочитывают остатки и завершаются
	for _, c := range p.consumers {
		close(c.ch)
	}
	p.sinkWG.Wait()
}
