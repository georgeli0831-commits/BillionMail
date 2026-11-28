package console

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"errors"
	"fmt"
)

type TaskSendCountSummaryData struct {
	SuppressedCount *int    `json:"suppressed_count,omitempty"`
	TaskId          int     `json:"task_id"`
	StartTime       int64   `json:"start_time"`
	EndTime         int64   `json:"end_time"`
	TotalSent       int     `json:"total_sent"`
	MaxPerMinute    int     `json:"max_per_minute"`
	AvgPerMinute    float64 `json:"avg_per_minute"`
}

// TaskSendCountSummary uses the same application query and policy as the UI,
// but deliberately omits the potentially large minute_details array.
func (s *Service) TaskSendCountSummary(ctx context.Context, principal authz.Principal, req *v1.GetTaskSendCountReq) (*TaskSendCountSummaryData, error) {
	result, err := s.TaskSendCount(ctx, principal, req)
	if err != nil {
		return nil, err
	}
	if result == nil || !result.Success || result.Data == nil {
		return nil, errors.New("task statistics unavailable")
	}
	data := result.Data
	return &TaskSendCountSummaryData{SuppressedCount: data.SuppressedCount,
		TaskId: data.TaskId, StartTime: data.StartTime, EndTime: data.EndTime,
		TotalSent: data.TotalSent, MaxPerMinute: data.MaxPerMinute, AvgPerMinute: data.AvgPerMinute}, nil
}

func (s *Service) taskInfo(ctx context.Context, taskID int) (*entity.EmailTask, error) {
	var task entity.EmailTask
	err := s.DB.Model("email_tasks").Ctx(ctx).Where("id", taskID).
		Fields("*, tag_ids as TagIdsRaw").Scan(&task)
	if err != nil {
		return nil, fmt.Errorf("failed to get task info: %w", err)
	}
	return &task, nil
}
