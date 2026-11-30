package docker

import (
	"billionmail-core/internal/service/outboundpolicy"
	"context"
	"strings"
	"testing"
)

func TestNewDockerAPIBlockedFactoryIgnoresEnvironment(t *testing.T) {
	for _, value := range []string{"", "false", "TRUE", " true "} {
		t.Run(value, func(t *testing.T) {
			t.Setenv(outboundpolicy.EnvDeliveryEnabled, value)
			t.Setenv("DOCKER_HOST", "not-a-valid-daemon-host:fixture")
			api, err := NewDockerAPI()
			if err != nil {
				t.Fatalf("console constructor consulted DOCKER_HOST: %v", err)
			}
			defer api.Close()
			_, readErr := api.ListContainers(context.Background())
			mutateErr := api.RestartContainer(context.Background(), "synthetic-container")
			for _, operationErr := range []error{readErr, mutateErr} {
				if operationErr == nil || !strings.Contains(operationErr.Error(), ErrConsoleUnavailable.Error()) {
					t.Fatalf("operation escaped local refusal: %v", operationErr)
				}
				if strings.Contains(operationErr.Error(), "daemon-host") {
					t.Fatal("environment host reached the Docker SDK")
				}
			}
		})
	}
}

func TestConsoleAPIRefusesReadAndMutationWithoutDaemon(t *testing.T) {
	// Neither this deliberately unusable host nor its socket is consulted.
	t.Setenv("DOCKER_HOST", "unix:///unavailable-test-only/docker.sock")
	api, err := NewConsoleAPI()
	if err != nil {
		t.Fatal(err)
	}
	defer api.Close()
	ctx := context.Background()
	_, readErr := api.ListContainers(ctx)
	mutateErr := api.RestartContainer(ctx, "synthetic-container")
	for _, err := range []error{readErr, mutateErr} {
		if err == nil || !strings.Contains(err.Error(), ErrConsoleUnavailable.Error()) {
			t.Fatalf("Docker operation was not locally refused: %v", err)
		}
		if strings.Contains(err.Error(), "unavailable-test-only") {
			t.Fatal("console Docker client used the environment socket")
		}
		if strings.Contains(err.Error(), "console-unavailable.invalid") {
			t.Fatal("internal transport URL leaked into the user-facing error")
		}
	}
}
