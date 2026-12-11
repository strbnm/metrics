package audit

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvent_JSONFormat(t *testing.T) {
	ev := Event{
		Ts:        12345678,
		Metrics:   []string{"Alloc", "Frees"},
		IPAddress: "192.168.0.42",
	}

	data, err := json.Marshal(ev)
	require.NoError(t, err)

	assert.JSONEq(t,
		`{"ts":12345678,"metrics":["Alloc","Frees"],"ip_address":"192.168.0.42"}`,
		string(data))
}

func TestNewEvent(t *testing.T) {
	before := time.Now().Unix()

	ev := NewEvent([]string{"Alloc"}, "192.168.0.42")

	after := time.Now().Unix()

	assert.Equal(t, []string{"Alloc"}, ev.Metrics)
	assert.Equal(t, "192.168.0.42", ev.IPAddress)
	assert.GreaterOrEqual(t, ev.Ts, before)
	assert.LessOrEqual(t, ev.Ts, after)
}
