package audit

import "time"

// Event — формат события аудита.
type Event struct {
	TS        int64    `json:"ts"`         // unix timestamp события
	Metrics   []string `json:"metrics"`    // наименования полученных метрик
	IPAddress string   `json:"ip_address"` // IP входящего запроса
}

// NewEvent создаёт событие с текущим временем.
func NewEvent(metrics []string, ip string) Event {
	return Event{
		TS:        time.Now().Unix(),
		Metrics:   metrics,
		IPAddress: ip,
	}
}
