package v1

import "github.com/gogf/gf/v2/frame/g"

type ConfirmReq struct {
	g.Meta `path:"/okwhip/unsubscribe" method:"get" tags:"Unsubscribe" summary:"Confirm an unsubscribe request without mutation"`
}
type SubmitReq struct {
	g.Meta `path:"/okwhip/unsubscribe" method:"post" tags:"Unsubscribe" summary:"Public one-click or browser-confirmed unsubscribe"`
}
type PublicRes struct{}
