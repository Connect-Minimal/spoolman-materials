package materials

import (
	"database/sql"
	"errors"

	"github.com/google/uuid"
)

// A printer may leave its last tag visible during a filament change. Separate
// what it reported from what can be charged, even if that report disappears
// and comes back before the new spool is read.
func (p position) waiting() bool { return p.swapRun != "" && p.Source != "manual" }

func (p *position) clearSwap() {
	p.swapRun, p.swapSection, p.swapTag, p.Previous = "", 0, "", 0
}

func (p *position) startSwap(r run) {
	p.swapRun, p.swapSection, p.swapTag, p.Previous = r.ID, r.Section, p.Tag, p.Spool
	p.Source, p.Spool = "", 0
	p.clearLoad()
}

// The first explicit empty reading fixes the boundary between unload and
// reload. Move only untouched, uncharged usage through this sample. A
// correction to the outgoing cell still governs its final increment.
func finishUnload(tx *sql.Tx, p position) error {
	if p.swapSection <= 1 {
		return nil
	}
	var um int64
	err := tx.QueryRow(`DELETE FROM usage_cells
  WHERE run=$1 AND tool=$2 AND section=$3 AND spool=0 AND charged=0 AND applied=0 AND pending=0
  RETURNING measured`, p.swapRun, p.Tool, p.swapSection).Scan(&um)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	p.Spool = p.Previous
	return measure(tx, run{ID: p.swapRun, Section: p.swapSection - 1}, p, um)
}

// The first different tag belongs to this replacement even when it arrives
// after the dialog closes. A human confirmation wins over a delayed reading.
func (p *position) readSwap(tag string, stock inventory) {
	p.Tag = tag
	if tag == "" || tag == p.swapTag {
		if p.waiting() {
			p.Source = ""
		}
		return
	}
	if p.waiting() {
		p.Spool, p.Source = stock.resolve(tag)
		if p.Spool == 0 {
			return
		}
	}
	p.clearSwap()
}

// Another tool may have opened a section in the meantime. Fill only the
// still-unassigned cells for this tool, preserving any explicit edits.
func resolveSwap(tx *sql.Tx, pending position, spool int) error {
	_, err := tx.Exec(`UPDATE usage_cells SET spool=$1,revision=$2
  WHERE run=$3 AND section >= $4 AND tool=$5 AND spool=0`, spool, uuid.NewString(), pending.swapRun, pending.swapSection, pending.Tool)
	return err
}

// Prefer the printer's active position. A single moving meter is secondary
// evidence. When neither identifies the tool, don't charge a guessed spool.
func affectedTools(tools []reading, ps map[string]position) map[string]bool {
	active := make(map[string]bool)
	moved := make(map[string]bool)
	for _, v := range tools {
		if v.active {
			active[v.tool] = true
		}
		if p, ok := ps[v.tool]; ok && v.delta(p) > 0 {
			moved[v.tool] = true
		}
	}
	if len(active) > 0 {
		return active
	}
	if len(moved) == 1 {
		return moved
	}
	for _, v := range tools {
		active[v.tool] = true
	}
	return active
}
