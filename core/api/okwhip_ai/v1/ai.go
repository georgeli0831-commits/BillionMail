package v1

import "github.com/gogf/gf/v2/frame/g"

type StartReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/ai/start" method:"post" tags:"客户研判" summary:"创建有界研判任务"`
}
type GetReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/ai/get" method:"post" tags:"客户研判" summary:"读取研判任务状态"`
}
type ResultReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/ai/result" method:"post" tags:"客户研判" summary:"读取研判引用与结果"`
}
type CancelReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/ai/cancel" method:"post" tags:"客户研判" summary:"取消后续研究"`
}
type MetadataReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/ai/metadata" method:"post" tags:"客户研判" summary:"读取模型是否配置"`
}
