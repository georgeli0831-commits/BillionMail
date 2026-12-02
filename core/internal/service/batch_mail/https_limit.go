package batch_mail

import (
	"context"
	"errors"
	"time"

	"billionmail-core/internal/service/okwhip/mailprovider"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// ResumeManagedHTTPSCampaign is used by the existing pause/resume UI. The
// scheduler starts the campaign on its next tick after this explicit resume.
func ResumeManagedHTTPSCampaign(ctx context.Context, taskID int) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := g.DB().Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if err := mailprovider.CheckCampaignLimitTx(ctx, tx); err != nil {
			return err
		}
		result, err := tx.Ctx(ctx).Exec(`UPDATE email_tasks t SET pause=0,task_process=1
 WHERE t.id=? AND t.pause=1 AND t.task_process IN (1,3)
 AND EXISTS (SELECT 1 FROM okwhip_bulk_campaigns c WHERE c.task_id=t.id)`, taskID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("群发任务状态已经变化，请刷新后重试")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if executor := GetTaskExecutor(taskID); executor != nil && executor.isPaused.Swap(false) && executor.IsRunning() {
		select {
		case executor.resumeChan <- struct{}{}:
		default:
		}
	}
	return nil
}
