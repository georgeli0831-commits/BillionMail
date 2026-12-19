package agenthttp

import (
	v1 "billionmail-core/api/batch_mail/v1"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/console"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"billionmail-core/internal/service/okwhip/strictjson"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/whatsappacquire"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

func hash(value interface{}) string {
	raw, _ := json.Marshal(value)
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func execute(ctx context.Context, db gdb.DB, identity agent.Identity, tool string, raw json.RawMessage) (interface{}, error) {
	if authz.IsLocalSearchAction(authz.Action(tool)) {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, localSearchTimeout)
		defer cancel()
	}
	var arguments interface{}
	if json.Unmarshal(raw, &arguments) != nil {
		arguments = string(raw)
	}
	store := agent.NewStore(db)
	call, err := store.ReserveCall(ctx, identity, tool, hash(arguments))
	if err != nil {
		return nil, err
	}
	result, write, err := run(ctx, db, identity.Principal, call, tool, raw)
	if err != nil {
		failExecution(ctx, store, call, tool, err)
		return nil, err
	}
	if !write {
		if err = store.CompleteRead(ctx, call, "sha256:"+hash(result)); err != nil {
			failExecution(ctx, store, call, tool, err)
			return nil, err
		}
	}
	return result, nil
}

// New search work and its synchronous audit cleanup share one deadline.
// Once cancelled, leave the attempt/audit reservation visibly uncertain.
// Legacy tools retain their original bounded independent failure cleanup.
func failExecution(ctx context.Context, store *agent.Store, call agent.Call, tool string, cause error) {
	if authz.IsLocalSearchAction(authz.Action(tool)) {
		if ctx.Err() == nil {
			_ = store.FailCall(ctx, call, code(cause))
		}
		return
	}
	failureCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_ = store.FailCall(failureCtx, call, code(cause))
}

func run(ctx context.Context, db gdb.DB, principal authz.Principal, call agent.Call, tool string, raw json.RawMessage) (interface{}, bool, error) {
	if err := acquisitionGuard(ctx, db, principal, call, authz.Action(tool), raw); err != nil {
		return nil, false, err
	}
	if err := importGuard(ctx, db, principal, call, authz.Action(tool), raw); err != nil {
		return nil, false, err
	}
	if authz.IsDraftAction(authz.Action(tool)) {
		return executeDraft(ctx, db, principal, call, authz.Action(tool), raw)
	}
	if authz.IsCustomerAuditExecAction(authz.Action(tool)) {
		return executeCustomerAuditExec(ctx, db, principal, call, authz.Action(tool), raw)
	}
	if authz.IsCustomerAuditAction(authz.Action(tool)) {
		return executeCustomerAudit(ctx, db, principal, authz.Action(tool), raw)
	}
	if authz.IsLocalSearchAction(authz.Action(tool)) {
		result, err := executeLocalSearch(ctx, db, principal, call, authz.Action(tool), raw)
		return result, false, err
	}
	if authz.IsWhatsAppAcquisitionAction(authz.Action(tool)) {
		return executeAcquisition(ctx, db, principal, call, authz.Action(tool), raw)
	}
	if authz.IsWhatsAppAction(authz.Action(tool)) {
		return executeWhatsApp(ctx, db, principal, call, authz.Action(tool), raw)
	}
	if authz.IsSourcingAction(authz.Action(tool)) {
		return sourcingconsole.Execute(ctx, db, principal, authz.Action(tool), raw, func(ctx context.Context, tx gdb.TX, result any) error {
			if authz.IsImportClient(principal.ClientID) {
				if err := importLiveTx(tx, principal, authz.Action(tool)); err != nil {
					return err
				}
			}
			return finishCall(ctx, tx, principal, authz.Action(tool), call, "sha256:"+hash(result))
		})
	}
	service := console.New(db)
	switch authz.Action(tool) {
	case authz.MailHealthSummary:
		if err := strict(raw, &struct{}{}); err != nil {
			return nil, false, err
		}
		report, err := service.MailHealthSummary(ctx, principal)
		if err != nil {
			return nil, false, err
		}
		return report, false, nil
	case authz.SuppressionCheck:
		var args checkArgs
		if err := strict(raw, &args); err != nil {
			return nil, false, err
		}
		if len(args.Recipient) == 0 || len(args.Recipient) > 320 {
			return nil, false, agent.ErrInvalid
		}
		result, err := service.CheckSuppression(ctx, principal, args.Recipient)
		return result, false, err
	case authz.SuppressionAdd:
		var args addArgs
		if err := strict(raw, &args); err != nil {
			return nil, false, err
		}
		result, err := service.AddSuppression(ctx, principal, suppression.Input{Kind: args.Kind, Value: args.Value, Reason: args.Reason}, args.IdempotencyKey, func(ctx context.Context, tx gdb.TX, result suppression.Result) error {
			if len(result.Entries) != 1 || result.Entries[0].ID <= 0 {
				return agent.ErrUnavailable
			}
			return agent.FinishTx(ctx, tx, call, fmt.Sprintf("suppression:%d", result.Entries[0].ID))
		})
		return result, true, err
	case authz.TaskOverview, authz.APIOverviewStats:
		var args timeArgs
		if err := strict(raw, &args); err != nil {
			return nil, false, err
		}
		start, end, err := boundTimes(args.StartTime, args.EndTime)
		if err != nil {
			return nil, false, err
		}
		if tool == string(authz.TaskOverview) {
			result, err := service.TaskOverview(ctx, principal, &v1.TaskOverviewReq{StartTime: int(start), EndTime: int(end)})
			if err != nil {
				return nil, false, err
			}
			if result == nil || !result.Success {
				return nil, false, agent.ErrUnavailable
			}
			return result.Data, false, nil
		}
		result, err := service.APIOverviewStats(ctx, principal, &v1.ApiOverviewStatsReq{StartTime: int(start), EndTime: int(end)})
		if err != nil {
			return nil, false, err
		}
		if result == nil || !result.Success {
			return nil, false, agent.ErrUnavailable
		}
		return result.Data, false, nil
	case authz.TaskSendCountSummary:
		var args countArgs
		if err := strict(raw, &args); err != nil {
			return nil, false, err
		}
		if args.TaskID < 1 || args.TaskID > 2147483647 {
			return nil, false, agent.ErrInvalid
		}
		start, end, err := boundTimes(args.StartTime, args.EndTime)
		if err != nil {
			return nil, false, err
		}
		result, err := service.TaskSendCountSummary(ctx, principal, &v1.GetTaskSendCountReq{TaskId: args.TaskID, StartTime: start, EndTime: end})
		return result, false, err
	}
	return nil, false, agent.ErrForbidden
}

func code(err error) string {
	if result, ok := whatsappCode(err); ok {
		return result
	}
	var invalid *suppression.ValidationError
	var sourcingInvalid *sourcing.ValidationError
	if errors.As(err, &sourcingInvalid) || errors.Is(err, strictjson.ErrInvalid) || errors.Is(err, sourcing.ErrNotFound) || errors.Is(err, sourcingsearch.ErrNotFound) || errors.Is(err, sourcingai.ErrInvalid) || errors.Is(err, sourcingai.ErrNotFound) || errors.Is(err, whatsappacquire.ErrNotFound) {
		return "INVALID_ARGUMENT"
	}
	if errors.Is(err, sourcing.ErrConflict) || errors.Is(err, sourcingsearch.ErrConflict) || errors.Is(err, sourcingai.ErrConflict) || errors.Is(err, whatsappacquire.ErrConflict) {
		return "CONFLICT"
	}
	if errors.Is(err, authz.ErrActionDenied) {
		return "FORBIDDEN"
	}
	if errors.Is(err, sourcing.ErrDisabled) || errors.Is(err, sourcingsearch.ErrDisabled) || errors.Is(err, sourcingai.ErrDisabled) || errors.Is(err, whatsappacquire.ErrDisabled) {
		return "UNAVAILABLE"
	}
	if errors.Is(err, sourcingsearch.ErrNotConfigured) || errors.Is(err, sourcingai.ErrNotConfigured) {
		return "NOT_CONFIGURED"
	}
	if errors.Is(err, sourcingai.ErrBudget) || errors.Is(err, sourcingai.ErrUsage) {
		return "BUDGET_REACHED"
	}
	if errors.Is(err, sourcingsearch.ErrStorageRightsRequired) {
		return "STORAGE_RIGHTS_REQUIRED"
	}
	if errors.As(err, &invalid) || suppression.IsRecipientError(err) {
		return "INVALID_ARGUMENT"
	}
	return agent.Code(err)
}
