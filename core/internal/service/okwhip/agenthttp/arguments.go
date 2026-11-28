package agenthttp

import (
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/strictjson"
	"encoding/json"
	"time"
)

type checkArgs struct {
	Recipient string `json:"recipient"`
}
type addArgs struct {
	Kind           string `json:"kind"`
	Value          string `json:"value"`
	Reason         string `json:"reason"`
	IdempotencyKey string `json:"idempotency_key"`
}
type timeArgs struct {
	StartTime int64 `json:"start_time"`
	EndTime   int64 `json:"end_time"`
}
type countArgs struct {
	TaskID    int   `json:"task_id"`
	StartTime int64 `json:"start_time"`
	EndTime   int64 `json:"end_time"`
}

func strict(raw json.RawMessage, target interface{}) error {
	if strictjson.Decode(raw, target) != nil {
		return agent.ErrInvalid
	}
	return nil
}

func boundTimes(start, end int64) (int64, int64, error) {
	if start < 0 || end < 0 || start > 4102444800 || end > 4102444800 {
		return 0, 0, agent.ErrInvalid
	}
	if end == 0 {
		end = time.Now().Unix()
	}
	if start == 0 {
		start = end - 7*86400
	}
	if start <= 0 || end < start || end-start > 31*86400 {
		return 0, 0, agent.ErrInvalid
	}
	return start, end, nil
}
