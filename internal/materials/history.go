package materials

import (
	"context"
	"database/sql"
	"slices"
)

type printer struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Current string     `json:"current"`
	Tools   []position `json:"tools"`
	Runs    []run      `json:"runs"`
	More    bool       `json:"more,omitempty"`
}

// A machine can reuse job numbers. Only consider the most recent print
// overlapping PCL's time window, and never change the current run pointer.
func (l *ledger) linkFinishedJob(tx *sql.Tx, s sample, prev run, newRun bool) (bool, error) {
	if s.lastJob == "" || s.lastMachine == "" || s.ended == 0 {
		return false, nil
	}
	var active string
	if prev.Printing && !newRun {
		active = prev.ID
	}
	result, err := tx.Exec(`UPDATE runs SET job=$1 WHERE id=(
   SELECT id FROM runs WHERE scope=$2 AND device=$3 AND printing AND started<=$4
   ORDER BY started DESC,id DESC LIMIT 1
 ) AND job='' AND machine=$5 AND observed>=$6 AND id<>$7`,
		s.lastJob, l.scope, s.device, s.ended, s.lastMachine, s.lastStarted, active)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n != 0, err
}

func (l *ledger) read(ctx context.Context, device, job string, limit int, visible map[string]bool) (printer, error) {
	return l.page(ctx, device, job, limit, visible, "", "")
}

func (l *ledger) page(ctx context.Context, device, job string, limit int, visible map[string]bool, filter, before string) (printer, error) {
	d := printer{ID: device, Tools: []position{}, Runs: []run{}}
	err := l.transact(ctx, func(tx *sql.Tx) error {
		current, err := l.current(tx, device)
		if err != nil {
			return err
		}
		d.Current = current.ID
		ps, err := l.positions(tx, device)
		if err != nil {
			return err
		}
		for _, p := range ps {
			if visible[p.Tool] {
				p.Confirm = p.waiting() && !p.empty
				d.Tools = append(d.Tools, p)
			}
		}
		slices.SortFunc(d.Tools, func(a, b position) int {
			return naturalToolOrder(a.Tool, b.Tool)
		})
		// A cursor names the last whole run on a page. New prints
		// cannot push older activity off the next page.
		rows, err := tx.Query(`WITH selected AS (
   SELECT * FROM runs r WHERE scope=$1 AND device=$2 AND ($3='' OR job=$3)
   AND (id=$4 AND printing AND $6='' OR EXISTS (SELECT 1 FROM usage_cells WHERE run=r.id))
   AND ($6='' OR ($6='idle' AND NOT printing) OR ($6='review' AND
    EXISTS (SELECT 1 FROM usage_cells WHERE run=r.id AND (spool=0 OR pending<>0))))
   AND ($7='' OR (started,id)<(SELECT started,id FROM runs WHERE id=$7 AND scope=$1 AND device=$2))
   ORDER BY started DESC,id DESC LIMIT $5
  )
  SELECT r.id,r.job,r.name,r.started,r.observed,r.section,r.printing,
   COALESCE(c.id,''),COALESCE(c.tool,''),COALESCE(c.section,0),COALESCE(c.spool,0),
   COALESCE(c.revision,''),COALESCE(measured,0),COALESCE(applied,0),COALESCE(charged,0),
   COALESCE(pending,0),COALESCE(pending_spool,0),COALESCE(attempt,'')
   FROM selected r LEFT JOIN usage_cells c ON c.run=r.id
   ORDER BY r.started DESC,r.id DESC,c.section,c.tool`, l.scope, device, job, d.Current, limit+1, filter, before)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r run
			var c cell
			if err = rows.Scan(&r.ID, &r.Job, &r.Name, &r.Started, &r.Observed, &r.Section, &r.Printing,
				&c.ID, &c.Tool, &c.Section, &c.Spool, &c.Revision, &c.Measured, &c.Applied, &c.Charged, &c.Pending, &c.PendingSpool, &c.Attempt); err != nil {
				return err
			}
			if len(d.Runs) == 0 || d.Runs[len(d.Runs)-1].ID != r.ID {
				if len(d.Runs) == limit {
					d.More = true
					break
				}
				r.Cells = []cell{}
				d.Runs = append(d.Runs, r)
			}
			if c.ID != "" {
				c.Sending = c.Attempt != "" && c.Attempt == l.sending
				c.SlowWrite = c.Sending && l.slowWrite
				last := &d.Runs[len(d.Runs)-1]
				last.Cells = append(last.Cells, c)
			}
		}
		return rows.Err()
	})
	return d, err
}
