package v1

import (
	"billionmail-core/utility/types/api_v1"
	"github.com/gogf/gf/v2/frame/g"
)

// The shared adapter decodes the authenticated body using exact nested contracts.
type MetadataReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/metadata" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppMetadata"`
}
type IdentitiesListReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/identities/list" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppIdentitiesList"`
}
type IdentitiesGetReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/identities/get" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppIdentitiesGet"`
}
type IdentitiesCreateReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/identities/create" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppIdentitiesCreate"`
}
type IdentitiesUpdateReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/identities/update" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppIdentitiesUpdate"`
}
type IdentitiesConsentReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/identities/consent" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppIdentitiesConsent"`
}
type IdentitiesBlockReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/identities/block" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppIdentitiesBlock"`
}
type NotesAddReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/notes/add" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppNotesAdd"`
}
type DraftsSaveReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/drafts/save" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppDraftsSave"`
}
type TasksSaveReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/tasks/save" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppTasksSave"`
}
type TasksCompleteReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/tasks/complete" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppTasksComplete"`
}
type TimelineListReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/timeline/list" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppTimelineList"`
}
type DraftsListReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/drafts/list" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppDraftsList"`
}
type TasksListReq struct {
	g.Meta `path:"/okwhip/v1/whatsapp/tasks/list" method:"post" tags:"WhatsApp人工工作区" summary:"WhatsAppTasksList"`
}

type Response struct{ api_v1.StandardRes }
