package outreachsmtp

import (
	"context"
	"crypto/x509"
	"net"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// The cursor belongs to one owner and one mailbox. UIDs may be reused after
// UIDVALIDITY changes, so the old high-water mark must not survive a reset.
type AmandaCursor struct {
	UIDValidity, LastUID uint32
}

type AmandaScan struct {
	Cursor             AmandaCursor
	Replies            []AmandaInbound
	Reports            []AmandaDeliveryReport
	Scanned, Unmatched int
	More               bool
}

// AmandaReceiptLookup returns only the exact recipient of an accepted Amanda
// delivery for this actor. Empty means no match. A DB error aborts the scan.
type AmandaReceiptLookup func(reference string) (string, error)

const MaxAmandaScan = 4 * maxMessages

func ReadAmandaReplies(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), credential string, cursor AmandaCursor, lookup AmandaReceiptLookup) (AmandaScan, error) {
	return readAmandaReplies(ctx, dial, credential, cursor, lookup, nil)
}

// ReadAmandaReports is a separate, read-only pass for auditing historical
// AliMail notices. It cannot fetch customer bodies or produce customer replies.
// The caller owns a separate cursor and never advances the inbox cursor.
func ReadAmandaReports(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), credential string, cursor AmandaCursor, lookup AmandaReceiptLookup) (AmandaScan, error) {
	if !AmandaEnabled() || lookup == nil {
		return AmandaScan{}, ErrDisabled
	}
	return readMailbox(ctx, dial, AmandaEmail, credential, nil, func(c *imapclient.Client, box *imap.SelectData) (AmandaScan, error) {
		return scanAmandaPages(c, box, cursor, lookup, true)
	})
}

func readAmandaReplies(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), credential string, cursor AmandaCursor, lookup AmandaReceiptLookup, roots *x509.CertPool) (AmandaScan, error) {
	if !AmandaEnabled() || lookup == nil {
		return AmandaScan{}, ErrDisabled
	}
	return readMailbox(ctx, dial, AmandaEmail, credential, roots, func(c *imapclient.Client, box *imap.SelectData) (AmandaScan, error) {
		return scanAmandaSince(c, box, cursor, lookup)
	})
}

func scanAmandaSince(c *imapclient.Client, box *imap.SelectData, cursor AmandaCursor, lookup AmandaReceiptLookup) (AmandaScan, error) {
	return scanAmandaPages(c, box, cursor, lookup, false)
}

func scanAmandaPages(c *imapclient.Client, box *imap.SelectData, cursor AmandaCursor, lookup AmandaReceiptLookup, reportsOnly bool) (AmandaScan, error) {
	if box.UIDValidity == 0 {
		return AmandaScan{}, ErrTransport
	}
	if cursor.UIDValidity != box.UIDValidity {
		cursor = AmandaCursor{UIDValidity: box.UIDValidity}
	}
	out := AmandaScan{Cursor: cursor}
	if box.NumMessages == 0 || cursor.LastUID == ^uint32(0) || (box.UIDNext != 0 && cursor.LastUID+1 >= uint32(box.UIDNext)) {
		return out, nil
	}
	var rangeSet imap.UIDSet
	rangeSet.AddRange(imap.UID(cursor.LastUID+1), 0)
	search, err := c.UIDSearch(&imap.SearchCriteria{UID: []imap.UIDSet{rangeSet}}, nil).Wait()
	if err != nil || search == nil {
		return AmandaScan{}, ErrTransport
	}
	found, ok := search.All.(imap.UIDSet)
	if !ok || found.Dynamic() {
		return AmandaScan{}, ErrTransport
	}
	// UID n:* can include the mailbox's last message when n is above it.
	// Iterate the sorted ranges directly so even large backlogs stay bounded.
	var pending []imap.UID
	for _, span := range found {
		for n := max(uint64(span.Start), uint64(cursor.LastUID)+1); n <= uint64(span.Stop); n++ {
			if len(pending) == MaxAmandaScan {
				out.More = true
				break
			}
			pending = append(pending, imap.UID(n))
		}
		if out.More {
			break
		}
	}
	for len(pending) > 0 {
		page := pending[:min(len(pending), maxMessages)]
		batch, err := scanAmanda(c, page, lookup, reportsOnly)
		if err != nil {
			return AmandaScan{}, err
		}
		out.Replies = append(out.Replies, batch.Replies...)
		out.Reports = append(out.Reports, batch.Reports...)
		out.Scanned += batch.Scanned
		out.Cursor.LastUID = uint32(page[len(page)-1])
		pending = pending[len(page):]
	}
	// Only this count leaves the scanner for unmatched or unsupported mail.
	out.Unmatched = out.Scanned - len(out.Replies) - len(out.Reports)
	return out, nil
}
