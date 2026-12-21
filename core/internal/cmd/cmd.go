package cmd

import (
	"billionmail-core/internal/consts"
	"billionmail-core/internal/controller/campaign"
	"billionmail-core/internal/controller/middleware"
	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/database_initialization"
	"billionmail-core/internal/service/maillog_stat"
	"billionmail-core/internal/service/middlewares"
	"billionmail-core/internal/service/okwhip/abtracking"
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/agenthttp"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/outreach"
	"billionmail-core/internal/service/okwhip/routes"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"billionmail-core/internal/service/okwhip/webhook"
	"billionmail-core/internal/service/okwhip/whatsapp"
	"billionmail-core/internal/service/okwhip/whatsappacquire"
	"billionmail-core/internal/service/okwhip/whatsappcloud"
	"billionmail-core/internal/service/okwhip/workspace"
	"billionmail-core/internal/service/outboundpolicy"
	"billionmail-core/internal/service/phpfpm"
	"billionmail-core/internal/service/public"
	rbac2 "billionmail-core/internal/service/rbac"
	"billionmail-core/internal/service/redis_initialization"
	"billionmail-core/internal/service/timers"
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gogf/gf/v2/os/gcmd"
	"github.com/gogf/gf/v2/util/gconv"
)

// prepareConsoleShell keeps the HTML entry point in step with its fingerprinted
// assets. Static index files need this before file dispatch; SPA routes need it
// once the fallback has selected index.html. Asset and API responses retain
// their own cache policy.
func prepareConsoleShell(r *ghttp.Request, fallback bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return
	}
	path := r.URL.Path
	if path == "/api" || strings.HasPrefix(path, "/api/") || (!fallback && path != "/" && path != "/index.html") {
		return
	}
	r.Response.Header().Set("Cache-Control", "no-store")
	// ServeFile uses ServeContent's conditional-request handling. A client with
	// an older cached shell must receive this shell even if a build reused its
	// modification time; no-store on a 304 would not replace the cached body.
	r.Header.Del("If-Modified-Since")
	r.Header.Del("If-None-Match")
}

var (
	Main = gcmd.Command{
		Name:  consts.DEFAULT_SERVER_NAME,
		Usage: consts.DEFAULT_SERVER_NAME,
		Brief: "start http server",
		Func: func(ctx context.Context, parser *gcmd.Parser) (err error) {
			if v := parser.GetOpt("version"); v != nil {
				fmt.Println(fmt.Sprintf("v%s", g.Cfg().MustGet(ctx, "server.version", "0.1").String()))
				return nil
			}

			// Validate opt-in policy before database jobs or background workers.
			if err := whatsappacquire.ValidateConfig(); err != nil {
				return err
			}
			if err := whatsapp.ValidateConfig(); err != nil {
				return err
			}
			if err := sourcingai.ValidateConfig(); err != nil {
				return err
			}
			if err := sourcingsearch.ValidateConfig(); err != nil {
				return err
			}
			if err := sourcing.ValidateConfig(); err != nil {
				return err
			}
			if err := suppression.ValidateConfig(); err != nil {
				return err
			}
			if err := unsubscribe.ValidateConfig(); err != nil {
				return err
			}
			if err := agent.ValidateConfig(); err != nil {
				return err
			}
			if agent.Enabled() {
				if _, err := agenthttp.AddressFromEnv(); err != nil {
					return err
				}
			}
			webhookConfig, err := webhook.LoadConfig(ctx)
			if err != nil {
				return err
			}

			// Init Database
			err = database_initialization.InitDatabase()

			if err != nil {
				g.Log().Error(ctx, "initialize databases failed ", err)
				return err
			}

			webhookCtx := ctx
			if webhook.Enabled() {
				var stopSignals context.CancelFunc
				webhookCtx, stopSignals = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
				defer stopSignals()
			}
			webhookRuntime, err := webhook.Start(webhookCtx, webhookConfig, webhook.NewStore(g.DB()))
			if err != nil {
				return err
			}
			defer func() {
				shutdownCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				defer cancel()
				if webhookRuntime.Stop(shutdownCtx) != nil {
					g.Log().Error(ctx, "BM2: worker shutdown timed out")
				}
			}()

			agentRuntime, err := agenthttp.Start(ctx, g.DB())
			if err != nil {
				return err
			}
			defer func() {
				stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = agentRuntime.Stop(stop)
			}()
			stopSearch, err := startSourcingSearch(ctx)
			if err != nil {
				return err
			}
			defer stopSearch()

			stopAI, err := startSourcingAI(ctx)
			if err != nil {
				return err
			}
			defer stopAI()

			inboxCtx, stopInbox := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
			defer stopInbox()
			go outreach.RunAmandaInbox(inboxCtx, g.DB())

			// Init Redis
			err = redis_initialization.InitRedis()

			if err != nil {
				g.Log().Error(ctx, "initialize redis failed ", err)
				return err
			}

			// get safe path
			safepath, _ := public.DockerEnv("SafePath")

			safepath = workspace.EffectiveSafePath(safepath)

			// Start timers
			err = timers.Start(ctx)

			if err != nil {
				g.Log().Error(ctx, "start timers failed ", err)
				return err
			}

			// Console mode has no Docker socket or running mail-service dependency.
			dk, err := initializeMailInfrastructure(ctx)
			if err != nil {
				return err
			}
			defer dk.Close()
			public.LogTypeMap = consts.GetLogTypeMap()

			// Create a new server instance
			s := g.Server(consts.DEFAULT_SERVER_NAME)

			// Use Redis for session storage
			// s.SetSessionStorage(gsession.NewStorageRedis(g.Redis()))

			// Behind the production tunnel only the connector may state the
			// client address; it must be normalised before any handler reads it.
			trustedProxies, err := middleware.ParseTrustedProxies(os.Getenv(middleware.TrustedProxyEnv))
			if err != nil {
				return err
			}
			s.Use(middleware.TrustedProxy(trustedProxies))
			originPolicy, err := middleware.NewOriginPolicy(trustedProxies)
			if err != nil {
				return err
			}

			// ip whitelist middleware
			s.Use(middleware.UnsubscribePrivacy)
			s.Use(middleware.IPWhitelist)

			// Define excluded URIs
			excludesURIs := map[string]struct{}{
				"/favicon.ico":                   {},
				"/robots.txt":                    {},
				"/unsubscribe.html":              {},
				"/unsubscribe_new.html":          {},
				"/api/unsubscribe/user_group":    {},
				"/api/unsubscribe":               {},
				"/api/unsubscribe_new":           {},
				"/api/okwhip/unsubscribe":        {},
				"/api/batch_mail/api/send":       {},
				"/api/batch_mail/api/batch_send": {},
				"/api/subscribe/confirm":         {},
				"/api/subscribe/submit":          {},
				"/api/languages/get":             {},
				"/already_subscribed.html":       {},
				"/subscribe_confirm.html":        {},
				"/subscribe_form.html":           {},
				"/subscribe_success.html":        {},
				"/unsubscribe_success.html":      {},
				"/subscribe_form_code.html":      {},
			}

			// Bind Server Hooks
			s.BindHookHandlerByMap("/*", map[ghttp.HookName]ghttp.HandlerFunc{
				ghttp.HookBeforeServe: func(r *ghttp.Request) {
					originPolicy.Hook(r)
					if r.IsExited() {
						return
					}
					prepareConsoleShell(r, false)
					// Public unsubscribe pages never cache a recipient-bearing URL or leak its referrer.
					if r.URL.Path == "/unsubscribe.html" || r.URL.Path == "/unsubscribe_new.html" || r.URL.Path == "/unsubscribe_success.html" {
						r.Response.Header().Set("Cache-Control", "no-store")
						r.Response.Header().Set("Referrer-Policy", "no-referrer")
						r.Response.Header().Set("X-Robots-Tag", "noindex, nofollow")
					}
					// One-click acceptance does not require a console safe-path session.
					if middleware.IsPublicUnsubscribeRequest(r.Method, r.URL.Path) {
						return
					}
					if abtracking.PublicRequest(r.Method, r.URL.Path) || mailhealth.PublicRequest(r.Method, r.URL.Path) {
						return
					}
					// Safe path check
					if safepath != "" {
						if r.URL.Path == "/"+safepath {
							// Set session
							err := r.Session.Set("safe_path_pass", true)

							if err != nil {
								g.Log().Error(ctx, "set safe_path_pass failed ", err)
							}

							// r.Response.RedirectTo("/")
							r.SetCtxVar("JustVisitedSafePath", true)
							return
						}

						// check if the request is in the excluded URIs
						if _, ok := excludesURIs[r.URL.Path]; ok {
							return
						}

						if !r.IsFileRequest() && !strings.HasPrefix(r.URL.Path, "/api/") {
							return
						}

						if !r.Session.MustGet("safe_path_pass", false).Bool() {
							if strings.HasPrefix(r.URL.Path, "/api/") {
								// Check if the request is an API token request
								if claims, err := rbac2.JWT().ParseTokenByRequest(r); err == nil && claims != nil && claims.ApiToken {
									return
								}
								resp := public.CodeMap[404]
								resp.Msg = "access denied"
								r.Response.WriteJson(resp)
							} else {
								g.Log().Debug(ctx, "Safe path not passed ", r.URL.Path)
								r.Response.WriteHeader(404)
							}
							r.ExitAll()
							return
						}
					}
				},
				ghttp.HookAfterServe: middleware.RedactUnsubscribeRequest,
				// ghttp.HookBeforeOutput: func(r *ghttp.Request) {},
				// ghttp.HookAfterOutput: func(r *ghttp.Request) {},
			})

			// Register Common Handlers
			s.Group("/", func(group *ghttp.RouterGroup) {
				// Add CORS middleware
				group.Middleware(ghttp.MiddlewareCORS)

				// Add docker client middleware
				group.Middleware(func(r *ghttp.Request) {
					r.SetCtxVar(consts.DEFAULT_DOCKER_CLIENT_CTX_KEY, dk)
					r.Middleware.Next()
				})

				group.Bind(
					campaign.NewV1(),
				)
			})

			apiControllers := routes.Controllers()
			var apiCatalog authz.Catalog
			if authz.Enabled() {
				apiCatalog, err = authz.FromControllers(apiControllers...)
				if err != nil {
					return err
				}
			}
			// Register Apis
			s.Group("/api", func(group *ghttp.RouterGroup) {
				// Add CORS middleware
				group.Middleware(ghttp.MiddlewareCORS)

				// Add docker client middleware
				group.Middleware(func(r *ghttp.Request) {
					r.SetCtxVar(consts.DEFAULT_DOCKER_CLIENT_CTX_KEY, dk)
					r.Middleware.Next()
				})

				// Add JWT middleware
				group.Middleware(rbac2.JWT().JWTAuthMiddleware)
				group.Middleware(func(r *ghttp.Request) {
					if brokerhttp.Enabled() && strings.HasPrefix(r.URL.Path, "/api/askai/") {
						principal := authz.Principal{Channel: "ui", AccountID: r.GetCtxVar("accountId").Int64()}
						if authz.Authorize(r.Context(), g.DB(), principal, authz.LocalAIManage) != nil {
							r.Response.WriteStatusExit(http.StatusForbidden)
							return
						}
					}
					r.Middleware.Next()
				})

				// Add RBAC middleware
				group.Middleware(middlewares.NewRBACMiddleware(apiCatalog).PermissionCheck)

				// group.Middleware(ghttp.MiddlewareHandlerResponse)

				// Add response middleware
				group.Middleware(middlewares.HandleApiResponse)

				group.Bind(apiControllers...)
			})

			// Add PHP-FPM middleware
			s.BindMiddleware("/roundcube/*any", func(r *ghttp.Request) {
				if !outboundpolicy.Enabled() {
					r.Response.WriteStatus(http.StatusServiceUnavailable, "当前禁发控制台尚未启用邮箱收发服务")
					return
				}
				if r.Method == "POST" && strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
					// Get and store the request body
					r.GetBody()
					r.Middleware.Next()
					return
				}
				r.Middleware.Next()
			})

			// Binding PHP-FPM handler
			s.BindHandler("/roundcube/*any", phpfpm.PHPFpmHandlerFactory(phpfpm.PHPFpmHandlerConfig{
				Network: "unix",
				Addr:    consts.PHP_FPM_SOCK_PATH,
				Root:    consts.ROUNDCUBE_ROOT_PATH_IN_CONTAINER,
				Static:  consts.ROUNDCUBE_ROOT_PATH,
			}))

			// Shared console / N2O admin session (exact routes, self-verified).
			workspace.Register(s)

			// WhatsApp Cloud API webhook (exact routes, HMAC-verified; 404 until configured).
			whatsappcloud.Register(s)

			// Proxy 60880 port for ACME challenge
			ACMEChallengeProxy := httputil.NewSingleHostReverseProxy(&url.URL{
				Scheme: "http",
				Host:   "127.0.0.1:60880",
			})
			ACMEChallengeProxy.Transport = &http.Transport{
				MaxIdleConns:        5,
				MaxIdleConnsPerHost: 1,
				IdleConnTimeout:     5 * time.Second,
			}
			s.BindHandler("/.well-known/acme-challenge/*any", func(r *ghttp.Request) {
				ACMEChallengeProxy.ServeHTTP(r.Response.BufferWriter, r.Request)
			})

			// Proxy Rspamd GUI
			var rspamdProxy *httputil.ReverseProxy
			rspamdProxyMutex := sync.Mutex{}
			s.BindHandler("/rspamd/*any", func(r *ghttp.Request) {
				if !outboundpolicy.Enabled() {
					r.Response.WriteStatus(http.StatusServiceUnavailable, "当前禁发控制台尚未启用邮件过滤服务")
					return
				}
				if _, err := rbac2.JWT().ParseAccessToken(r.Session.MustGet("SignedToken", "").String()); err != nil {
					r.Response.WriteHeader(403)
					r.Response.Write([]byte("Access denied"))
					return
				}

				// Ensure the Rspamd proxy created only once
				if rspamdProxy == nil {
					func() {
						rspamdProxyMutex.Lock()
						defer rspamdProxyMutex.Unlock()

						if rspamdProxy == nil {
							host := "127.0.0.1:21334"

							if public.IsRunningInContainer() {
								host = "rspamd:11334"
							}

							rspamdProxy = httputil.NewSingleHostReverseProxy(&url.URL{
								Scheme: "http",
								Host:   host,
							})

							rspamdProxy.Transport = &http.Transport{
								MaxIdleConns:        10,
								MaxIdleConnsPerHost: 2,
								IdleConnTimeout:     15 * time.Second,
							}
						}
					}()
				}

				var password string
				err = public.OptionsMgrInstance.GetOption(ctx, "rspamd_worker_controller_password", &password)

				if err == nil {
					r.Header.Set("Password", password)
				}

				r.URL.Path = strings.Replace(r.URL.Path, "/rspamd", "", 1)

				if r.URL.Path == "" {
					r.URL.Path = "/"
				}

				rspamdProxy.ServeHTTP(r.Response.BufferWriter, r.Request)
			})

			// Email Campaign Tracker
			abtracking.Register(s)
			mailhealth.Register(s)
			s.BindHandler("/pmta/*any", func(r *ghttp.Request) {
				maillog_stat.CampaignEventHandler(r, r.Get("any").String())
			})

			// Add static file handler
			s.BindHandler("/*any", func(r *ghttp.Request) {
				if strings.HasPrefix(r.URL.Path, "/api/") {
					r.Response.WriteHeader(404)
					return
				}

				if r.GetCtxVar("JustVisitedSafePath", false).Bool() {
					r.Response.RedirectTo("/")
					return
				}

				if safepath != "" && !r.Session.MustGet("safe_path_pass", false).Bool() {
					r.Response.WriteHeader(404)
					return
				}

				prepareConsoleShell(r, true)
				r.Response.ServeFile("public/dist/index.html")
			})

			// Generate self-signed certificate if not exists
			public.SelfSignedCert().Generate()

			// Enable HTTPS
			defaultCrtPair, _ := tls.LoadX509KeyPair(public.AbsPath(consts.SSL_PATH, "cert.pem"), public.AbsPath(consts.SSL_PATH, "key.pem"))
			crtMap := make(map[string]*tls.Certificate)
			crtMapMutex := sync.RWMutex{}
			s.EnableHTTPS(public.AbsPath(consts.SSL_PATH, "cert.pem"), public.AbsPath(consts.SSL_PATH, "key.pem"), &tls.Config{
				GetCertificate: func(info *tls.ClientHelloInfo) (*tls.Certificate, error) {
					domain := info.ServerName

					crtMapMutex.RLock()
					if crtPair, ok := crtMap[domain]; ok {
						crtMapMutex.RUnlock()
						return crtPair, nil
					}
					crtMapMutex.RUnlock()

					if exists, _ := g.DB().Model("domain").Where("a_record", public.FormatMX(domain)).Exist(); !exists {
						return &defaultCrtPair, nil
					}

					g.Log().Debug(ctx, "Get TLS certificate for domain", domain)

					crtMapMutex.Lock()
					defer crtMapMutex.Unlock()

					if crt, ok := crtMap[domain]; ok {
						return crt, nil
					}

					crtPath := public.AbsPath(consts.SSL_PATH, public.FormatMX(domain), "fullchain.pem")
					keyPath := public.AbsPath(consts.SSL_PATH, public.FormatMX(domain), "privkey.pem")

					if !public.FileExists(crtPath) || !public.FileExists(keyPath) {
						return &defaultCrtPair, nil
					}

					crtPair, err := tls.LoadX509KeyPair(crtPath, keyPath)

					if err != nil {
						g.Log().Warning(ctx, "Failed to load TLS certificate for domain", domain, err)
						return &defaultCrtPair, nil
					}

					crtMap[domain] = &crtPair

					return &crtPair, nil
				},
			})

			// attempt add http port
			if httpPort, err := public.DockerEnv("HTTP_PORT"); err == nil && httpPort != "" {
				s.SetPort(gconv.Int(httpPort))
			}

			// Set HTTPS ports
			s.SetHTTPSPort(g.Cfg().MustGet(ctx, "server.httpsPort", 443).Int())
			if httpsPort, err := public.DockerEnv("HTTPS_PORT"); err == nil && httpsPort != "" {
				s.SetHTTPSPort(gconv.Int(httpsPort))
			}

			var apiDocEnabled bool
			err = public.OptionsMgrInstance.GetOption(ctx, "API_DOC_ENABLED", &apiDocEnabled)
			if err != nil {
				apiDocEnabled = false
			}

			if apiDocEnabled {
				s.SetOpenApiPath("/api.json")
				s.SetSwaggerPath("/swagger")
			}

			s.SetSwaggerUITemplate(`<!doctype html>
<html lang="en">
 <head>
   <meta charset="UTF-8" />
   <title>openAPI UI</title>
 </head>
 <body>
   <div id="openapi-ui-container" spec-url="{SwaggerUIDocUrl}" theme="light"></div>
   <script src="https://cdn.jsdelivr.net/npm/openapi-ui-dist@latest/lib/openapi-ui.umd.js"></script>
 </body>
</html>`)

			// The scheduler shares the inbox shutdown context, but operates
			// independently and only when the sourcing schema is initialized.
			if sourcing.Enabled() {
				go outreach.RunAmandaSchedules(inboxCtx, g.DB())
			}
			s.Run()

			return nil
		},
	}
)
