package settings

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"github.com/gogf/gf/os/gtimer"
	"os"
	"path/filepath"
	"time"

	"billionmail-core/api/settings/v1"
	"billionmail-core/internal/consts"
	"billionmail-core/internal/service/public"
	"github.com/gogf/gf/v2/errors/gerror"
)

func (c *ControllerV1) SetSSLConfig(ctx context.Context, req *v1.SetSSLConfigReq) (res *v1.SetSSLConfigRes, err error) {
	res = &v1.SetSSLConfigRes{}

	certPath := public.AbsPath(filepath.Join(consts.SSL_PATH, "cert.pem"))
	keyPath := public.AbsPath(filepath.Join(consts.SSL_PATH, "key.pem"))

	// A redacted, untouched form must never delete the installed certificate.
	if req.CertData == "" && req.KeyData == "" {
		res.Code = 400
		res.SetError(gerror.New("a new certificate and matching private key are required"))
		return res, nil
	}
	if _, err := tls.X509KeyPair([]byte(req.CertData), []byte(req.KeyData)); err != nil {
		res.Code = 400
		res.SetError(gerror.New("a valid matching certificate and private key are required"))
		return res, nil
	}

	// Verify certificate data
	block, _ := pem.Decode([]byte(req.CertData))
	if block == nil {
		res.Code = 400
		res.SetError(gerror.New(public.LangCtx(ctx, "Invalid certificate data: {}", err)))
		return res, nil
	}

	// Verify certificate format
	if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		res.Code = 400
		res.SetError(gerror.New(public.LangCtx(ctx, "Invalid certificate format: {}", err)))
		return res, nil
	}

	// Verify private key data
	block, _ = pem.Decode([]byte(req.KeyData))
	if block == nil {
		res.Code = 400
		res.SetError(gerror.New(public.LangCtx(ctx, "Invalid private key data: {}", err)))
		return res, nil
	}

	// Ensure the certificate directory exists
	if err := os.MkdirAll(filepath.Dir(certPath), 0755); err != nil {
		res.Code = 500
		res.SetError(gerror.New(public.LangCtx(ctx, "Failed to create certificate directory: {}", err)))
		return res, nil
	}

	// Write the new certificate file
	if err := os.WriteFile(certPath, []byte(req.CertData), 0644); err != nil {
		res.Code = 500
		res.SetError(gerror.New(public.LangCtx(ctx, "Failed to save certificate file: {}", err)))
		return res, nil
	}

	// Write the new private key file
	if err := os.WriteFile(keyPath, []byte(req.KeyData), 0600); err != nil {
		// If the private key writing fails, the already written certificate file needs to be deleted
		_ = os.Remove(certPath)
		res.Code = 500
		res.SetError(gerror.New(public.LangCtx(ctx, "Failed to save private key file: {}", err)))
		return res, nil
	}
	// Restart the container
	gtimer.AddOnce(500*time.Millisecond, func() {
		err = public.DockerApiFromCtx(ctx).RestartContainerByName(context.Background(), consts.SERVICES.Core)
		if err != nil {
			return
		}
	})

	_ = public.WriteLog(ctx, public.LogParams{
		Type: consts.LOGTYPE.Settings,
		Log:  "SSL certificate updated successfully",
		Data: map[string]interface{}{
			"certificate_sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(req.CertData))),
			"has_key":            true,
		},
	})

	res.SetSuccess(public.LangCtx(ctx, "SSL certificate updated successfully"))
	return res, nil
}
