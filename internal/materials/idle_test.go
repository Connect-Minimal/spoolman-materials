package materials

import (
	"errors"
	"testing"
	"time"
)

func (h *rig) idleRuns() []run {
	h.t.Helper()
	p, err := h.page(h.t.Context(), h.s.device, "", 20, nil, "idle", "")
	check(h.t, err)
	return p.Runs
}

func (h *rig) reopen() {
	h.t.Helper()
	check(h.t, h.db.Close())
	var err error
	h.ledger, _, err = open(h.t.Context(), h.grant, h.account, h.live)
	check(h.t, err)
}

// Replay the cumulative readings observed during three CORE One loads. The
// first 57 mm were reported before either the material or the tag appeared.
func TestCoreOneLoadBatches(t *testing.T) {
	for _, tc := range []struct {
		name, material, tag string
		feed                []int64
	}{
		{"untagged ASA", "ASA", "", []int64{38, 57, 133, 154}},
		{"additional PLA purges", "PLA", "", []int64{38, 57, 133, 201, 269, 291}},
		{"NFC PLA", "PLA", galaxy, []int64{38, 57, 133, 154}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := start(t)
			h.inv.derived[galaxy] = 1
			v := &h.s.tools[0]
			v.material, h.s.state = new(""), "IDLE"
			h.record(0, 0)
			h.s.state = "BUSY"
			for n, total := range tc.feed {
				h.s.at += (35 * time.Second).Milliseconds()
				if n == 2 {
					h.reopen()
					v.material, v.tag = &tc.material, tc.tag
				}
				h.record(total, 0)
				h.record(total, 0)
				if n < 2 || tc.tag == "" {
					h.take(0, 0)
				} else if n == 2 {
					h.take(1, 133)
				} else {
					h.take(1, total-tc.feed[n-1])
				}
			}
			h.s.state = "IDLE"
			total := tc.feed[len(tc.feed)-1]
			h.record(total, 0)
			if tc.tag == "" {
				h.choose(1)
				h.take(1, total)
			}
			h.take(0, 0)
			r := h.idleRuns()
			if len(r) != 1 || len(r[0].Cells) != 1 || r[0].Cells[0].Measured != total*1000 || r[0].Cells[0].Spool != 1 {
				t.Fatalf("expected one incoming batch: %+v", r)
			}
			h.s.state = "BUSY"
			h.record(total+5, 0)
			h.take(1, 5)
			if len(h.idleRuns()) != 2 {
				t.Fatal("new operation folded into completed load")
			}
		})
	}
}

func TestUnloadSeparatesManualAssignmentAndStagedLoad(t *testing.T) {
	h := start(t)
	v := &h.s.tools[0]
	v.material = new("PLA")
	sp := h.inv.Spools[2]
	sp.Material = "PLA"
	h.inv.Spools[2] = sp
	h.record(0, 0)
	h.choose(1)
	tool := h.view("").Tools[0]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: "0", Revision: tool.Revision, Spool: new(2), Loading: true}, h.inv))
	h.s.state = "BUSY"
	v.material = nil
	h.record(8, 0)
	h.take(1, 8)
	v.material = new("")
	h.record(12, 0)
	h.take(1, 4)
	h.inv.derived[galaxy] = 1
	v.tag = galaxy // A stale tag cannot reload an explicitly empty tool.
	h.record(50, 0)
	h.record(69, 0)
	h.take(0, 0)
	h.reopen()
	empty := h.view("").Tools[0]
	if empty.Spool != 0 || empty.Source != "" || empty.Tag != "" || empty.Loading != 2 || empty.Confirm {
		t.Fatal(empty)
	}
	if !errors.Is(h.selectSpool(t.Context(), "core", selection{Tool: "0", Revision: empty.Revision, Spool: new(1)}, h.inv), errStale) {
		t.Fatal("assigned an empty tool")
	}
	v.material, v.tag = new("PLA"), ""
	h.record(145, 0)
	h.take(2, 133)
	h.s.state = "IDLE"
	h.record(166, 0)
	h.take(2, 21)
	h.take(0, 0)
	r := h.idleRuns()
	if len(r) != 2 || r[0].Cells[0].Measured != 154000 || r[1].Cells[0].Measured != 12000 {
		t.Fatal(r)
	}
	c := r[1].Cells[0]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: "0", Cell: c.ID, Revision: c.Revision, Spool: new(3)}, h.inv))
	h.take(1, -12)
	h.take(3, 12)
	h.take(0, 0)
	if h.view("").Tools[0].Spool != 2 || h.idleRuns()[0].Cells[0].Spool != 2 {
		t.Fatal("outgoing correction changed the incoming load")
	}
}

func TestIdleLateTagAndManualChoice(t *testing.T) {
	h := start(t)
	v := &h.s.tools[0]
	v.material = new("")
	h.inv.derived[galaxy] = 1
	h.record(0, 0)
	h.record(38, 0)
	v.material = new("PLA")
	h.record(57, 0)
	h.choose(2)
	h.take(2, 57)
	v.tag = galaxy
	h.record(133, 0)
	h.take(2, 76)
	h.take(0, 0)
	if len(h.idleRuns()) != 1 || h.view("").Tools[0].Spool != 2 {
		t.Fatal("late NFC replaced the explicit selection")
	}
	v.material, v.tag = new(""), ""
	h.record(133, 0)
	h.record(171, 0)
	h.s.at += idleGap
	v.material, v.tag = new("PLA"), galaxy
	h.record(180, 0)
	h.take(1, 9)
	h.take(0, 0)
	if r := h.idleRuns(); len(r) != 3 || r[1].Cells[0].Spool != 0 {
		t.Fatalf("late match crossed the inactivity boundary: %+v", r)
	}
}

func TestSwapDoesNotSplitOtherSlot(t *testing.T) {
	h := start(t)
	h.inv.derived[galaxy], h.inv.derived[freshTag] = 1, 2
	h.s.tools[0].tool, h.s.tools[1].tool = "0.0", "0.1"
	v := &h.s.tools[0]
	v.material, v.tag = new("PLA"), galaxy
	h.s.tools[1].material, h.s.tools[1].tag = new("PLA"), freshTag
	h.record(0, 0)
	h.record(9, 10)
	v.material, v.tag = new(""), ""
	h.record(9, 20)
	h.record(47, 30)
	v.material, v.tag = new("PLA"), galaxy
	h.record(65, 40)
	r := h.idleRuns()
	if len(r) != 2 || len(r[1].Cells) != 2 || r[1].Cells[1].Measured != 40000 || r[0].Cells[0].Measured != 56000 {
		t.Fatalf("unexpected slot batches: %+v", r)
	}
	h.take(1, 9)
	h.take(2, 40)
	h.take(1, 56)
	h.take(0, 0)
}

func TestEmptyDuringPrintExchange(t *testing.T) {
	for _, order := range []string{"empty first", "prompt first", "no prompt"} {
		t.Run(order, func(t *testing.T) {
			h := printingRig(t)
			v := &h.s.tools[0]
			v.material = new("PLA")
			h.choose(3)
			h.take(1, -10)
			h.take(3, 10)
			if order == "prompt first" {
				h.s.prompt = "11"
				h.record(110, 0)
			}
			v.material = new("")
			h.record(110, 0)
			if order == "empty first" {
				h.s.prompt = "11"
			}
			h.record(148, 0)
			h.take(0, 0)
			p := h.view("").Tools[0]
			if p.Spool != 0 || p.Confirm || p.Tag != "" {
				t.Fatal(p)
			}
			h.s.prompt = ""
			v.material = new("PLA")
			h.record(167, 0)
			p = h.view("").Tools[0]
			if !p.Confirm || p.Previous != 3 || p.Spool != 0 {
				t.Fatal(p)
			}
			v.tag = freshTag
			h.record(243, 0)
			h.take(2, 133)
			h.take(0, 0)
			r := h.view("A").Runs[0]
			if r.Section != 2 || len(r.Cells) != 2 || r.Cells[0].Spool != 3 || r.Cells[1].Spool != 2 || len(h.idleRuns()) != 0 {
				t.Fatal(r)
			}
		})
	}
}

func TestPreviewUnloadAndIndependentCorrection(t *testing.T) {
	h := start(t)
	h.live = false
	h.reopen()
	v := &h.s.tools[0]
	v.material = new("PLA")
	h.record(0, 0)
	h.choose(1)
	h.record(15, 0)
	v.material = new("")
	h.record(15, 0)
	h.record(15, 0)
	if p := h.view("").Tools[0]; p.Spool != 0 || p.Loading != 0 {
		t.Fatal(p)
	}
	h.record(53, 0)
	c := h.idleRuns()[0].Cells[0]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: "0", Cell: c.ID, Revision: c.Revision, Spool: new(2)}, h.inv))
	if h.view("").Tools[0].Spool != 0 {
		t.Fatal("editing between-print usage assigned an empty tool")
	}
	h.inv.derived[galaxy] = 3
	v.tag, v.material = galaxy, new("PLA")
	h.record(72, 0)
	h.take(0, 0)
	if r := h.idleRuns(); len(r) != 3 || r[0].Cells[0].Spool != 3 || r[1].Cells[0].Spool != 2 || r[2].Cells[0].Spool != 1 {
		t.Fatalf("a late tag overrode an explicit correction: %+v", r)
	}
}

func TestTaggedUnloadWithoutMovement(t *testing.T) {
	h := start(t)
	h.inv.derived[galaxy] = 1
	v := &h.s.tools[0]
	v.tag, v.material = galaxy, new("PLA")
	h.record(0, 0)
	v.material = new("")
	h.record(0, 0)
	h.record(0, 0)
	h.reopen()
	if p := h.view("").Tools[0]; p.Spool != 0 || p.Tag != "" || p.Source != "" || len(h.idleRuns()) != 0 {
		t.Fatalf("stale tag or zero-length entry after unload: %+v", p)
	}
	h.take(0, 0)
}
