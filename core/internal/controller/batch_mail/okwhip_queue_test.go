package batch_mail

import (
	"errors"
	"testing"

	"github.com/gogf/gf/v2/errors/gerror"
)

type syntheticSQLState string

func (s syntheticSQLState) Error() string    { return "synthetic database error" }
func (s syntheticSQLState) SQLState() string { return string(s) }

func TestOnlyUniqueContactCreationCanBeReRead(t *testing.T) {
	if !concurrentContactCreation(gerror.Wrap(syntheticSQLState("23505"), "wrapped")) {
		t.Fatal("unique conflict was not recognized")
	}
	for _, err := range []error{nil, errors.New("unsubscribed"), syntheticSQLState("23503")} {
		if concurrentContactCreation(err) {
			t.Fatalf("unexpected retry for %v", err)
		}
	}
}
