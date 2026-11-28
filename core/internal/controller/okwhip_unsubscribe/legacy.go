package okwhip_unsubscribe

import (
	"context"
	"errors"
	"net/http"
	"time"

	"billionmail-core/internal/service/batch_mail"
	"billionmail-core/internal/service/okwhip/suppression"
	"billionmail-core/internal/service/okwhip/unsubscribe"
	"billionmail-core/internal/service/okwhip/unsubscribe_contacts"
	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

func verifiedLegacy(ctx context.Context, raw string) (unsubscribe.Reference, error) {
	claims, err := batch_mail.VerifyExistingUnsubscribeJWT(ctx, raw)
	if err != nil {
		return unsubscribe.Reference{}, err
	}
	if claims == nil || claims.Email == "" || claims.GroupId <= 0 {
		return unsubscribe.Reference{}, errors.New("invalid legacy token")
	}
	// Preserve the original direct-unsubscribe group validation.
	count, err := g.DB().GetCount(ctx, "SELECT COUNT(*) FROM bm_contact_groups WHERE id=?", claims.GroupId)
	if err != nil {
		return unsubscribe.Reference{}, &unsubscribe.UnavailableError{Err: err}
	}
	if count != 1 {
		return unsubscribe.Reference{}, errors.New("invalid legacy group")
	}
	return unsubscribe.Reference{Recipient: claims.Email, GroupID: int64(claims.GroupId), APITemplateID: int64(claims.TemplateId), TaskID: int64(claims.TaskId), Provenance: "legacy"}, nil
}
func (c *ControllerV1) legacyConfirm(ctx context.Context, r *ghttp.Request, raw string) {
	if _, err := verifiedLegacy(ctx, raw); err != nil {
		if unsubscribe.IsUnavailable(err) {
			displayError(ctx, r, err)
			return
		}
		manual(r, http.StatusOK, "This link cannot be used. Enter your email address below.")
		return
	}
	exists, err := unsubscribe.New(g.DB()).HasTokenStorage(ctx)
	if err != nil {
		displayError(ctx, r, err)
		return
	}
	message, button := "Confirm that you want to stop all marketing emails from this sender.", "Stop all marketing emails"
	if !exists {
		message, button = "Confirm that you want to unsubscribe from this mailing list.", "Confirm unsubscribe"
	}
	renderPage(r, http.StatusOK, pageData{Title: "Confirm unsubscribe", Message: message, Button: button, JWT: raw, Confirm: true})
}
func (c *ControllerV1) legacySubmit(ctx context.Context, r *ghttp.Request, raw string) {
	if r.PostForm.Get("confirm") != "yes" && r.PostForm.Get("List-Unsubscribe") != "One-Click" {
		manual(r, http.StatusBadRequest, "Please confirm your unsubscribe request.")
		return
	}
	ref, err := verifiedLegacy(ctx, raw)
	if err != nil {
		if unsubscribe.IsUnavailable(err) {
			displayError(ctx, r, err)
			return
		}
		manual(r, http.StatusOK, "This link cannot be used. Enter your email address below.")
		return
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	hasStorage, storageErr := unsubscribe.New(g.DB()).HasTokenStorage(ctx)
	if storageErr != nil {
		displayError(ctx, r, storageErr)
		return
	}
	err = g.DB().Transaction(ctx, func(ctx context.Context, tx gdb.TX) error {
		if !hasStorage {
			if err := suppression.AcquirePublicOptOutTx(ctx, tx); err != nil {
				return err
			}
			return unsubscribe_contacts.Apply(ctx, tx, ref.Recipient, ref.GroupID, "legacy")
		}
		_, err := unsubscribe.ApplyLegacyTx(ctx, tx, ref, contactMutation)
		return err
	})

	if err != nil {
		displayError(ctx, r, err)
		return
	}
	if !hasStorage {
		headers(r)
		r.Response.Header().Set("Content-Type", "text/plain; charset=utf-8")
		r.Response.Write("You have been unsubscribed from this mailing list.")
		return
	}
	success(r)
}
