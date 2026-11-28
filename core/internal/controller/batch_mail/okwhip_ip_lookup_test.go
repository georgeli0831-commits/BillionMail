package batch_mail

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/public"
	"github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/container/gvar"
	"github.com/gogf/gf/v2/database/gdb"
)

type ipLookupState struct {
	name  string
	calls int
}

// The real Count API runs through a driver that cannot reach a database.
type ipLookupDriver struct {
	*pgsql.Driver
	t     *testing.T
	state *ipLookupState
}

func (d *ipLookupDriver) New(core *gdb.Core, _ *gdb.ConfigNode) (gdb.DB, error) {
	return &ipLookupDriver{Driver: &pgsql.Driver{Core: core}, t: d.t, state: d.state}, nil
}

func (*ipLookupDriver) TableFields(context.Context, string, ...string) (map[string]*gdb.TableField, error) {
	return map[string]*gdb.TableField{}, nil
}

func (*ipLookupDriver) Tables(context.Context, ...string) ([]string, error) {
	return []string{"api_ip_whitelist"}, nil
}

func (*ipLookupDriver) Open(*gdb.ConfigNode) (*sql.DB, error) {
	return sql.Open("bm4_ip_no_io", "")
}

type ipLookupNoIODriver struct{}
type ipLookupNoIOConn struct{}

func (ipLookupNoIODriver) Open(string) (driver.Conn, error) { return ipLookupNoIOConn{}, nil }
func (ipLookupNoIOConn) Prepare(string) (driver.Stmt, error) {
	return nil, fmt.Errorf("unexpected SQL execution outside the IP fixture driver")
}
func (ipLookupNoIOConn) Close() error { return nil }
func (ipLookupNoIOConn) Begin() (driver.Tx, error) {
	return nil, fmt.Errorf("unexpected transaction in the IP lookup fixture")
}

func (d *ipLookupDriver) DoSelect(_ context.Context, _ gdb.Link, query string, args ...interface{}) (gdb.Result, error) {
	d.state.calls++
	call := d.state.calls
	if !strings.Contains(query, `"api_ip_whitelist"`) || !strings.Contains(query, "COUNT(1)") ||
		len(args) != call || gvar.New(args[0]).Int() != 7 || (call == 2 && args[1] != "203.0.113.25") || call > 2 {
		d.t.Fatalf("unexpected whitelist query: %s %v", query, args)
	}
	if (d.state.name == "first-error" && call == 1) || (d.state.name == "second-error" && call == 2) {
		return nil, fmt.Errorf("synthetic whitelist lookup %d failed", call)
	}
	count := 1
	if d.state.name == "empty" || (d.state.name == "mismatch" && call == 2) {
		count = 0
	}
	return gdb.Result{gdb.Record{"COUNT(1)": gvar.New(count)}}, nil
}

func TestBM4IPLookupContract(t *testing.T) {
	for _, flag := range []string{"", "true"} {
		for _, name := range []string{"empty", "match", "mismatch", "first-error", "second-error"} {
			t.Run(fmt.Sprintf("rbac=%q/%s", flag, name), func(t *testing.T) {
				t.Setenv("BM4_IP_UNIT_CASE", name)
				t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", flag)
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBM4IPLookupFixture$", "-test.v", "-test.timeout=10s")
				if output, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("IP lookup subprocess: %v\n%s", err, output)
				}
			})
		}
	}
}

func TestBM4IPLookupFixture(t *testing.T) {
	name := os.Getenv("BM4_IP_UNIT_CASE")
	if name == "" {
		t.Skip("subprocess-only default ORM fixture")
	}
	state := &ipLookupState{name: name}
	sql.Register("bm4_ip_no_io", ipLookupNoIODriver{})
	if err := gdb.Register("bm4_ip_unit", &ipLookupDriver{t: t, state: state}); err != nil {
		t.Fatal(err)
	}
	if err := gdb.SetConfig(gdb.Config{"default": {{Type: "bm4_ip_unit", Name: "bm4_ip_unit"}}}); err != nil {
		t.Fatal(err)
	}
	public.SetCache("language", "en", 0)
	public.SetCache(public.ROOT_PATH+"/languages/en/server.json", map[string]string{}, 0)
	err := CheckClientIP(context.Background(), 7, "203.0.113.25")
	wantCalls := 2
	switch name {
	case "empty", "match":
		if err != nil {
			t.Fatalf("permitted IP rejected: %v", err)
		}
	case "mismatch":
		if err == nil || !strings.Contains(err.Error(), "IP not allowed") {
			t.Fatalf("IP mismatch did not remain a distinct refusal: %v", err)
		}
	default:
		if err == nil || !strings.Contains(err.Error(), "synthetic whitelist lookup") {
			t.Fatalf("database failure did not refuse the IP lookup: %v", err)
		}
	}
	if name == "empty" || name == "first-error" {
		wantCalls = 1
	}
	if state.calls != wantCalls {
		t.Fatalf("lookup calls=%d, want %d", state.calls, wantCalls)
	}
}
