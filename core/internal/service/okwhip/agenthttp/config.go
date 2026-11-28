package agenthttp

import (
	"errors"
	"net"
	"os"
	"strconv"
)

// The agent listener is separate from the console; its host is not configurable.
func AddressFromEnv() (string, error) {
	port := 18951
	if value := os.Getenv("BILLIONMAIL_OKWHIP_MCP_AGENT_PORT"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1024 || parsed > 65535 {
			return "", errors.New("invalid MCP agent port")
		}
		port = parsed
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), nil
}
