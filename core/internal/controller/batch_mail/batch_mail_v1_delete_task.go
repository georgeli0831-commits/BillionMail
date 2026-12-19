package batch_mail

import (
	"billionmail-core/internal/consts"
	"billionmail-core/internal/service/batch_mail"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/public"
	"context"
	"github.com/gogf/gf/v2/errors/gerror"

	"billionmail-core/api/batch_mail/v1"
)

func (c *ControllerV1) DeleteTask(ctx context.Context, req *v1.DeleteTaskReq) (res *v1.DeleteTaskRes, err error) {
	res = &v1.DeleteTaskRes{}

	task, err := batch_mail.GetTaskInfo(ctx, req.Id)
	if err != nil || task == nil || task.Id == 0 {
		res.SetError(gerror.New(public.LangCtx(ctx, "The task does not exist.")))
		return res, nil
	}
	if bulkmail.ManagedTask(task.TaskName) {
		res.SetError(gerror.New("客户群发任务保留历史记录，进行中的任务可以暂停"))
		return res, nil
	}
	err = batch_mail.DeleteTask(ctx, req.Id)
	if err != nil {
		res.Code = 500
		res.SetError(gerror.New(public.LangCtx(ctx, "Failed to delete task {}", err.Error())))
		return
	}
	_ = public.WriteLog(ctx, public.LogParams{
		Type: consts.LOGTYPE.Task,
		Log:  "Delete task :" + task.Subject + " successfully",
		Data: task,
	})

	res.SetSuccess(public.LangCtx(ctx, "Task deleted successfully"))
	return
}
