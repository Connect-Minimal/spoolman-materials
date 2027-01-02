package materials

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

type selection struct {
	Tool     string `json:"tool"`
	Cell     string `json:"cell"`
	Revision string `json:"revision"`
	Spool    *int   `json:"spool"`
	Next     bool   `json:"next"`
	Loading  bool   `json:"loading"`
}

var errStale = errors.New("selection changed")

func (l *ledger) selectSpool(ctx context.Context, device string, in selection, i inventory) error {
	if in.Spool == nil || *in.Spool != 0 && !i.available(*in.Spool) || in.Revision == "" || in.Tool == "" {
		return errStale
	}
	return l.transact(ctx, func(tx *sql.Tx) error {
		r, err := l.current(tx, device)
		if err != nil {
			return err
		}
		ps, err := l.positions(tx, device)
		if err != nil {
			return err
		}
		p, found := ps[in.Tool]
		if in.Loading {
			// Acceptance is not a completed load. Keep the choice through a
			// page reload, then wait for evidence from the tool or its tag.
			if !found || in.Cell != "" || in.Next || *in.Spool == 0 || p.Revision != in.Revision || r.Printing {
				return errStale
			}
			p.Loading, p.deadline, p.sawEmpty = *in.Spool, time.Now().Add(10*time.Minute).UnixMilli(), p.empty
			p.Revision = uuid.NewString()
			return l.savePosition(tx, device, p)
		}
		if in.Cell != "" {
			if in.Next {
				return errStale
			}
			var runID, revision string
			var section, spool int
			err = tx.QueryRow(`SELECT c.run,c.section,c.revision,c.spool FROM usage_cells c JOIN runs r ON r.id=c.run
    WHERE r.scope=$1 AND r.device=$2 AND c.id=$3 AND c.tool=$4`, l.scope, device, in.Cell, in.Tool).
				Scan(&runID, &section, &revision, &spool)
			if err != nil || revision != in.Revision {
				return errStale
			}
			if spool == *in.Spool {
				return nil
			}
			if !r.Printing && p.idle.run == runID {
				// A correction to a purge never changes the spool currently loaded.
				// Detach just this tool so neither a late tag nor more extrusion
				// can overwrite the correction.
				p.idle = idleBatch{}
				if err = l.savePosition(tx, device, p); err != nil {
					return err
				}
			}
			if !found || !r.Printing || r.ID != runID || section != r.Section {
				_, err = tx.Exec("UPDATE usage_cells SET spool=$1,revision=$2 WHERE id=$3", *in.Spool, uuid.NewString(), in.Cell)
				return err
			}
		} else if !found || in.Revision != p.Revision {
			return errStale
		}
		// A staged load above is only intent. Historical cells remain editable,
		// but nothing can be assigned as loaded while the tool is empty.
		if p.empty {
			return errStale
		}
		if p.waiting() && (in.Next || *in.Spool == 0) {
			return errStale
		}
		if p.Spool == *in.Spool && !in.Next && p.Loading == 0 {
			return nil
		}
		incoming := !r.Printing && !p.waiting() && p.Spool == 0 && *in.Spool != 0 &&
			p.idle.incoming && !p.idle.expired(time.Now().UnixMilli())
		p.clearLoad()
		if p.waiting() {
			if err := resolveSwap(tx, p, *in.Spool); err != nil {
				return err
			}
			p.Previous = 0
			if p.Tag != "" && p.Tag != p.swapTag || p.swapRun != r.ID {
				p.clearSwap()
			}
		} else if in.Next {
			p.clearSwap()
		}
		p.Spool, p.Source, p.Revision = *in.Spool, "manual", uuid.NewString()
		if !r.Printing {
			if !incoming {
				p.idle = idleBatch{}
			} else if p.idle.run != "" {
				if err = reassign(tx, p.idle.target(), p); err != nil {
					return err
				}
			}
		} else if in.Next {
			r.Section++
			if err = l.saveRun(tx, device, r); err != nil {
				return err
			}
			for tool, other := range ps {
				if tool != p.Tool {
					other.Revision = uuid.NewString()
					if err = l.savePosition(tx, device, other); err != nil {
						return err
					}
				}
			}
		} else if err = reassign(tx, r, p); err != nil {
			return err
		}
		return l.savePosition(tx, device, p)
	})
}

type cell struct {
	ID           string `json:"id"`
	Tool         string `json:"tool"`
	Section      int    `json:"section"`
	Spool        int    `json:"spool"`
	Revision     string `json:"revision"`
	Measured     int64  `json:"um"`
	Applied      int64  `json:"applied"`
	Charged      int    `json:"charged"`
	PendingSpool int    `json:"pendingSpool"`
	Pending      int64  `json:"pending"`
	Attempt      string `json:"attempt,omitempty"`
	Sending      bool   `json:"sending,omitempty"`
	SlowWrite    bool   `json:"slowWrite,omitempty"`
}

type transfer struct {
	id, attempt string
	spool       int
	amount      int64
}

// Persist intent before each non-idempotent write. The destination can
// change again while a request is outstanding. Accounting always follows
// what actually succeeded, then reconciles against the newest selection.
func (l *ledger) claim(ctx context.Context) (transfer, error) {
	var t transfer
	if !l.live {
		return t, nil
	}
	err := l.transact(ctx, func(tx *sql.Tx) error {
		if l.sending != "" {
			return nil
		}
		var c cell
		err := tx.QueryRow(`SELECT c.id,c.spool,c.measured,c.charged,c.applied FROM usage_cells c
   JOIN runs r ON r.id=c.run WHERE r.scope=$1 AND pending=0 AND
   (charged<>spool OR (spool<>0 AND measured<>applied))
   ORDER BY r.started,c.section,c.tool LIMIT 1`, l.scope).Scan(&c.ID, &c.Spool, &c.Measured, &c.Charged, &c.Applied)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		t = transfer{c.ID, uuid.NewString(), c.Spool, c.Measured - c.Applied}
		if c.Charged != 0 && c.Charged != c.Spool {
			t.spool, t.amount = c.Charged, -c.Applied
		}
		_, err = tx.Exec("UPDATE usage_cells SET pending=$1,attempt=$2,pending_spool=$3 WHERE id=$4", t.amount, t.attempt, t.spool, t.id)
		if err == nil {
			l.sending = t.attempt
		}
		return err
	})
	if err != nil {
		l.stopSending(t.attempt)
	}
	return t, err
}

func (l *ledger) stopSending(attempt string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sending == attempt {
		l.sending = ""
		l.slowWrite = false
	}
}

func (l *ledger) settle(ctx context.Context, device, attempt string, applied bool) error {
	return l.transact(ctx, func(tx *sql.Tx) error {
		if attempt == "" || device != "" && l.sending == attempt {
			return errStale
		}
		var id string
		var pending, amount int64
		var charged, spool int
		err := tx.QueryRow(`SELECT c.id,pending,applied,charged,pending_spool FROM usage_cells c JOIN runs r ON r.id=c.run
   WHERE r.scope=$1 AND attempt=$2 AND ($3='' OR r.device=$3) AND pending<>0`, l.scope, attempt, device).
			Scan(&id, &pending, &amount, &charged, &spool)
		if err != nil {
			return errStale
		}
		if applied {
			amount += pending
			if amount == 0 {
				charged = 0
			} else if charged == 0 {
				charged = spool
			}
		}
		_, err = tx.Exec(`UPDATE usage_cells SET pending=0,pending_spool=0,attempt='',applied=$1,charged=$2 WHERE id=$3`, amount, charged, id)
		return err
	})
}

func (l *ledger) flush(ctx context.Context, s *spoolman, notify func()) (bool, error) {
	t, err := l.claim(ctx)
	if err != nil || t.id == "" {
		return false, err
	}
	defer l.stopSending(t.attempt)
	// Time the request itself, excluding the wait for the next batch.
	// Wake idle views only if this attempt is still in flight.
	timer := time.AfterFunc(2*time.Second, func() {
		l.mu.Lock()
		if l.sending != t.attempt {
			l.mu.Unlock()
			return
		}
		l.slowWrite = true
		l.mu.Unlock()
		notify()
	})
	err = s.use(ctx, t.spool, t.amount)
	timer.Stop()
	if err != nil {
		return true, err
	}
	return true, l.settle(ctx, "", t.attempt, true)
}
