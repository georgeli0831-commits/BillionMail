// Okwhip modification, 2026-11-28: no independent sending path or SMTP transport.
package okwhip

import (
	batchv1 "billionmail-core/api/batch_mail/v1"
	v1 "billionmail-core/api/okwhip/v1"
	"billionmail-core/internal/controller/batch_mail"
	service "billionmail-core/internal/service/okwhip"
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gogf/gf/v2/frame/g"
)

type ControllerV1 struct{}

func NewV1() *ControllerV1 { return &ControllerV1{} }

func (c *ControllerV1) SendMany(ctx context.Context, req *v1.SendManyReq) (*v1.SendManyRes, error) {
	res := &v1.SendManyRes{}
	if !service.Enabled() {
		if request := g.RequestFromCtx(ctx); request != nil {
			request.Response.WriteStatus(http.StatusNotFound)
			return nil, nil
		}
		res.Code = 404
		res.SetError(errors.New("BM1 is disabled"))
		return res, nil
	}
	if policyErr := outboundpolicy.RequireMessages(); policyErr != nil {
		res.Code = 503
		res.SetError(policyErr)
		return res, nil
	}
	// GoFrame may coerce numeric JSON fields to strings during binding. Decode
	// this new endpoint strictly before any item is processed by SendSingle.
	if request := g.RequestFromCtx(ctx); request != nil {
		body := request.GetBody()
		decoded := &v1.SendManyReq{}
		if len(body) > 2*1024*1024 || json.Unmarshal(body, decoded) != nil {
			res.Code = 1003
			res.SetError(errors.New("Invalid send_many JSON body"))
			return res, nil
		}
		decoded.APIKey = req.APIKey
		req = decoded
	}
	results, err := service.SendMany(ctx, req.Items, func(ctx context.Context, item service.Item) service.ItemResult {
		result, sendErr := batch_mail.SendSingle(ctx, &batchv1.ApiMailSendReq{
			ApiKey: req.APIKey, Addresser: req.Addresser, Recipient: item.Recipient,
			Attribs: item.Attribs, ExternalID: item.ExternalID,
		})
		if sendErr != nil {
			return service.ItemResult{Code: 1005, Error: "Failed to queue recipient"}
		}
		itemResult := service.ItemResult{OK: result.Success, Code: result.Code}
		if !result.Success {
			itemResult.Error = result.Msg
		}
		if ids, ok := result.Data.(service.Identifiers); ok {
			itemResult.LogID, itemResult.MessageID = ids.LogID, ids.MessageID
		}
		return itemResult
	})
	if err != nil {
		res.Code = 1003
		res.SetError(err)
		return res, nil
	}
	res.Data = results
	res.SetSuccess("Send requests processed; successful items are queued, not delivered")
	return res, nil
}
