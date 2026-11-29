package agent

import (
	"errors"
	"os"
)

func Enabled() bool { return os.Getenv("BILLIONMAIL_OKWHIP_MCP_ENABLED") == "true" }

func ValidateConfig() error {
	if Enabled() && (os.Getenv("BILLIONMAIL_OKWHIP_BM4_ENABLED") != "true" || os.Getenv("BILLIONMAIL_OKWHIP_U1_ENABLED") != "true") {
		return errors.New("UM requires BILLIONMAIL_OKWHIP_BM4_ENABLED=true and BILLIONMAIL_OKWHIP_U1_ENABLED=true")
	}
	return nil
}
