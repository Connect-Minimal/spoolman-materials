package materials

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
)

const freshTag = "aa289b8e-0754-46fb-a885-b3d34e144f46"

func printingRig(t *testing.T) *rig {
	h := start(t)
	h.s.printing = true
	h.s.job = "A"
	h.s.tools[0].active = true
	h.s.tools[0].tag = galaxy
	h.inv.derived[galaxy] = 1
	h.inv.derived[freshTag] = 2
	h.record(100, 0)
	h.record(110, 0)
	h.take(1, 10)
	return h
}
func TestPromptHoldsOnlyAffectedToolUntilKeep(t *testing.T) {
	h := printingRig(t)
	other := h.view("").Tools[1]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: other.Tool, Revision: other.Revision, Spool: new(3)}, h.inv))
	h.s.prompt = "123"
	h.record(120, 0)
	h.take(1, 10)
	h.record(135, 5)
	h.take(3, 5)
	h.take(0, 0)
	h.s.tools[0].tag = ""
	h.record(145, 5)
	h.s.prompt = ""
	h.s.tools[0].tag = galaxy
	h.record(150, 5)
	h.take(0, 0)
	h.db.Close()
	var err error
	h.ledger, _, err = open(t.Context(), h.grant, h.account, true)
	check(t, err)
	h.s.prompt = "123"
	h.record(155, 5)
	view := h.view("A")
	p := view.Tools[0]
	if !p.Confirm || p.Previous != 1 || p.Spool != 0 || view.Tools[1].Confirm || view.Runs[0].Section != 2 || view.Runs[0].Cells[1].Spool != 0 {
		t.Fatal(view)
	}
	h.choose(1)
	h.take(1, 35)
	h.s.prompt = ""
	h.record(160, 5)
	h.take(1, 5)
	h.take(0, 0)
	if h.view("").Tools[0].Confirm {
		t.Fatal("still waiting")
	}
}
func TestLateTagResolvesAfterPromptOnce(t *testing.T) {
	h := printingRig(t)
	h.s.prompt = "4"
	h.record(120, 0)
	h.take(1, 10)
	h.s.prompt = ""
	h.s.tools[0].tag = ""
	h.record(125, 0)
	h.s.tools[0].tag = freshTag
	h.inv.derived[freshTag] = 0
	h.record(130, 0)
	h.take(0, 0)
	if p := h.view("").Tools[0]; !p.Confirm || p.Spool != 0 {
		t.Fatal(p)
	}
	h.inv.derived[freshTag] = 2
	h.record(135, 0)
	h.take(2, 15)
	h.record(140, 0)
	h.take(2, 5)
	h.take(0, 0)
	v := h.view("")
	if v.Tools[0].Confirm || v.Tools[0].Source != "uid" || v.Runs[0].Section != 2 || v.Runs[0].Cells[0].Spool != 1 {
		t.Fatal(v)
	}
}
func TestExplicitReplacementWinsAgainstDelayedNFC(t *testing.T) {
	h := printingRig(t)
	h.s.state, h.s.prompt = "ATTENTION", "15"
	h.record(110, 0)
	h.record(135, 0)
	h.take(0, 0)
	h.choose(3)
	h.take(3, 25)
	h.s.prompt = "16"
	h.s.tools[0].tag = ""
	h.record(140, 0)
	h.s.state, h.s.prompt = "PRINTING", ""
	h.s.tools[0].tag = freshTag
	h.record(145, 0)
	h.take(3, 10)
	h.take(0, 0)
	v := h.view("")
	if p := v.Tools[0]; p.Spool != 3 || p.Source != "manual" || p.Confirm || v.Runs[0].Section != 2 {
		t.Fatal(v)
	}
}
func TestImmediateReplacementAndOrdinaryPause(t *testing.T) {
	d := deviceapi.Device{ID: "core", Kind: "printer", State: map[string]json.RawMessage{
		"/state": []byte(`"PAUSED"`), "/job/id": []byte("7"), "/dialog/code": []byte("13828"), "/dialog/id": []byte("2"), "/tools/0/active": []byte("true"),
	}}
	s := snapshot(d, deviceapi.Jobs{}, time.Now())
	if !s.printing || s.prompt != "" || len(s.tools) != 1 || !s.tools[0].active {
		t.Fatal(s)
	}
	h := printingRig(t)
	h.s.prompt = s.prompt
	h.record(115, 0)
	h.take(1, 5)
	if h.view("").Runs[0].Section != 1 {
		t.Fatal("pause split the print")
	}
	d.State["/dialog/code"] = []byte("13829")
	delete(d.State, "/dialog/id")
	h.s.prompt = snapshot(d, deviceapi.Jobs{}, time.Now()).prompt
	if h.s.prompt == "" {
		t.Fatal("missed replacement without a dialog ID")
	}
	h.s.tools[0].tag = freshTag
	h.record(115, 0)
	h.record(120, 0)
	h.take(2, 5)
	if p := h.view("").Tools[0]; p.Confirm || p.Spool != 2 {
		t.Fatal(p)
	}
}

func TestManualReplacementBeforeEmpty(t *testing.T) {
	h := printingRig(t)
	v := &h.s.tools[0]
	h.s.state, h.s.prompt, v.material = "ATTENTION", "1", new("PLA")
	h.record(110, 0)
	h.choose(3)
	h.s.prompt, v.material, v.tag = "2", new(""), ""
	h.record(110, 0)
	h.record(130, 0)
	h.take(0, 0)
	if p := h.view("").Tools[0]; p.Spool != 0 || p.Tag != "" || p.Confirm {
		t.Fatal(p)
	}
	h.reopen()
	v.material, v.tag = new("PLA"), freshTag
	h.record(140, 0)
	h.take(3, 30)
	h.take(0, 0)
	if v := h.view("A"); v.Runs[0].Section != 2 || v.Tools[0].Spool != 3 || v.Tools[0].Source != "manual" {
		t.Fatal(v)
	}
}

func TestOneReplacementAcrossDialogIDs(t *testing.T) {
	h := printingRig(t)
	v := &h.s.tools[0]
	v.material = new("PLA")
	// A CORE One reported many IDs under the same 31829 prompt, including
	// changes before the outgoing tag cleared and while the meter stood still.
	h.s.state, h.s.prompt = "ATTENTION", "1319093334"
	h.record(110, 0)
	h.s.prompt = "1319093336"
	h.record(110, 0)
	h.s.prompt = "1319093338"
	h.record(117, 0)
	h.s.prompt = "1319093340"
	h.record(117, 0)
	if p := h.view("").Tools[0]; !p.Confirm || p.Previous != 1 || p.Spool != 0 {
		t.Fatal(p)
	}
	v.material, v.tag = new(""), ""
	h.s.prompt = "1319093358"
	h.record(117, 0)
	h.take(1, 7)
	h.take(0, 0)

	h.reopen()
	h.s.prompt = ""
	h.record(135, 0)
	h.s.prompt = "1319093360"
	v.material, v.tag = new("PLA"), freshTag
	h.record(140, 0)
	h.s.prompt = "1319093361"
	h.record(145, 0)
	h.take(2, 28)
	h.take(0, 0)
	if r := h.view("A").Runs[0]; r.Section != 2 || len(r.Cells) != 2 || r.Cells[1].Spool != 2 {
		t.Fatal(r)
	}

	// A real resume with no extrusion must still arm the next exchange.
	h.s.state, h.s.prompt = "PRINTING", ""
	h.record(145, 0)
	h.s.state, h.s.prompt = "ATTENTION", "1319093362"
	h.record(145, 0)
	if p := h.view("").Tools[0]; !p.Confirm || p.Previous != 2 || h.view("A").Runs[0].Section != 3 {
		t.Fatal(p)
	}
}

func TestReplaceWithStaleTagAfterUnload(t *testing.T) {
	h := printingRig(t)
	v := &h.s.tools[0]
	// Replay the CORE One sequence. The active tag returned unchanged
	// after a 7 mm unload, 95 mm feed and 68 mm purge.
	h.s.state, h.s.prompt, v.material = "ATTENTION", "1", new("PLA")
	h.record(110, 0)
	h.s.prompt = "2"
	h.record(117, 0)
	h.take(0, 0)
	h.reopen()
	v.material, v.tag = new(""), ""
	h.record(117, 0)
	h.take(1, 7)
	h.record(136, 0)
	v.material, v.tag = new("PLA"), galaxy
	h.record(212, 0)
	h.s.prompt = "3"
	h.record(280, 0)
	h.s.prompt = "" // A different dialog briefly interrupted 31829.
	h.record(280, 0)
	h.s.prompt = "4"
	h.record(280, 0)
	h.s.state, h.s.prompt = "PRINTING", ""
	h.record(293, 0)
	h.take(0, 0)
	if p := h.view("").Tools[0]; !p.Confirm || p.Previous != 1 || p.Spool != 0 {
		t.Fatal(p)
	}
	h.choose(2)
	h.take(2, 163+13)
	h.record(295, 0)
	h.take(2, 2)
	h.take(0, 0)
	r := h.view("A").Runs[0]
	if r.Section != 2 || len(r.Cells) != 2 || r.Cells[0].Measured != 17000 || r.Cells[1].Measured != 178000 {
		t.Fatal(r)
	}
}

func TestFirstEmptyReadingOnlyAffectsOutgoingToolOnce(t *testing.T) {
	h := printingRig(t)
	v := &h.s.tools[0]
	other := h.view("").Tools[1]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: other.Tool, Revision: other.Revision, Spool: new(3)}, h.inv))
	h.s.state, h.s.prompt, v.material = "ATTENTION", "1", new("PLA")
	h.record(110, 0)
	v.material, v.tag = nil, ""
	h.record(115, 3)
	h.take(3, 3)
	h.take(0, 0)
	v.material = new("")
	h.record(117, 3)
	h.take(1, 7)
	h.record(120, 3)
	v.material = new("PLA")
	h.record(123, 3)
	h.reopen()
	v.material = new("")
	h.record(127, 3)
	h.take(0, 0)
	v.material, v.tag = new("PLA"), freshTag
	h.record(130, 3)
	h.take(2, 13)
	h.take(0, 0)
	if r := h.view("A").Runs[0]; r.Section != 2 || len(r.Cells) != 3 || r.Cells[2].Measured != 3000 {
		t.Fatal(r)
	}
}

func TestConfirmAfterSettlement(t *testing.T) {
	h := printingRig(t)
	h.s.prompt = "1"
	h.record(110, 0)
	h.s.printing = false
	h.s.prompt = ""
	h.record(117, 0)
	h.take(0, 0)
	h.choose(2)
	h.take(2, 7)
	h.record(120, 0)
	h.take(2, 3)
	h.take(0, 0)
}

func TestPendingSwapDoesNotCrossPrints(t *testing.T) {
	for _, mode := range []string{"manual", "tag"} {
		t.Run(mode, func(t *testing.T) {
			h := printingRig(t)
			h.s.state, h.s.prompt = "ATTENTION", "1"
			h.record(110, 0)
			h.s.state, h.s.prompt = "PRINTING", ""
			h.record(123, 0)
			h.s.state, h.s.printing = "FINISHED", false
			h.record(123, 0)
			h.take(0, 0)
			h.s.job, h.s.state, h.s.printing = "B", "PRINTING", true
			h.record(130, 0)
			h.take(0, 0)
			if mode == "tag" {
				h.s.tools[0].tag = freshTag
			} else {
				h.choose(2)
			}
			h.record(140, 0)
			h.take(2, 17)
			h.take(0, 0)
			if prior := h.view("A").Runs[0].Cells[1]; prior.Spool != 0 || prior.Measured != 13000 {
				t.Fatal("new print changed the previous print", prior)
			}
		})
	}
}

func TestResumeWithOnlyJobState(t *testing.T) {
	d := deviceapi.Device{ID: "core", Kind: "printer", State: map[string]json.RawMessage{
		"/job/state": []byte(`"PRINTING"`), "/job/id": []byte("7"),
	}}
	resume := snapshot(d, deviceapi.Jobs{}, time.Now())
	h := printingRig(t)
	h.s.state, h.s.prompt = "ATTENTION", "1"
	h.record(110, 0)
	h.choose(2)
	h.s.state, h.s.prompt = resume.state, ""
	h.record(122, 0)
	h.s.state, h.s.prompt = "ATTENTION", "2"
	h.record(122, 0)
	if r := h.view("A").Runs[0]; r.Section != 3 {
		t.Fatal("second physical replacement was ignored", r.Section)
	}
}
