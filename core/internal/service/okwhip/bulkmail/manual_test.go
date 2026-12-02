package bulkmail

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseManualRecipients(t *testing.T) {
	got, err := parseManualRecipients(" Lead+News@Example.invalid, lead+news@example.invalid；B@EXAMPLE.invalid;\r\nSales@例子.测试、Mail@example.invalid")
	if err != nil {
		t.Fatal(err)
	}
	want := []previewCandidate{
		{companyIDs: []int64{}, email: "lead+news@example.invalid", deliveryAddress: "Lead+News@example.invalid"},
		{companyIDs: []int64{}, email: "b@example.invalid", deliveryAddress: "B@example.invalid"},
		{companyIDs: []int64{}, email: "sales@xn--fsqu00a.xn--0zwm56d", deliveryAddress: "Sales@xn--fsqu00a.xn--0zwm56d"},
		{companyIDs: []int64{}, email: "mail@example.invalid", deliveryAddress: "Mail@example.invalid"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed addresses = %#v, want %#v", got, want)
	}
	for _, invalid := range []string{"；\n ，", "Sales <sales@example.invalid>", "sales@example.invalid info@example.invalid"} {
		if _, err := parseManualRecipients(invalid); !errors.Is(err, ErrManualAddresses) {
			t.Fatalf("invalid input %q got %v", invalid, err)
		}
	}
	for _, overLimit := range []string{strings.Repeat("sales@example.invalid;", 51), strings.Repeat(" ", maxManualAddressBytes+1)} {
		if _, err := parseManualRecipients(overLimit); !errors.Is(err, ErrManualAddressLimit) {
			t.Fatalf("oversized input got %v", err)
		}
	}
}
