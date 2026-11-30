package cmd

import (
	"billionmail-core/internal/consts"
	docker "billionmail-core/internal/service/dockerapi"
	"billionmail-core/internal/service/outboundpolicy"
	"billionmail-core/internal/service/public"
	"billionmail-core/internal/service/rspamd"
	"context"

	"github.com/gogf/gf/v2/frame/g"
)

func initializeMailInfrastructure(ctx context.Context) (*docker.DockerAPI, error) {
	if !outboundpolicy.Enabled() {
		return docker.NewConsoleAPI()
	}
	dk, err := docker.NewDockerAPI()
	if err != nil {
		return nil, err
	}
	container, err := dk.GetContainerByName(ctx, consts.SERVICES.Core)
	if err == nil && container.Labels != nil {
		if workingDir := container.Labels["com.docker.compose.project.working_dir"]; workingDir != "" {
			public.HostWorkDir = workingDir
		}
	}
	if err := rspamd.InitWorkerController(); err != nil {
		g.Log().Warning(ctx, "rspamd init failed ", err)
	}
	return dk, nil
}
