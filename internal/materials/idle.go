package materials

import (
	"database/sql"
	"strings"

	"github.com/google/uuid"
)

// An idle run may contain several tools that started together. Each position
// independently decides whether its next movement still belongs to that run.
type idleBatch struct {
	run      string
	at       int64
	phase    string
	incoming bool
}

const (
	batchBusy = "busy"
	batchDone = "done"
)

func (b idleBatch) expired(now int64) bool {
	return b.at != 0 && now-b.at >= idleGap
}

func (b idleBatch) target() run { return run{ID: b.run, Section: 1} }

// NoMaterial is an explicit printer reading. Omission, command acceptance
// and a disappearing tag alone do not establish an unload.
func (p *position) idleIdentity(v reading, at int64, stock inventory) {
	previous := p.material
	previousTag := p.Tag
	if v.material != nil {
		p.material, p.empty = *v.material, *v.material == ""
	}
	if p.Loading != 0 && at >= p.deadline {
		p.clearLoad()
	}
	if p.empty {
		if p.Loading != 0 {
			p.sawEmpty = true
		}
		p.clearSwap()
		p.Spool, p.Source, p.Tag = 0, "", ""
		return
	}
	if p.waiting() {
		p.readSwap(v.tag, stock)
		return
	}
	p.clearSwap()
	changedMaterial := previous != "" && previous != p.material
	if changedMaterial && v.tag == "" {
		p.Spool, p.Source = 0, ""
	}
	switch {
	case v.tag != "" && p.Tag == "" && p.Source == "manual" && p.idle.incoming:
		// An explicit choice for this load wins over a late reader.
		p.Tag = v.tag
	case p.matchTag(v.tag, stock):
		p.Tag = v.tag
		p.Spool, p.Source = stock.resolve(v.tag)
	}
	if p.Loading != 0 {
		if v.tag != "" && v.tag != previousTag {
			p.clearLoad()
		} else if v.tag == "" && v.material != nil && (p.sawEmpty || changedMaterial) && stock.available(p.Loading) &&
			strings.EqualFold(p.material, stock.Spools[p.Loading].Material) {
			p.Spool, p.Source = p.Loading, "manual"
			p.clearLoad()
		}
	}
}

func (l *ledger) observeIdle(tx *sql.Tx, prev run, ps map[string]position, s sample, stock inventory) (bool, error) {
	changed := prev.Printing
	if prev.Printing {
		// Close the print even if none of the counters moved. Empty runs
		// never appear in between-print history.
		if err := l.saveRun(tx, s.device, run{ID: uuid.NewString(), Started: s.at, Observed: s.at, Section: 1}); err != nil {
			return false, err
		}
	}
	var started string
	for _, v := range s.tools {
		old, ok := ps[v.tool]
		p := old
		if !ok {
			p = position{Tool: v.tool, baseline: -1}
		}
		delta := v.delta(p)
		reset := v.valid && (p.epoch != v.epoch || p.baseline < 0)
		p.advance(v)
		if reset || p.idle.expired(s.at) || p.idle.phase == batchDone && delta > 0 {
			p.idle = idleBatch{}
		}
		unloaded := v.unloaded(old)
		p.idleIdentity(v, s.at, stock)
		if prev.Printing && delta > 0 {
			// The settlement sample still belongs to the finishing print.
			if err := measure(tx, prev, old, delta); err != nil {
				return false, err
			}
			delta = 0
		}
		if old.waiting() && p.Source == "uid" {
			if err := resolveSwap(tx, old, p.Spool); err != nil {
				return false, err
			}
		}
		if !unloaded && (old.Spool != 0 && p.Spool != old.Spool || old.Tag != "" && p.Tag != old.Tag) {
			p.idle = idleBatch{}
		}
		if !unloaded && (old.empty || p.empty || p.Spool == 0 && s.state == "BUSY" && delta > 0) {
			p.idle.incoming = true
			if p.idle.run == "" && !p.empty {
				p.idle.at = s.at
			}
		}
		// On a CORE One, the first feed can precede both material and UUID.
		// Assign the whole open cell before adding the current increment.
		if p.idle.run != "" && old.Spool == 0 && p.Spool != 0 {
			if err := reassign(tx, p.idle.target(), p); err != nil {
				return false, err
			}
		}
		if delta > 0 {
			if p.idle.run == "" {
				if started == "" {
					started = uuid.NewString()
					if err := l.saveRun(tx, s.device, run{ID: started, Started: s.at, Observed: s.at, Section: 1}); err != nil {
						return false, err
					}
				}
				p.idle.run = started
			} else if _, err := tx.Exec("UPDATE runs SET observed=$1 WHERE id=$2", s.at, p.idle.run); err != nil {
				return false, err
			}
			p.idle.at = s.at
			who := p
			if unloaded {
				// A movement on the empty transition finishes the old spool.
				who = old
			}
			if err := measure(tx, p.idle.target(), who, delta); err != nil {
				return false, err
			}
			changed = true
		}
		switch {
		case unloaded:
			p.idle = idleBatch{}
		case s.state == "BUSY" && delta > 0:
			p.idle.phase = batchBusy
		case s.state == "IDLE" && p.idle.phase == batchBusy:
			// A late identification can still fill this batch, but subsequent
			// movements start a new operation.
			p.idle.phase = batchDone
		}
		if prev.Printing || p.assignmentChanged(old) {
			p.Revision = uuid.NewString()
			changed = true
		}
		if p != old {
			if err := l.savePosition(tx, s.device, p); err != nil {
				return false, err
			}
		}
	}
	return changed, nil
}
