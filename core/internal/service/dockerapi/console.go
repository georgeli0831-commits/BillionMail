package docker

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/docker/docker/client"
)

var ErrConsoleUnavailable = errors.New("当前禁发控制台未连接 Docker 邮件服务")

type consoleDenyTransport struct{}

func (consoleDenyTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	// A synthetic daemon response avoids net/http adding an internal URL or
	// socket path to the user-visible error. Nothing is dialed or resolved.
	return &http.Response{
		StatusCode: http.StatusServiceUnavailable,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"message":"` + ErrConsoleUnavailable.Error() + `"}`)),
		Request:    request,
	}, nil
}

// NewConsoleAPI preserves the existing controller contract without a daemon,
// socket, environment host, proxy or network connection. Even reads are denied:
// a read-only bind mount of docker.sock is not a read-only Docker API.
func NewConsoleAPI() (*DockerAPI, error) {
	cli, err := client.NewClientWithOpts(
		client.WithHost("http://console-unavailable.invalid:2375"),
		client.WithVersion("1.47"),
		client.WithHTTPClient(&http.Client{Transport: consoleDenyTransport{}}),
	)
	if err != nil {
		return nil, err
	}
	return &DockerAPI{client: cli, containers: make(map[string]bool)}, nil
}
