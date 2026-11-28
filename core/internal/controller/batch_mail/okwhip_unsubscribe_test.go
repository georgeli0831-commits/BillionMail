package batch_mail

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/contact"
	"github.com/gogf/gf/contrib/drivers/pgsql/v2"
	"github.com/gogf/gf/v2/container/gvar"
	"github.com/gogf/gf/v2/database/gdb"
)

// Exercise the real contact helpers through GoFrame's documented driver seam,
// without a database service. Unexpected queries/writes fail the test.
type unsubscribeUnitDriver struct {
	*pgsql.Driver
	t      *testing.T
	active int
}

func (d *unsubscribeUnitDriver) New(core *gdb.Core, _ *gdb.ConfigNode) (gdb.DB, error) {
	return &unsubscribeUnitDriver{Driver: &pgsql.Driver{Core: core}, t: d.t, active: d.active}, nil
}

func (d *unsubscribeUnitDriver) TableFields(context.Context, string, ...string) (map[string]*gdb.TableField, error) {
	return map[string]*gdb.TableField{}, nil
}

func (d *unsubscribeUnitDriver) Tables(context.Context, ...string) ([]string, error) {
	return []string{"bm_contacts", "bm_contact_groups"}, nil
}

func (d *unsubscribeUnitDriver) Open(*gdb.ConfigNode) (*sql.DB, error) {
	return sql.Open("bm01_no_io", "")
}

// GoFrame obtains a sql.DB link before invoking DoSelect. The link is inert:
// actual SQL execution fails instead of opening a socket or touching a file.
type unsubscribeNoIODriver struct{}
type unsubscribeNoIOConn struct{}

func (unsubscribeNoIODriver) Open(string) (driver.Conn, error) { return unsubscribeNoIOConn{}, nil }
func (unsubscribeNoIOConn) Prepare(string) (driver.Stmt, error) {
	return nil, fmt.Errorf("unexpected SQL execution outside the fixture driver")
}
func (unsubscribeNoIOConn) Close() error { return nil }
func (unsubscribeNoIOConn) Begin() (driver.Tx, error) {
	return nil, fmt.Errorf("unexpected transaction in a read-only unit fixture")
}

func (d *unsubscribeUnitDriver) DoSelect(_ context.Context, _ gdb.Link, query string, args ...interface{}) (gdb.Result, error) {
	row := func(values map[string]interface{}) gdb.Result {
		r := gdb.Record{}
		for key, value := range values {
			r[key] = gvar.New(value)
		}
		return gdb.Result{r}
	}
	switch {
	case strings.Contains(query, `"bm_contact_groups"`):
		if len(args) != 1 || args[0] != "api_group_23" {
			d.t.Fatalf("unexpected group query: %s %v", query, args)
		}
		return row(map[string]interface{}{"id": 7, "name": "api_group_23"}), nil
	case strings.Contains(query, "COUNT(1)"):
		if len(args) != 3 || args[0] != "blocked@example.invalid" || gvar.New(args[1]).Int() != 7 || gvar.New(args[2]).Int() != 0 {
			d.t.Fatalf("unsubscribe scope changed: %s %v", query, args)
		}
		return row(map[string]interface{}{"COUNT(1)": 1}), nil
	case strings.Contains(query, `"bm_contacts"`):
		if len(args) != 2 || args[0] != "blocked@example.invalid" || gvar.New(args[1]).Int() != 7 {
			d.t.Fatalf("contact scope changed: %s %v", query, args)
		}
		return row(map[string]interface{}{"id": 9, "email": "blocked@example.invalid", "group_id": 7, "active": d.active}), nil
	default:
		d.t.Fatalf("unexpected query: %s %v", query, args)
		return nil, fmt.Errorf("unexpected query")
	}
}

func (d *unsubscribeUnitDriver) DoInsert(context.Context, gdb.Link, string, gdb.List, gdb.DoInsertOption) (sql.Result, error) {
	d.t.Fatal("contact helper must not write an existing unsubscribed contact")
	return nil, fmt.Errorf("unexpected insert")
}

// GoFrame caches its default database for the process lifetime. Subprocesses
// keep these service-free unit fixtures separate from each other and the live
// PostgreSQL HTTP test, without changing application globals or adding hooks.
func runUnsubscribeUnitCase(t *testing.T, path string, active int, flag string) {
	t.Helper()
	t.Setenv("BM01_UNIT_PATH", path)
	t.Setenv("BM01_UNIT_ACTIVE", strconv.Itoa(active))
	t.Setenv("BILLIONMAIL_OKWHIP_BM1_ENABLED", flag)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestUnsubscribeUnitFixture$", "-test.v", "-test.timeout=10s")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("unit fixture: %v\n%s", err, output)
	}
}

func TestUnsubscribeBothContactPaths(t *testing.T) {
	for _, flag := range []string{"", "true"} {
		for _, path := range []string{"specified", "automatic"} {
			t.Run(fmt.Sprintf("flag=%q/%s", flag, path), func(t *testing.T) { runUnsubscribeUnitCase(t, path, 0, flag) })
		}
	}
}

func TestSpecifiedGroupPreservesOtherActiveValues(t *testing.T) {
	for _, active := range []int{1, -1, 2} {
		t.Run(fmt.Sprint(active), func(t *testing.T) { runUnsubscribeUnitCase(t, "specified", active, "") })
	}
}

func TestUnsubscribeUnitFixture(t *testing.T) {
	path := os.Getenv("BM01_UNIT_PATH")
	if path == "" {
		t.Skip("subprocess-only ORM unit fixture")
	}
	active, err := strconv.Atoi(os.Getenv("BM01_UNIT_ACTIVE"))
	if err != nil {
		t.Fatal(err)
	}
	sql.Register("bm01_no_io", unsubscribeNoIODriver{})
	if err := gdb.Register("bm01_unit", &unsubscribeUnitDriver{t: t, active: active}); err != nil {
		t.Fatal(err)
	}
	if err := gdb.SetConfig(gdb.Config{"default": {{Type: "bm01_unit", Name: "bm01_unit"}}}); err != nil {
		t.Fatal(err)
	}
	if path == "specified" {
		got, err := contact.AddContactToGroup(context.Background(), "blocked@example.invalid", 7)
		if active == 0 {
			if err == nil || !strings.Contains(err.Error(), "unsubscribed") {
				t.Fatalf("inactive recipient was accepted: %v", err)
			}
		} else if err != nil || got == nil || got.Active != active {
			t.Fatalf("active=%d changed: %+v %v", active, got, err)
		}
	} else {
		_, err := ensureContactAndGroup(context.Background(), "blocked@example.invalid", 23)
		if err == nil || !strings.Contains(err.Error(), "unsubscribed") {
			t.Fatalf("inactive automatic recipient was accepted: %v", err)
		}
	}
}
