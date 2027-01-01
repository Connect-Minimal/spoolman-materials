package materials

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

func check(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

type rig struct {
	*ledger
	t       *testing.T
	inv     inventory
	s       sample
	grant   wirerpc.DatabaseGrant
	account string
}

func start(t *testing.T) *rig {
	g := wirerpc.DatabaseGrant{Engine: wirerpc.DatabaseSQLite, DSN: filepath.Join(t.TempDir(), "ledger.db")}
	if dsn := os.Getenv("MATERIALS_TEST_POSTGRES"); dsn != "" {
		g = wirerpc.DatabaseGrant{Engine: wirerpc.DatabasePostgres, DSN: dsn}
	}
	account := uuid.NewString()
	l, _, err := open(t.Context(), g, account, true)
	check(t, err)
	h := &rig{l, t, index([]record{{ID: 1}, {ID: 2}, {ID: 3}}), sample{device: "core", at: time.Now().UnixMilli(), tools: []reading{{tool: "0", valid: true}, {tool: "1", valid: true}}}, g, account}
	t.Cleanup(func() { h.db.Close() })
	return h
}

func (h *rig) record(a, b int64) {
	h.t.Helper()
	h.s.at++
	h.s.tools[0].um, h.s.tools[1].um = a*1000, b*1000
	_, err := h.observe(h.t.Context(), h.s, h.inv)
	check(h.t, err)
}
func (h *rig) view(job string) printer {
	h.t.Helper()
	v, err := h.read(h.t.Context(), h.s.device, job, 10, map[string]bool{"0": true, "1": true})
	check(h.t, err)
	return v
}
func (h *rig) choose(id int) {
	h.t.Helper()
	p := h.view("").Tools[0]
	check(h.t, h.selectSpool(h.t.Context(), h.s.device, selection{Tool: p.Tool, Spool: &id, Revision: p.Revision}, h.inv))
}
func (h *rig) take(id int, mm int64) {
	h.t.Helper()
	tr, err := h.claim(h.t.Context())
	check(h.t, err)
	if tr.spool != id || tr.amount != mm*1000 {
		h.t.Fatalf("expected #%d %d mm, got %+v", id, mm, tr)
	}
	if id > 0 {
		check(h.t, h.settle(h.t.Context(), "", tr.attempt, true))
		h.stopSending(tr.attempt)
	}
}

func TestLiveCorrectionAndRepeatedSections(t *testing.T) {
	h := start(t)
	h.record(400, 0)
	h.choose(1)
	h.s.printing, h.s.job = true, "A"
	h.record(500, 0)
	h.take(1, 100)
	h.record(525, 0)
	h.choose(2)
	h.take(1, -100)
	h.take(2, 125)
	h.record(550, 5)
	h.take(2, 25)
	h.s.tools[0].active = true
	h.s.state, h.s.prompt = "ATTENTION", "pause1"
	h.record(600, 10)
	h.record(700, 12)
	h.choose(1)
	h.s.state, h.s.prompt = "PRINTING", ""
	h.record(730, 12)
	h.s.state, h.s.prompt = "ATTENTION", "pause2"
	h.record(760, 12)
	h.record(800, 18)
	h.choose(1) // Confirm the same spool after the second replacement.
	h.s.printing, h.s.job = false, ""
	h.record(825, 19)
	h.record(900, 19)
	h.take(2, 50)
	h.take(1, 160)
	h.take(1, 65)
	h.take(1, 75)
	h.take(0, 0)
	r := h.view("A").Runs[0]
	if r.Section != 3 || len(r.Cells) != 6 || r.Cells[1].Measured != 10000 || r.Cells[3].Measured != 2000 || r.Cells[5].Measured != 7000 {
		t.Fatalf("%+v", r)
	}
	c := r.Cells[4]
	change := selection{Tool: c.Tool, Cell: c.ID, Spool: new(3), Revision: c.Revision}
	check(t, h.selectSpool(t.Context(), "core", change, h.inv))
	h.take(1, -65)
	h.take(3, 65)
	if h.view("").Tools[0].Spool != 1 {
		t.Fatal("historical correction changed loaded spool")
	}
	if !errors.Is(h.selectSpool(t.Context(), "core", change, h.inv), errStale) {
		t.Fatal("accepted stale change")
	}
}

func TestLateIdentityResetAndUncertainDebit(t *testing.T) {
	h := start(t)
	h.s.printing, h.s.machine = true, "9"
	h.record(0, 0)
	h.choose(1)
	h.record(200, 0)
	tr, err := h.claim(t.Context())
	check(t, err)
	if tr.amount != 200000 {
		t.Fatal(tr)
	}
	h.s.job = "A"
	h.record(300, 0)
	h.s.tools[0].epoch++
	h.record(12, 0)
	h.s.job = "B"
	h.record(42, 0)
	h.take(0, 0)
	h.db.Close()
	h.ledger, _, err = open(t.Context(), h.grant, h.account, true)
	check(t, err)
	h.record(42, 0)
	h.take(1, 30)
	h.take(0, 0)
	c := h.view("A").Runs[0].Cells[0]
	if c.Measured != 300000 || c.Pending != 200000 || c.Sending {
		t.Fatal(c)
	}
	check(t, h.settle(t.Context(), "core", tr.attempt, true))
	h.take(1, 100)
	h.take(0, 0)
	if h.settle(t.Context(), "core", tr.attempt, false) == nil {
		t.Fatal("duplicate review accepted")
	}
}

func TestSelectionDuringTransfer(t *testing.T) {
	h := start(t)
	h.s.printing = true
	h.record(0, 0)
	h.choose(1)
	h.record(40, 0)
	tr, err := h.claim(t.Context())
	check(t, err)
	h.choose(2)
	h.record(50, 0)
	if h.settle(t.Context(), "core", tr.attempt, false) == nil {
		t.Fatal("review allowed during send")
	}
	check(t, h.settle(t.Context(), "", tr.attempt, true))
	h.stopSending(tr.attempt)
	h.take(1, -40)
	h.take(2, 50)
	h.take(0, 0)
}

func TestIdleAndPreview(t *testing.T) {
	h := start(t)
	h.record(20, 0)
	h.record(45, 0)
	h.s.at += idleGap
	h.record(80, 0)
	p := h.view("")
	if len(p.Runs) != 2 || p.Runs[0].Cells[0].Measured != 35000 {
		t.Fatal(p)
	}
	c := p.Runs[1].Cells[0]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: "0", Cell: c.ID, Revision: c.Revision, Spool: new(1)}, h.inv))
	h.take(1, 25)
	h.take(0, 0)
	h.db.Close()
	var err error
	h.ledger, _, err = open(t.Context(), h.grant, h.account, false)
	check(t, err)
	h.record(85, 0)
	h.choose(2)
	h.record(95, 0)
	h.take(0, 0)
	h.db.Close()
	h.ledger, _, err = open(t.Context(), h.grant, h.account, true)
	check(t, err)
	h.record(100, 0)
	h.take(0, 0)
}

func TestPrinterTelemetry(t *testing.T) {
	var d deviceapi.Device
	check(t, json.Unmarshal([]byte(`{"id":"prusa","connected":true,"state":{
 "/state":"ATTENTION","/job/id":17,"/dialog/code":"13829","/dialog/id":11,
 "/tools/0/feeder/slot_count":1,"/tools/0/odometer_e":200,"/tools/0/odometer_id":1,
 "/tools/0.0/odometer_e":10.045,"/tools/0.0/odometer_id":3,"/tools/1/enabled":false,
 "/tools/0.0/material_package_instance/uuid":"bf63e92d-9ca5-53d7-9fab-ffdd0240c585"
 }}`), &d))
	s := snapshot(d, deviceapi.Jobs{Current: &deviceapi.Job{ID: "job", DeviceJobID: "17"}}, time.Now())
	if s.job != "job" || s.prompt != "11" || len(s.tools) != 1 || s.tools[0].tool != "0.0" || s.tools[0].um != 10045 || s.tools[0].tag == "" {
		t.Fatalf("%+v", s)
	}
}

func TestManualSelectionDoesNotRegisterTag(t *testing.T) {
	h := start(t)
	h.s.tools[0].tag = galaxy
	h.record(0, 0)
	h.record(25, 0)
	if p := h.view("").Tools[0]; p.Source != "unknown" || p.Spool != 0 {
		t.Fatal(p)
	}
	h.choose(2)
	h.record(35, 0)
	h.take(2, 10)
	h.s.tools[0].tag = ""
	h.record(35, 0)
	h.s.tools[0].tag = galaxy
	h.record(35, 0)
	if p := h.view("").Tools[0]; p.Spool != 0 || p.Source != "unknown" {
		t.Fatal(p)
	}
	h.inv.derived[galaxy] = 1
	h.record(45, 0)
	h.take(1, 10)
	h.choose(2)
	h.record(55, 0)
	h.take(2, 10)
	h.s.tools[0].tag = ""
	h.record(55, 0)
	h.s.tools[0].tag = galaxy
	h.record(60, 0)
	if p := h.view("").Tools[0]; p.Spool != 1 || p.Source != "uid" {
		t.Fatal(p)
	}
	h.take(1, 5)
	h.take(0, 0)
}

func TestOldLocalLinkCannotOverrideSpoolman(t *testing.T) {
	h := start(t)
	// A database upgraded from 0.1.0 may still contain this obsolete row.
	_, err := h.db.Exec("INSERT INTO links (account,tag,spool) VALUES($1,$2,2)", h.account, galaxy)
	check(t, err)
	h.s.tools[0].tag = galaxy
	h.record(0, 0)
	if p := h.view("").Tools[0]; p.Spool != 0 || p.Source != "unknown" {
		t.Fatal(p)
	}
	h.record(25, 0)
	h.inv.derived[galaxy] = 1
	h.record(30, 0)
	h.take(1, 30)
	h.take(0, 0)
}

func TestVirtualTools(t *testing.T) {
	var d deviceapi.Device
	check(t, json.Unmarshal([]byte(`{"state":{
 "/tools/0/feeder/model":"MMU3","/tools/0/feeder/slot_count":3,"/tools/0/active":true,
 "/tools/0/features/nozzle_diameter":0.4,"/tools/0/odometer_e":987,
 "/tools/0.0/active":false,"/tools/0.1/enabled":false,"/tools/0.2/active":true,
 "/tools/0.3/active":false
 }}`), &d))
	tree := connectorapi.ReadTools(d.State)
	ps := []position{}
	for _, v := range readings(tree) {
		ps = append(ps, position{Tool: v.tool})
	}
	describeTools(tree, ps)
	if len(ps) != 2 {
		t.Fatal(ps)
	}
	for _, p := range ps {
		if (p.Tool != "0.0" && p.Tool != "0.2") || p.Active != (p.Tool == "0.2") || p.Feeder != "MMU3" || p.Nozzle != 0.4 {
			t.Fatal(p)
		}
	}
}
