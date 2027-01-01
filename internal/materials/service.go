package materials

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

type fleet interface {
	List(context.Context, deviceapi.ListParams) (deviceapi.Page, error)
	Get(context.Context, deviceapi.GetParams) (deviceapi.Device, error)
	Jobs(context.Context, deviceapi.JobsParams) (deviceapi.Jobs, error)
}
type service struct {
	devices                  fleet
	access                   accessapi.Access
	remote                   *spoolman
	millimeters              bool
	ledger                   *ledger
	mu                       sync.RWMutex
	inventory                inventory
	offline                  bool
	sampling                 sync.Mutex
	notify, rescan, flushNow chan struct{}
}

func (a *service) signal() {
	select {
	case a.notify <- struct{}{}:
	default:
	}
}
func (a *service) stock() (inventory, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.inventory, a.offline
}

func (a *service) printers(ctx context.Context, who string) ([]deviceapi.Device, error) {
	params := deviceapi.ListParams{Principal: who, Limit: deviceapi.DefaultPageLimit}
	var out []deviceapi.Device
	for {
		page, err := a.devices.List(ctx, params)
		if err != nil {
			return nil, err
		}
		for _, d := range page.Items {
			if !d.Retired && d.Kind == "printer" {
				out = append(out, d)
			}
		}
		params.Offset += len(page.Items)
		if len(page.Items) == 0 || params.Offset >= page.Total {
			return out, nil
		}
	}
}

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func reject(w http.ResponseWriter, status int, code string) {
	respond(w, status, map[string]any{"status": status, "title": http.StatusText(status), "code": code})
}

func valid(r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4096))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}

func (a *service) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /materials", a.read)
	mux.HandleFunc("GET /printers/{id}/activity", a.activity)
	mux.HandleFunc("GET /jobs/{job}", a.read)
	mux.HandleFunc("PUT /printers/{id}/selection", a.change)
	mux.HandleFunc("POST /printers/{id}/review", a.review)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if routesapi.PrincipalOf(r) == "" {
			reject(w, 403, "denied")
			return
		}
		if a.remote == nil {
			reject(w, 503, "setup")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *service) read(w http.ResponseWriter, r *http.Request) {
	devices, err := a.printers(r.Context(), routesapi.PrincipalOf(r))
	if err != nil {
		reject(w, 503, "fleet")
		return
	}
	inv, offline := a.stock()
	out := map[string]printer{}
	job := r.PathValue("job")
	for _, d := range devices {
		tree := connectorapi.ReadTools(d.State)
		visible := map[string]bool{}
		for _, t := range readings(tree) {
			visible[t.tool] = true
		}
		p, err := a.ledger.read(r.Context(), d.ID, job, 10, visible)
		if err != nil {
			reject(w, 503, "database")
			return
		}
		describeTools(tree, p.Tools)
		p.Name = cmp.Or(d.Name, d.Serial, d.ID)
		if job != "" {
			if len(p.Runs) > 0 {
				respond(w, 200, p)
				return
			}
		} else {
			out[d.ID] = p
		}
	}
	if job != "" {
		respond(w, 200, printer{Runs: []run{}})
		return
	}
	unit := "g"
	if a.millimeters {
		unit = "mm"
	}
	base := strings.TrimSuffix(a.remote.base, "/api/v1")
	if len(devices) == 0 {
		inv = inventory{}
		base = ""
	}
	respond(w, 200, map[string]any{
		"printers": out, "spools": inv.Spools, "offline": offline, "live": a.ledger.live,
		"unit": unit, "spoolmanUrl": base,
	})
}

func (a *service) activity(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	d, err := a.devices.Get(r.Context(), deviceapi.GetParams{ID: id, Principal: routesapi.PrincipalOf(r)})
	if err != nil || d.ID != id || d.Kind != "printer" || d.Retired {
		reject(w, 404, "fleet")
		return
	}
	filter, before := r.URL.Query().Get("filter"), r.URL.Query().Get("before")
	if filter != "" && filter != "idle" && filter != "review" {
		reject(w, 400, "invalid")
		return
	}
	page, err := a.ledger.page(r.Context(), id, "", 10, nil, filter, before)
	if err != nil {
		reject(w, 503, "database")
		return
	}
	respond(w, 200, page)
}

func (a *service) allowed(r *http.Request, action, kind, id string) bool {
	d, err := a.access.Check(r.Context(), accessapi.CheckParams{Subject: routesapi.PrincipalOf(r), Action: action, ObjectType: kind, ObjectID: id})
	return err == nil && d.Allowed
}

func (a *service) change(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in selection
	if !valid(r, &in) {
		reject(w, 400, "invalid")
		return
	}
	if !a.allowed(r, "operate", "device", id) {
		reject(w, 403, "denied")
		return
	}
	a.sampling.Lock()
	defer a.sampling.Unlock()
	d, err := a.devices.Get(r.Context(), deviceapi.GetParams{ID: id, Principal: routesapi.PrincipalOf(r)})
	if err != nil || d.ID != id || d.Retired || d.Kind != "printer" {
		reject(w, 404, "fleet")
		return
	}
	if in.Cell == "" {
		present := false
		for _, p := range tools(d) {
			if p.tool == in.Tool {
				present = true
			}
		}
		if !present || !d.Connected || a.sample(r.Context(), d) != nil {
			reject(w, 409, "stale")
			return
		}
	}
	inv, offline := a.stock()
	if offline && in.Spool != nil && *in.Spool != 0 {
		reject(w, 503, "offline")
		return
	}
	if err = a.ledger.selectSpool(r.Context(), id, in, inv); err != nil {
		reject(w, 409, "stale")
		return
	}
	a.changed(w)
}

func (a *service) review(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Attempt string `json:"attempt"`
		Applied *bool  `json:"applied"`
	}
	if !valid(r, &in) || in.Applied == nil {
		reject(w, 400, "invalid")
		return
	}
	if !a.allowed(r, "operate", "device", id) || !a.allowed(r, "configure_resource", "resource_kind", "sink") {
		reject(w, 403, "denied")
		return
	}
	if err := a.ledger.settle(r.Context(), id, in.Attempt, *in.Applied); err != nil {
		reject(w, 409, "stale")
		return
	}
	a.changed(w)
}

func (a *service) changed(w http.ResponseWriter) {
	a.signal()
	select {
	case a.flushNow <- struct{}{}:
	default:
	}
	respond(w, 200, map[string]bool{"saved": true})
}
