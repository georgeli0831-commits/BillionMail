package relay

import (
	"billionmail-core/internal/model/entity"
	"billionmail-core/internal/service/mail_service"
	"billionmail-core/internal/service/outboundpolicy"
	"billionmail-core/internal/service/public"
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/os/gcache"
	"os"
	"sync"
	"time"
)

// Cache instance for storing SMTP connection states.
var smtpStatusCache = gcache.New()

// Cache expiration time (5 minutes).
const smtpStatusCacheExpire = 5 * time.Minute

// SMTP status cache key format.
func smtpConnectionCacheKey(host, port, user, password string, options SmtpTestOptions) string {
	method, _ := mail_service.SMTPAuthMethod(options.AuthMethod, user)
	sum := sha256.Sum256([]byte(fmt.Sprintf("%q", []string{host, port, user, password, method, options.HeloName, fmt.Sprint(options.SkipTLSVerify), os.Getenv(mail_service.SMTPCAFileEnv)})))
	return fmt.Sprintf("smtp_status:%x", sum)
}

// SmtpConnectionStatus Represents the SMTP connection status.
type SmtpConnectionStatus struct {
	Status   bool   `json:"status"`   // Whether the connection was successful.
	Msg      string `json:"msg"`      // Status description.
	LastTime int64  `json:"lastTime"` // Last test time (Unix timestamp).
}

// SmtpConnectionTestResult Complete SMTP connection test result.
type SmtpConnectionTestResult struct {
	Success         bool   // Whether the connection test was successful.
	Message         string // Connection test result message.
	ServerInfo      string // Server information (server welcome message).
	TlsStatus       string // TLS status (enabled and type).
	AuthStatus      string // Authentication status (success, failure, or unauthenticated).
	ConnectionTime  int64  // Time to establish the connection (milliseconds).
	SupportedAuth   string // Authentication methods supported by the server.
	RecommendConfig bool   // Whether this configuration is recommended.
}

// SmtpTestOptions keeps the original form's authentication and HELO semantics.
type SmtpTestOptions struct {
	AuthMethod    string
	HeloName      string
	SkipTLSVerify int
}

// TestSmtpConnection verifies TLS/authentication only; it never submits mail.
func TestSmtpConnection(host, port, user, password string) *SmtpConnectionTestResult {
	// Legacy operational alerts submit using EmailSender's PLAIN default. The
	// original relay form uses the options path and its explicit chosen method.
	method := "NONE"
	if user != "" {
		method = "PLAIN"
	}
	return TestSmtpConnectionWithOptions(host, port, user, password, SmtpTestOptions{AuthMethod: method})
}

func TestSmtpConnectionWithOptions(host, port, user, password string, options SmtpTestOptions) *SmtpConnectionTestResult {
	result := &SmtpConnectionTestResult{}
	if err := outboundpolicy.Require(); err != nil {
		result.Message = err.Error()
		return result // Do not hash/cache supplied credentials while blocked.
	}
	defer func() {
		status := &SmtpConnectionStatus{Status: result.Success, Msg: result.Message, LastTime: time.Now().Unix()}
		_ = smtpStatusCache.Set(context.Background(), smtpConnectionCacheKey(host, port, user, password, options), status, smtpStatusCacheExpire)
	}()
	start := time.Now()
	if err := ValidateSMTPCredentialText(user, password); err != nil {
		result.Message = err.Error()
		return result
	}
	if err := ValidateRelayTLSSettings(host, port, user, options.AuthMethod, options.HeloName, options.SkipTLSVerify); err != nil {
		result.Message = err.Error()
		return result
	}
	method, _ := mail_service.SMTPAuthMethod(options.AuthMethod, user)
	if method != "NONE" && (user == "" || password == "") {
		result.Message = "SMTP authentication requires username and password"
		return result
	}
	sender := mail_service.NewEmailSender()
	sender.Host, sender.Port, sender.UserName, sender.Password = host, port, user, password
	sender.AuthMethod, sender.HeloName, sender.RequireTLS = method, options.HeloName, true
	defer sender.Close()
	if err := sender.Connect(); err != nil {
		result.Message = fmt.Sprintf("SMTP connection failed: %v", err)
		return result
	}
	result.Success, result.Message = true, "SMTP connection test succeeded."
	result.ConnectionTime = time.Since(start).Milliseconds()
	result.TlsStatus = "Certificate chain and relay hostname verified (TLS 1.2 or newer)."
	if method == "NONE" {
		result.AuthStatus = "No authentication selected (NONE)."
	} else {
		result.AuthStatus = "Selected authentication succeeded: " + method
	}
	result.RecommendConfig = result.ConnectionTime < 1000
	return result
}

// UpdateRelayStatus Periodically updates the SMTP connection status of all relay configurations.
func UpdateRelayStatus(ctx context.Context) {
	if !outboundpolicy.Enabled() {
		return
	}
	g.Log().Debug(ctx, "Starting periodic update of SMTP connection statuses...")

	// Query all active relay configurations.
	var relayConfigs []*entity.BmRelay
	err := g.DB().Model("bm_relay").Where("active", 1).Scan(&relayConfigs)
	if err != nil {
		//g.Log().Error(ctx, "Failed to query relay configurations:", err)
		return
	}

	if len(relayConfigs) == 0 {
		//g.Log().Debug(ctx, "No active relay configurations found, skipping SMTP status update.")
		return
	}

	//g.Log().Debugf(ctx, "Found %d active relay configurations, starting to check SMTP connection statuses.", len(relayConfigs))

	// Use WaitGroup to wait for all checks to complete.
	var wg sync.WaitGroup
	// Limit concurrency to avoid establishing too many connections simultaneously.
	semaphore := make(chan struct{}, 5)

	for _, config := range relayConfigs {
		wg.Add(1)

		// Use goroutines for concurrent checks.
		go func(cfg *entity.BmRelay) {
			defer wg.Done()

			// Acquire semaphore to limit concurrency.
			semaphore <- struct{}{}
			defer func() { <-semaphore }()

			// Decrypt password.
			if !outboundpolicy.Enabled() {
				return
			}
			password, err := DecryptPassword1(ctx, cfg.AuthPassword)
			if err != nil {
				g.Log().Warningf(ctx, "Failed to decrypt password for relay configuration ID=%d: %v", cfg.Id, err)
				return
			}

			// Perform SMTP connection check.
			options := SmtpTestOptions{AuthMethod: cfg.AuthMethod, HeloName: cfg.HeloName, SkipTLSVerify: cfg.SkipTlsVerify}
			status := checkSmtpConnectionImpl(cfg.RelayHost, cfg.RelayPort, cfg.AuthUser, password, options)

			// Generate cache key.
			cacheKey := smtpConnectionCacheKey(cfg.RelayHost, cfg.RelayPort, cfg.AuthUser, password, options)

			// Store result in cache.
			err = smtpStatusCache.Set(ctx, cacheKey, status, smtpStatusCacheExpire)
			if err != nil {
				g.Log().Warningf(ctx, "Failed to cache SMTP status for relay configuration ID=%d: %v", cfg.Id, err)
			}

			g.Log().Debugf(ctx, "Updated SMTP status for relay configuration (ID=%d, Host=%s:%s): %v - %s",
				cfg.Id, cfg.RelayHost, cfg.RelayPort, status.Status, status.Msg)
		}(config)
	}

	// Wait for all checks to complete.
	wg.Wait()
	g.Log().Debug(ctx, "All SMTP connection statuses have been updated.")
}

// CheckSmtpConnection
func CheckSmtpConnection(ctx context.Context, host, port, user, password string, opts ...SmtpTestOptions) *SmtpConnectionStatus {
	if err := outboundpolicy.Require(); err != nil {
		return &SmtpConnectionStatus{Msg: err.Error()}
	}
	options := SmtpTestOptions{}
	if len(opts) > 0 {
		options = opts[0]
	}
	cacheKey := smtpConnectionCacheKey(host, port, user, password, options)

	if v, err := smtpStatusCache.Get(ctx, cacheKey); err == nil && v != nil {
		var status SmtpConnectionStatus
		if err := v.Scan(&status); err == nil {
			return &status
		}
	}

	return &SmtpConnectionStatus{
		Status:   false,
		Msg:      "Status unknown (under check)",
		LastTime: time.Now().Unix(),
	}
}

// checkSmtpConnectionImpl Actual implementation of SMTP connection checking.
func checkSmtpConnectionImpl(host, port, user, password string, options SmtpTestOptions) *SmtpConnectionStatus {
	status := &SmtpConnectionStatus{
		Status:   false,
		Msg:      "Not checked",
		LastTime: time.Now().Unix(),
	}

	ret := TestSmtpConnectionWithOptions(host, port, user, password, options)

	if !ret.Success {
		status.Msg = ret.Message
		return status
	}

	// All checks passed
	status.Status = true
	status.Msg = public.Lang("Connection normal")
	return status
}

func DecryptPassword1(ctx context.Context, encryptedHex string) (string, error) {

	password, err := DecryptPassword(ctx, encryptedHex)
	if password == "" {
		password = "********"
	}
	return password, err
}
