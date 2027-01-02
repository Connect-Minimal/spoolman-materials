package materials

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/prusa3d/prusa-connect/sdk/moduledb"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
	_ "modernc.org/sqlite"
)

//go:embed migrations/*/*.sql
var migrations embed.FS

type ledger struct {
	db        *sql.DB
	scope     string
	live      bool
	mu        sync.Mutex
	sending   string
	slowWrite bool
}

func open(ctx context.Context, grant wirerpc.DatabaseGrant, account string, live bool) (*ledger, *wirerpc.DatabaseState, error) {
	db, report, err := moduledb.Open(ctx, grant, moduledb.Schema{Migrations: migrations})
	if err != nil {
		return nil, nil, err
	}
	scope := account
	if !live {
		scope += "/preview"
	}
	// Never catch up extrusion from a different inventory or a preview session.
	if _, err = db.ExecContext(ctx, "UPDATE positions SET baseline=-1,idle_run='',idle_at=0,idle_phase='',incoming=FALSE WHERE scope<>$1 AND baseline>=0", scope); err != nil {
		db.Close()
		return nil, nil, err
	}
	return &ledger{db: db, scope: scope, live: live}, report.State(), nil
}

func (l *ledger) transact(ctx context.Context, f func(*sql.Tx) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type position struct {
	Tool             string  `json:"tool"`
	Spool            int     `json:"spool"`
	Tag              string  `json:"tag,omitempty"`
	Source           string  `json:"source,omitempty"`
	Revision         string  `json:"revision"`
	Loading          int     `json:"loading,omitempty"`
	Confirm          bool    `json:"confirm,omitempty"`
	Previous         int     `json:"previous,omitempty"`
	Active           bool    `json:"active,omitempty"`
	Feeder           string  `json:"feeder,omitempty"`
	Nozzle           float64 `json:"nozzle,omitempty"`
	Reported         *string `json:"reported,omitempty"`
	swapRun, swapTag string
	swapSection      int
	material         string
	empty            bool
	idle             idleBatch
	deadline         int64
	sawEmpty         bool // First unload during a staged load or an in-print swap.
	epoch, baseline  int64
}

func (p *position) clearLoad() { p.Loading, p.deadline, p.sawEmpty = 0, 0, false }

type run struct {
	ID              string `json:"id"`
	Job             string `json:"job,omitempty"`
	Name            string `json:"name"`
	Started         int64  `json:"started"`
	Observed        int64  `json:"observed"`
	Section         int    `json:"section"`
	Printing        bool   `json:"printing"`
	Cells           []cell `json:"cells"`
	machine, prompt string
}

func (l *ledger) current(tx *sql.Tx, device string) (run, error) {
	var r run
	err := tx.QueryRow(`SELECT r.id,job,machine,name,started,observed,section,prompt,printing
 FROM printers p JOIN runs r ON r.id=p.run WHERE p.scope=$1 AND p.device=$2`, l.scope, device).
		Scan(&r.ID, &r.Job, &r.machine, &r.Name, &r.Started, &r.Observed, &r.Section, &r.prompt, &r.Printing)
	if errors.Is(err, sql.ErrNoRows) {
		return run{}, nil
	}
	return r, err
}

func (l *ledger) saveRun(tx *sql.Tx, device string, r run) error {
	_, err := tx.Exec(`INSERT INTO runs (id,scope,device,job,machine,name,started,observed,section,prompt,printing)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
 ON CONFLICT(id) DO UPDATE SET job=excluded.job,name=excluded.name,started=excluded.started,observed=excluded.observed,
 section=excluded.section,prompt=excluded.prompt,machine=excluded.machine`,
		r.ID, l.scope, device, r.Job, r.machine, r.Name, r.Started, r.Observed, r.Section, r.prompt, r.Printing)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO printers (scope,device,run) VALUES($1,$2,$3)
 ON CONFLICT(scope,device) DO UPDATE SET run=excluded.run WHERE printers.run<>excluded.run`, l.scope, device, r.ID)
	return err
}

func (l *ledger) positions(tx *sql.Tx, device string) (map[string]position, error) {
	rows, err := tx.Query(`SELECT tool,spool,epoch,baseline,tag,source,revision,material,loading,deadline,saw_empty,
 swap_run,swap_section,swap_tag,previous_spool,reported_empty,idle_run,idle_at,idle_phase,incoming
 FROM positions WHERE scope=$1 AND device=$2`, l.scope, device)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]position{}
	for rows.Next() {
		var p position
		if err = rows.Scan(&p.Tool, &p.Spool, &p.epoch, &p.baseline, &p.Tag, &p.Source, &p.Revision, &p.material, &p.Loading, &p.deadline, &p.sawEmpty,
			&p.swapRun, &p.swapSection, &p.swapTag, &p.Previous, &p.empty, &p.idle.run, &p.idle.at, &p.idle.phase, &p.idle.incoming); err != nil {
			return nil, err
		}
		out[p.Tool] = p
	}
	return out, rows.Err()
}

func (l *ledger) savePosition(tx *sql.Tx, device string, p position) error {
	_, err := tx.Exec(`INSERT INTO positions (scope,device,tool,spool,epoch,baseline,tag,source,revision,material,loading,deadline,saw_empty,
 swap_run,swap_section,swap_tag,previous_spool,reported_empty,idle_run,idle_at,idle_phase,incoming)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)
 ON CONFLICT(scope,device,tool) DO UPDATE SET spool=excluded.spool,epoch=excluded.epoch,
 baseline=excluded.baseline,tag=excluded.tag,source=excluded.source,revision=excluded.revision,
 material=excluded.material,loading=excluded.loading,deadline=excluded.deadline,saw_empty=excluded.saw_empty,
 swap_run=excluded.swap_run,swap_section=excluded.swap_section,swap_tag=excluded.swap_tag,previous_spool=excluded.previous_spool,
 reported_empty=excluded.reported_empty,idle_run=excluded.idle_run,idle_at=excluded.idle_at,idle_phase=excluded.idle_phase,incoming=excluded.incoming`,
		l.scope, device, p.Tool, p.Spool, p.epoch, p.baseline, p.Tag, p.Source, p.Revision, p.material, p.Loading, p.deadline, p.sawEmpty,
		p.swapRun, p.swapSection, p.swapTag, p.Previous, p.empty, p.idle.run, p.idle.at, p.idle.phase, p.idle.incoming)
	return err
}

func measure(tx *sql.Tx, r run, p position, um int64) error {
	_, err := tx.Exec(`INSERT INTO usage_cells (id,run,tool,section,measured,spool,revision)
 VALUES ($1,$2,$3,$4,$5,$6,$7)
 ON CONFLICT(run,tool,section) DO UPDATE SET measured=usage_cells.measured+excluded.measured`,
		uuid.NewString(), r.ID, p.Tool, r.Section, um, p.Spool, uuid.NewString())
	return err
}

func reassign(tx *sql.Tx, r run, p position) error {
	_, err := tx.Exec(`UPDATE usage_cells SET spool=$1,revision=$2 WHERE run=$3 AND tool=$4 AND section=$5 AND spool<>$1`,
		p.Spool, uuid.NewString(), r.ID, p.Tool, r.Section)
	return err
}

type reading struct {
	tool, tag string
	active    bool
	material  *string
	epoch, um int64
	valid     bool
}

func (v reading) reportsEmpty(old position) bool {
	if v.material == nil {
		return old.empty
	}
	return *v.material == ""
}

func (v reading) unloaded(old position) bool {
	return !old.empty && v.reportsEmpty(old) && (old.material != "" || old.Spool != 0 || old.Tag != "" || old.waiting())
}

func (v reading) delta(p position) int64 {
	if v.valid && p.baseline >= 0 && p.epoch == v.epoch && v.um > p.baseline {
		return v.um - p.baseline
	}
	return 0
}

func (p *position) advance(v reading) {
	if v.valid && (p.epoch != v.epoch || v.um >= p.baseline) {
		p.epoch, p.baseline = v.epoch, v.um
	}
}

func (p position) assignmentChanged(old position) bool {
	return p.Revision == "" || p.Spool != old.Spool || p.Tag != old.Tag || p.Source != old.Source ||
		p.empty != old.empty || p.Loading != old.Loading || p.swapRun != old.swapRun
}

func (p position) matchTag(tag string, i inventory) bool {
	// Keep manual overrides until a different tag is seen. Preserve a
	// previous native match until the initial inventory fetch completes.
	return tag != p.Tag || tag != "" && p.Source != "manual" && (i.Spools != nil || p.Source != "uid")
}

type sample struct {
	state                              string
	device, job, machine, name, prompt string
	printing                           bool
	at                                 int64
	tools                              []reading
	lastJob, lastMachine               string
	lastStarted, ended                 int64
}

const idleGap = int64(5 * time.Minute / time.Millisecond)

// The printer, its section boundary and all counter baselines move in one
// transaction. A section belongs to the whole print, including idle tools.
func (l *ledger) observe(ctx context.Context, s sample, i inventory) (bool, error) {
	changed := false
	err := l.transact(ctx, func(tx *sql.Tx) error {
		prev, err := l.current(tx, s.device)
		if err != nil {
			return err
		}
		ps, err := l.positions(tx, s.device)
		if err != nil {
			return err
		}
		newRun := prev.Printing != s.printing || s.printing && (prev.Job != "" && s.job != "" && prev.Job != s.job ||
			prev.machine != "" && s.machine != "" && prev.machine != s.machine && (prev.Job == "" || prev.Job != s.job))
		// PCL can publish the final job record after telemetry has already
		// moved on to idle usage or another print.
		linked, err := l.linkFinishedJob(tx, s, prev, newRun)
		if err != nil {
			return err
		}
		if !s.printing {
			changed, err = l.observeIdle(tx, prev, ps, s, i)
			changed = changed || linked
			return err
		}

		r := prev
		if newRun {
			r = run{ID: uuid.NewString(), Printing: true, Started: s.at, Observed: s.at, Section: 1}
			// Keep an unresolved replacement unassigned, but don't let a
			// choice in the new job reach back into the finished print.
			// Reset even slots missing from the first telemetry sample.
			for _, p := range ps {
				if p.idle == (idleBatch{}) && !p.waiting() {
					continue
				}
				p.idle = idleBatch{}
				if p.waiting() {
					p.swapRun, p.swapSection = r.ID, r.Section
					p.Revision = uuid.NewString()
				}
				if err = l.savePosition(tx, s.device, p); err != nil {
					return err
				}
				ps[p.Tool] = p
			}
		}
		if s.job != "" {
			r.Job = s.job
		}
		if s.machine != "" {
			r.machine = s.machine
		}
		if s.name != "" {
			r.Name = s.name
		}
		// Buddy changes the dialog ID many times during one 829 exchange.
		// Remember the first prompt across samples and restarts until the
		// printer actually resumes, even if the dialog briefly disappears.
		replacing := map[string]bool{}
		if s.prompt != "" && r.prompt == "" {
			r.prompt = s.prompt
			replacing = affectedTools(s.tools, ps)
		} else if s.prompt == "" && s.state == "PRINTING" {
			r.prompt = ""
		}
		tagChange := false
		matched := map[string]position{}
		deltas := map[string]int64{}
		for _, v := range s.tools {
			p, ok := ps[v.tool]
			// Either the replacement dialog or the empty transition may be
			// observed first. They describe one swap for this tool.
			if !newRun && r.prompt == "" && v.unloaded(p) && !p.waiting() {
				replacing[v.tool] = true
			}
			if p.empty && p.waiting() && p.swapRun == r.ID {
				delete(replacing, v.tool)
			}
			swap := replacing[v.tool] || p.waiting() || p.swapRun == r.ID || v.reportsEmpty(p)
			if !swap && p.matchTag(v.tag, i) {
				id, source := i.resolve(v.tag)
				matched[v.tool] = position{Spool: id, Source: source}
				// A deleted, archived or remapped tag must not keep debiting
				// a stale cell. Preserve the original section for review.
				if p.Spool != 0 && p.Spool != id {
					tagChange = true
				}
			}
			if !ok {
				continue
			}
			if !swap && p.Tag != v.tag && (p.Tag != "" || p.Spool > 0) {
				tagChange = true
			}
			if delta := v.delta(p); delta > 0 {
				deltas[v.tool] = delta
			}
		}
		// A new tag during a Replace filament dialog belongs to the section
		// that dialog already opened. The old and new sections share a sample.
		split := !newRun && (len(replacing) > 0 || tagChange && r.prompt == "")
		if len(deltas) > 0 {
			r.Observed = s.at
		}
		if split {
			r.Section++
		}
		changed = newRun || split || r.Job != prev.Job || r.Name != prev.Name || len(deltas) > 0 || r.prompt != prev.prompt
		if changed {
			if err = l.saveRun(tx, s.device, r); err != nil {
				return err
			}
		}
		changed = changed || linked
		for _, v := range s.tools {
			old, ok := ps[v.tool]
			p := old
			if !ok {
				p = position{Tool: v.tool, baseline: -1}
			}
			p.advance(v)
			if p.Loading != 0 && p.swapRun != r.ID {
				p.clearLoad()
			}
			if replacing[v.tool] {
				p.startSwap(r)
			} else if p.swapRun != r.ID && !p.waiting() {
				p.clearSwap()
			}
			if v.reportsEmpty(p) {
				// An operator can choose a replacement before the unload.
				// Stage it until the tool actually reports material again.
				if r.prompt != "" && p.swapRun == r.ID && p.Source == "manual" {
					p.Loading = p.Spool
				}
				p.Spool, p.Source, p.Tag = 0, "", ""
				if p.waiting() {
					p.sawEmpty = true
				}
			} else if p.swapRun != "" {
				if p.Loading != 0 {
					p.Spool, p.Source = p.Loading, "manual"
					p.clearLoad()
				}
				p.readSwap(v.tag, i)
			} else if m, ok := matched[v.tool]; ok {
				p.Tag, p.Spool, p.Source = v.tag, m.Spool, m.Source
			}
			if v.material != nil {
				p.material, p.empty = *v.material, *v.material == ""
			}
			assignmentChanged := p.assignmentChanged(old)
			if assignmentChanged || newRun || split {
				changed = true
				p.Revision = uuid.NewString()
			}
			if p != old {
				if err = l.savePosition(tx, s.device, p); err != nil {
					return err
				}
			}
			// While waiting for a tag match, retain the unassigned measurements.
			if !p.empty && !old.waiting() && !split && !newRun && assignmentChanged && (r.prompt != "" || old.Spool == 0 && p.Spool != 0) {
				if err = reassign(tx, r, p); err != nil {
					return err
				}
			}
			if um := deltas[v.tool]; um > 0 {
				target, who := r, p
				if split {
					target, who = prev, old
				}
				if err = measure(tx, target, who, um); err != nil {
					return err
				}
			}
			if r.prompt != "" && old.waiting() && old.swapRun == r.ID && old.swapSection == prev.Section &&
				!old.sawEmpty && v.unloaded(old) && !replacing[v.tool] {
				if err := finishUnload(tx, old); err != nil {
					return err
				}
			}
			if old.waiting() && !replacing[v.tool] && p.Spool != 0 && old.swapRun == r.ID {
				if err := resolveSwap(tx, old, p.Spool); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return changed, err
}
