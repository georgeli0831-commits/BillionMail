package okwhip_unsubscribe

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	v1 "billionmail-core/api/okwhip_unsubscribe/v1"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"billionmail-core/internal/service/okwhip/unsubscribe_contacts"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

const publicPath = "/api/okwhip/unsubscribe"

var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

type ControllerV1 struct{}

func NewV1() *ControllerV1 { return &ControllerV1{} }
func contactMutation(ctx context.Context, tx gdb.TX, ref unsubscribe.Reference) error {
	var groups []int64
	if ref.GroupID > 0 {
		groups = []int64{ref.GroupID}
	}
	return unsubscribe_contacts.ApplyGroups(ctx, tx, ref.Recipient, groups, ref.APITemplateID, ref.TaskID)
}
func (c *ControllerV1) Confirm(ctx context.Context, req *v1.ConfirmReq) (*v1.PublicRes, error) {
	r := g.RequestFromCtx(ctx)
	if r.URL.Query().Get("legacy_mode") == "1" {
		headers(r)
		if unsubscribe.Enabled() {
			r.Response.Header().Set("X-Unsubscribe-Scope", "all-marketing")
		}
		r.Response.Write("Unsubscribe confirmation")
		return &v1.PublicRes{}, nil
	}
	token := r.URL.Query().Get("token")
	legacy := r.URL.Query().Get("jwt")
	if legacy != "" {
		c.legacyConfirm(ctx, r, legacy)
		return &v1.PublicRes{}, nil
	}
	if !tokenPattern.MatchString(token) {
		if c.tokenLegacy(ctx, r, token, false) {
			return &v1.PublicRes{}, nil
		}
		manual(r, http.StatusOK, "Enter the email address you want to unsubscribe.")
		return &v1.PublicRes{}, nil
	}
	_, err := unsubscribe.New(g.DB()).Lookup(ctx, token)
	if err == nil {
		renderPage(r, http.StatusOK, pageData{Title: "Confirm unsubscribe", Message: "Confirm that you want to stop all marketing emails from this sender.", Token: token, Confirm: true})
	} else {
		displayError(ctx, r, err)
	}
	return &v1.PublicRes{}, nil
}
func (c *ControllerV1) Submit(ctx context.Context, req *v1.SubmitReq) (*v1.PublicRes, error) {
	r := g.RequestFromCtx(ctx)
	if err := parseForm(r); err != nil {
		manual(r, http.StatusBadRequest, "Use the unsubscribe form to submit an exact email address.")
		return &v1.PublicRes{}, nil
	}
	legacy := r.PostForm.Get("jwt")
	token := r.URL.Query().Get("token")
	if token == "" {
		token = r.PostForm.Get("token")
	}
	if legacy != "" {
		c.legacySubmit(ctx, r, legacy)
		return &v1.PublicRes{}, nil
	}
	var err error
	if token != "" {
		if !tokenPattern.MatchString(token) {
			if c.tokenLegacy(ctx, r, token, true) {
				return &v1.PublicRes{}, nil
			}
			manual(r, http.StatusBadRequest, "This link cannot be used. Enter your email address below.")
			return &v1.PublicRes{}, nil
		}
		if r.PostForm.Get("List-Unsubscribe") != "One-Click" && r.PostForm.Get("confirm") != "yes" {
			manual(r, http.StatusBadRequest, "Please confirm your unsubscribe request.")
			return &v1.PublicRes{}, nil
		}
		_, err = unsubscribe.New(g.DB()).Consume(ctx, token, contactMutation)
	} else {
		if r.PostForm.Get("manual") != "yes" {
			manual(r, http.StatusBadRequest, "Use the email form below to unsubscribe.")
			return &v1.PublicRes{}, nil
		}
		_, err = unsubscribe.New(g.DB()).Manual(ctx, r.PostForm.Get("email"), r.RemoteAddr, contactMutation)
	}
	if err != nil {
		displayError(ctx, r, err)
	} else {
		success(r)
	}
	return &v1.PublicRes{}, nil
}
func parseForm(r *ghttp.Request) error {
	if r.ContentLength > 2048 {
		return errors.New("form too large")
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return err
	}
	if mediaType != "application/x-www-form-urlencoded" && mediaType != "multipart/form-data" {
		return errors.New("unsupported form")
	}
	r.Body = http.MaxBytesReader(r.Response.Writer, r.Body, 2048)
	if mediaType == "multipart/form-data" {
		err = r.Request.ParseMultipartForm(2048)
	} else {
		err = r.Request.ParseForm()
	}
	if err != nil {
		return err
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
		if len(r.MultipartForm.File) > 0 {
			return errors.New("files are not accepted")
		}
	}
	// Force reading through the limit even when a parser stops at a multipart boundary.
	_, err = io.Copy(io.Discard, r.Body)
	return err
}
func manual(r *ghttp.Request, status int, message string) {
	renderPage(r, status, pageData{Title: "Unsubscribe", Message: message})
}
func displayError(ctx context.Context, r *ghttp.Request, err error) {
	switch {
	case errors.Is(err, unsubscribe.ErrUnknownToken), errors.Is(err, unsubscribe.ErrExpiredToken):
		manual(r, http.StatusOK, "This link is unavailable or has expired. Enter your email address below.")
	default:
		var rate *unsubscribe.RateLimitError
		var invalid *unsubscribe.ValidationError
		if errors.As(err, &rate) {
			r.Response.Header().Set("Retry-After", "60")
			manual(r, http.StatusTooManyRequests, "Please wait before trying again, or reply to the original email for help.")
			return
		}
		if errors.As(err, &invalid) {
			manual(r, http.StatusBadRequest, "Enter one exact email address to unsubscribe.")
			return
		}
		// Never include addresses, tokens or underlying SQL errors in public logs.
		g.Log().Warningf(ctx, "unsubscribe unavailable time=%s reason=storage", time.Now().UTC().Format(time.RFC3339))
		r.Response.Header().Set("Retry-After", "60")
		manual(r, http.StatusServiceUnavailable, "We could not record your request. Please retry later, use the original email link, or reply to that email for help.")
	}
}

// Only a definitely absent token relation permits legacy compatibility fallback.
func (c *ControllerV1) tokenLegacy(ctx context.Context, r *ghttp.Request, raw string, post bool) bool {
	if len(raw) > 4096 || strings.Count(raw, ".") != 2 {
		return false
	}
	exists, err := unsubscribe.New(g.DB()).HasTokenStorage(ctx)
	if err != nil {
		displayError(ctx, r, err)
		return true
	}
	if exists {
		return false
	}
	if post {
		c.legacySubmit(ctx, r, raw)
	} else {
		c.legacyConfirm(ctx, r, raw)
	}
	return true
}
