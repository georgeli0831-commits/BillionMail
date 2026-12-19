package main

import (
	"os"

	_ "billionmail-core/internal/packed"
	_ "github.com/gogf/gf/contrib/drivers/pgsql/v2"
	_ "github.com/gogf/gf/contrib/nosql/redis/v2"
	"github.com/gogf/gf/v2/os/gctx"

	"billionmail-core/internal/cmd"
	"billionmail-core/internal/service/okwhip/aicheck"
)

func main() {
	if handled, code := aicheck.Run(os.Args[1:], os.Stdout); handled {
		os.Exit(code)
	}
	cmd.Main.Run(gctx.GetInitCtx())
}
