package cmd

import (
	docker "billionmail-core/internal/service/dockerapi"
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"strings"
	"testing"
)

func TestB2ConsoleInitializationDoesNotNeedDockerOrMailServices(t *testing.T) {
	t.Setenv(outboundpolicy.EnvDeliveryEnabled, "false")
	t.Setenv("DOCKER_HOST", "not-a-valid-docker-host")
	api, err := initializeMailInfrastructure(context.Background())
	if err != nil || api == nil {
		t.Fatalf("console initialization attempted the configured Docker host: %v", err)
	}
	defer api.Close()
	_, err = api.ListContainers(context.Background())
	if err == nil || !strings.Contains(err.Error(), docker.ErrConsoleUnavailable.Error()) {
		t.Fatalf("console API did not explicitly reject mail service access: %v", err)
	}
}
