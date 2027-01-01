package materials

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

func TestChangesWhilePaused(t *testing.T) {
	h := start(t)
	h.s.printing = true
	h.s.job = "a"
	h.s.tools[0].tag = galaxy
	h.inv.derived[galaxy] = 1
	h.record(350, 20)
	h.record(425, 50)
	h.s.prompt = "1"
	h.record(450, 50)
	h.record(460, 70)
	next := uuid.NewString()
	h.inv.derived[next] = 2
	h.s.tools[0].tag = next
	h.record(500, 80)
	h.s.prompt = ""
	h.record(510, 110)
	h.record(500, 100)
	h.record(510, 110)
	h.take(1, 100)
	h.take(2, 60)
	h.take(0, 0)
	r := h.view("a").Runs[0]
	if r.Section != 2 || len(r.Cells) != 4 || r.Cells[3].Measured != 60000 {
		t.Fatal(r)
	}
	p := h.view("").Tools[0]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: p.Tool, Spool: new(3), Revision: p.Revision, Next: true}, h.inv))
	h.record(515, 125)
	h.take(3, 5)
	h.take(0, 0)
	if h.view("a").Runs[0].Section != 3 {
		t.Fatal("manual section missing")
	}
}

func TestPurgeCorrectionAndHistory(t *testing.T) {
	h := start(t)
	h.record(0, 0)
	h.choose(1)
	h.record(35, 0)
	c := h.view("").Runs[0].Cells[0]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: "0", Spool: new(2), Revision: c.Revision, Cell: c.ID}, h.inv))
	h.record(65, 0)
	h.take(2, 35)
	h.take(1, 30)
	h.take(0, 0)
	if h.view("").Tools[0].Spool != 1 {
		t.Fatal("changed loaded spool")
	}
	h.s.at += idleGap
	h.record(80, 20)
	// Both a completed and an active print can precede the newest purge.
	// Neither should consume a slot on a page of between-print usage.
	h.s.printing, h.s.job = true, "first"
	h.record(90, 20)
	h.s.job = "second"
	h.record(100, 20)
	first, err := h.page(t.Context(), "core", "", 2, nil, "idle", "")
	check(t, err)
	if !first.More || len(first.Runs) != 2 || first.Runs[0].Printing || first.Runs[1].Printing {
		t.Fatal(first)
	}
	second, err := h.page(t.Context(), "core", "", 2, nil, "idle", first.Runs[1].ID)
	check(t, err)
	if second.More || len(second.Runs) != 1 || second.Runs[0].Cells[0].ID != c.ID {
		t.Fatal(second)
	}
	review, err := h.page(t.Context(), "core", "", 2, nil, "review", "")
	check(t, err)
	if review.More || len(review.Runs) != 1 || len(review.Runs[0].Cells) != 2 {
		t.Fatal(review)
	}
}

type simulator struct {
	device         deviceapi.Device
	operate, admin bool
}

func (s *simulator) List(_ context.Context, p deviceapi.ListParams) (deviceapi.Page, error) {
	if p.Principal != "user:a" {
		return deviceapi.Page{}, errors.New("hidden")
	}
	return deviceapi.Page{Items: []deviceapi.Device{s.device}, Total: 1}, nil
}
func (s *simulator) Get(_ context.Context, p deviceapi.GetParams) (deviceapi.Device, error) {
	if p.ID != "core" || p.Principal != "user:a" {
		return deviceapi.Device{}, errors.New("hidden")
	}
	return s.device, nil
}
func (s *simulator) Jobs(context.Context, deviceapi.JobsParams) (deviceapi.Jobs, error) {
	return deviceapi.Jobs{Current: &deviceapi.Job{ID: "job", DeviceJobID: "1"}}, nil
}
func (s *simulator) Check(_ context.Context, p accessapi.CheckParams) (accessapi.Decision, error) {
	return accessapi.Decision{Allowed: p.Subject == "user:a" && (p.ObjectID == "core" && p.Action == "operate" && s.operate || p.ObjectID == "sink" && p.Action == "configure_resource" && s.admin)}, nil
}

func TestDisplayPreferencesAndPhysicalHeads(t *testing.T) {
	h := start(t)
	d := deviceapi.Device{ID: "core", Kind: "printer", Connected: true, State: map[string]json.RawMessage{
		"/tools/0/features/nozzle_diameter":                                []byte("0.6"),
		"/tools/0/material_package_instance/package/material/abbreviation": []byte(`"PLA"`),
		"/tools/1/material_package_instance/package/material/abbreviation": []byte(`""`),
	}}
	f := &simulator{device: d}
	remote, err := connect("https://spoolman.example/inventory/api/v1/")
	check(t, err)
	a := &service{devices: f, ledger: h.ledger, remote: remote, inventory: h.inv}
	check(t, a.sample(t.Context(), d))
	for _, unit := range []string{"g", "mm"} {
		req, err := (routesapi.Request{Principal: "user:a", Method: "GET", Path: "/materials"}).HTTP(t.Context())
		check(t, err)
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, req)
		var result struct {
			SpoolmanURL string             `json:"spoolmanUrl"`
			Unit        string             `json:"unit"`
			Printers    map[string]printer `json:"printers"`
		}
		check(t, json.Unmarshal(w.Body.Bytes(), &result))
		tools := result.Printers["core"].Tools
		if w.Code != 200 || result.Unit != unit || result.SpoolmanURL != "https://spoolman.example/inventory" ||
			len(tools) != 2 || tools[0].Nozzle != 0.6 || tools[0].Reported == nil || *tools[0].Reported != "PLA" ||
			tools[1].Nozzle != 0 || tools[1].Reported == nil || *tools[1].Reported != "" {
			t.Fatal(w.Body.String())
		}
		a.millimeters = true
	}
}

func TestRoutesEnforcePrinterPermissions(t *testing.T) {
	h := start(t)
	d := deviceapi.Device{ID: "core", Kind: "printer", Connected: true, State: map[string]json.RawMessage{
		"/tools/0/odometer_e": []byte("0"), "/tools/0/odometer_id": []byte("1"), "/tools/0/material_package_instance/uuid": []byte(`"` + galaxy + `"`),
	}}
	f := &simulator{device: d}
	a := &service{devices: f, ledger: h.ledger, remote: &spoolman{}, access: f, inventory: h.inv}
	check(t, a.sample(t.Context(), d))
	p := h.view("").Tools[0]
	selectTool := selection{Tool: "0", Spool: new(1), Revision: p.Revision}
	request := func(who, method, path string, status int) {
		t.Helper()
		b, _ := json.Marshal(selectTool)
		req, err := (routesapi.Request{Principal: who, Method: method, Path: path, Body: b}).HTTP(t.Context())
		check(t, err)
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s got %d %s", path, w.Code, w.Body.String())
		}
	}
	request("", "GET", "/materials", 403)
	request("user:a", "GET", "/materials", 200)
	request("user:a", "GET", "/printers/other/activity", 404)
	request("user:a", "GET", "/printers/core/activity", 200)
	request("user:a", "PUT", "/printers/core/selection", 403)
	f.operate = true
	request("user:a", "PUT", "/printers/core/selection", 200)
	request("user:a", "PUT", "/printers/core/selection", 409)
	if h.view("").Tools[0].Source != "manual" {
		t.Fatal("manual selection not persisted")
	}
}

func TestUnknownOutcomeNotRetried(t *testing.T) {
	h := start(t)
	h.record(0, 0)
	h.choose(1)
	h.record(100, 0)
	tr, err := h.claim(t.Context())
	check(t, err)
	h.stopSending(tr.attempt)
	h.record(150, 0)
	h.take(0, 0)
	if h.settle(t.Context(), "another device", tr.attempt, false) == nil {
		t.Fatal("wrong device")
	}
	check(t, h.settle(t.Context(), "core", tr.attempt, false))
	h.take(1, 150)
	h.take(0, 0)
}

func TestJobSettlement(t *testing.T) {
	h := start(t)
	h.s.machine, h.s.printing = "17", true
	h.record(0, 0)
	h.record(15, 0)
	h.s.lastMachine, h.s.lastJob, h.s.ended = "17", "settled", h.s.at+1
	h.s.printing = false
	h.record(28, 0)
	h.s.at += time.Minute.Milliseconds()
	h.record(39, 0)
	r := h.view("settled").Runs
	if len(r) != 1 || r[0].Cells[0].Measured != 28000 {
		t.Fatal(r)
	}
}

func TestJobIdentityAfterSettlement(t *testing.T) {
	h := start(t)
	h.record(0, 0)
	h.choose(1)
	h.s.machine, h.s.printing = "17", true
	h.record(10, 0)
	start := h.s.at
	h.s.printing = false
	h.record(18, 0)
	end := h.s.at
	h.record(23, 0)
	h.reopen()
	// An earlier print can have the same machine number after a reset.
	h.s.lastJob, h.s.lastMachine, h.s.ended = "older", "17", start-1
	h.record(23, 0)
	if len(h.view("older").Runs) != 0 {
		t.Fatal("reused machine number associated with the wrong job")
	}
	h.s.lastJob, h.s.ended = "finished", end
	h.record(23, 0)
	h.record(25, 0)
	v := h.view("finished")
	if len(v.Runs) != 1 || v.Runs[0].ID == v.Current || v.Runs[0].Cells[0].Measured != 18000 {
		t.Fatal("late job identity lost or changed current activity", v)
	}
	h.take(1, 18)
	h.take(1, 7)
	h.take(0, 0)
}

func TestStagedLoadSurvivesOutgoingTag(t *testing.T) {
	h := start(t)
	h.inv.derived[galaxy] = 1
	v := &h.s.tools[0]
	v.material, v.tag = new("PLA"), galaxy
	h.inv.Spools[2] = spool{ID: 2, Material: "PLA"}
	h.record(0, 0)
	p := h.view("").Tools[0]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: "0", Spool: new(2), Revision: p.Revision, Loading: true}, h.inv))
	h.record(7, 0)
	h.take(1, 7)
	if p := h.view("").Tools[0]; p.Loading != 2 || p.Spool != 1 {
		t.Fatalf("outgoing tag cancelled the replacement: %+v", p)
	}
	v.material, v.tag = new(""), ""
	h.record(7, 0)
	h.record(26, 0)
	h.take(0, 0)
	v.material = new("PLA")
	h.record(102, 0)
	h.take(2, 95)
	h.take(0, 0)
}

func TestLoadWaitsForPrinter(t *testing.T) {
	h := start(t)
	h.s.tools[0].material = new("PLA")
	sp := h.inv.Spools[2]
	sp.Material = "PLA"
	h.inv.Spools[2] = sp
	h.record(0, 0)
	h.choose(1)
	p := h.view("").Tools[0]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: "0", Spool: new(2), Revision: p.Revision, Loading: true}, h.inv))
	h.record(20, 0)
	h.take(1, 20)
	p = h.view("").Tools[0]
	if p.Loading != 2 || p.Spool != 1 {
		t.Fatal(p)
	}
	h.s.tools[0].material = new("")
	h.record(20, 0)
	h.s.tools[0].material = new("PLA")
	h.record(40, 0)
	h.take(2, 20)
	p = h.view("").Tools[0]
	if p.Loading != 0 || p.Spool != 2 {
		t.Fatal(p)
	}
}

func TestAutomaticTagChange(t *testing.T) {
	h := start(t)
	h.s.printing = true
	h.s.tools[0].tag = galaxy
	h.inv.derived[galaxy] = 1
	h.record(0, 0)
	h.record(20, 10)
	tag := uuid.NewString()
	h.s.tools[0].tag = tag
	h.inv.derived[tag] = 2
	h.record(25, 15)
	h.record(40, 30)
	h.take(1, 25)
	h.take(2, 15)
	h.take(0, 0)
	if r := h.view("").Runs[0]; r.Section != 2 || len(r.Cells) != 4 {
		t.Fatal(r)
	}
}

func TestReassignedIdentityCannotKeepChargingOldCell(t *testing.T) {
	h := start(t)
	h.s.printing = true
	h.s.tools[0].tag = galaxy
	h.inv.derived[galaxy] = 1
	h.record(0, 0)
	h.record(25, 0)
	h.inv.derived[galaxy] = 0
	h.record(25, 0)
	h.record(40, 0)
	h.take(1, 25)
	h.take(0, 0)
	if p := h.view("").Tools[0]; p.Spool != 0 || p.Source != "conflict" {
		t.Fatal(p)
	}
	h.inv.derived[galaxy] = 2
	h.record(45, 0)
	h.take(2, 20)
	h.take(0, 0)
}
