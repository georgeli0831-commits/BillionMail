package agenthttp

import "billionmail-core/internal/service/okwhip/sourcingconsole"

func acquisitionSchema(args any) map[string]any { return sourcingconsole.ArgumentSchema(args) }
