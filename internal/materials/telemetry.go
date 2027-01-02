package materials

import (
	"cmp"
	"context"
	"encoding/json"
	"log"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

func naturalToolOrder(a, b string) int {
	aa, bb := strings.Split(a, "."), strings.Split(b, ".")
	for n := 0; n < min(len(aa), len(bb)); n++ {
		x, _ := strconv.Atoi(aa[n])
		y, _ := strconv.Atoi(bb[n])
		if x != y {
			return cmp.Compare(x, y)
		}
	}
	return cmp.Compare(len(aa), len(bb))
}

func tools(d deviceapi.Device) []reading {
	return readings(connectorapi.ReadTools(d.State))
}

// Display topology comes from the current device, never from the last
// odometer change. Only the individual slots hold spools on a feeder.
func describeTools(tree connectorapi.ToolTree, positions []position) {
	for k := range positions {
		p := &positions[k]
		id := connectorapi.ToolID(p.Tool)
		p.Active = tree.IsActive(id)
		if tool := tree.Tool(id); tool != nil {
			p.Reported = tool.Material
			if p.Reported == nil && p.empty {
				p.Reported = new(connectorapi.NoMaterial)
			}
			// The device snapshot can be newer than the last ledger sample.
			if p.Reported != nil && *p.Reported == connectorapi.NoMaterial {
				p.Spool, p.Tag, p.Source, p.Confirm, p.Previous = 0, "", "", false, 0
			}
		}
		if h := tree.Head(id); !id.IsHead() && h != nil && h.Feeder != nil {
			p.Feeder = h.Feeder.Model
		}
		if raw, ok := tree.Nozzle(id, "nozzle_diameter"); ok {
			_ = json.Unmarshal(raw, &p.Nozzle)
		}
	}
}

func readings(tree connectorapi.ToolTree) []reading {
	var out []reading
	for id, t := range tree.Tools {
		if !tree.Live(id) || t.HasFeeder() {
			continue
		}
		v := reading{tool: string(id), material: t.Material, active: tree.IsActive(id)}
		if t.Reported != nil {
			v.tag = canonical(t.Reported.InstanceUUID)
		}
		if t.OdometerID != nil && t.OdometerE != nil && *t.OdometerE >= 0 && *t.OdometerE < float64(math.MaxInt64)/1000 {
			v.valid, v.epoch, v.um = true, *t.OdometerID, int64(math.Round(*t.OdometerE*1000))
		}
		out = append(out, v)
	}
	return out
}

func scalar(v json.RawMessage) string {
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(v, &n) == nil {
		return n.String()
	}
	return ""
}

var replacement = regexp.MustCompile("^[0-9]{2}829$")

func snapshot(d deviceapi.Device, jobs deviceapi.Jobs, now time.Time) sample {
	s := sample{device: d.ID, tools: tools(d), at: now.UnixMilli()}
	s.state = cmp.Or(scalar(d.State["/state"]), scalar(d.State[connectorapi.JobStatePath]))
	machine := scalar(d.State[connectorapi.JobIDPath])
	if j := jobs.Last; j != nil && j.Ended != nil {
		s.lastJob, s.lastMachine, s.ended = j.ID, j.DeviceJobID, j.Ended.UnixMilli()
		s.lastStarted = j.Started.UnixMilli()
	}
	if j := jobs.Current; j != nil && j.Ended == nil && (machine == "" || machine == j.DeviceJobID) {
		s.printing, s.job, s.machine, s.name = true, j.ID, j.DeviceJobID, cmp.Or(j.DisplayName, j.Path)
	} else if machine != "" {
		switch s.state {
		case "PRINTING", "PAUSED", "PAUSING", "RESUMING", "ATTENTION":
			s.printing, s.machine = true, machine
		}
	}
	if !s.printing {
		return s
	}
	s.name = cmp.Or(s.name, scalar(d.State[connectorapi.JobDisplayPath]), scalar(d.State[connectorapi.JobPathPath]))
	if s.name != "" {
		s.name = path.Base(s.name)
	}
	code, id := scalar(d.State["/dialog/code"]), scalar(d.State["/dialog/id"])
	if d.Dialog != nil {
		code, id = d.Dialog.Code, scalar(d.Dialog.ID)
	}
	if replacement.MatchString(code) {
		s.prompt = cmp.Or(id, code)
	}
	return s
}

// Events are wakeups, never deltas. A full sample covers coalesced paths,
// duplicate messages, a missed start and a reconnect. Serialize sampling
// with manual changes, without holding the ledger across a host call.
func (a *service) sample(ctx context.Context, d deviceapi.Device) error {
	if !d.Connected || d.Retired || d.Kind != "printer" {
		return nil
	}
	jobs, err := a.devices.Jobs(ctx, deviceapi.JobsParams{ID: d.ID})
	if err != nil {
		return err
	}
	inv, _ := a.stock()
	changed, err := a.ledger.observe(ctx, snapshot(d, jobs, time.Now()), inv)
	if changed && err == nil {
		a.signal()
	}
	return err
}

func (a *service) follow(ctx context.Context, conn *wirerpc.Conn) {
	wake := make(chan struct{}, 1)
	wakeup := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	params := busapi.SubscribeParams{IntervalMS: 500, Types: []string{
		event.TypeDeviceTelemetrySampled, event.TypeDevicePresenceChanged, event.TypeDeviceIssuesChanged,
		event.TypeDeviceStateChanged, event.TypeDeviceJobStarted, event.TypeDeviceJobSettled,
	}}
	go func() {
		for ctx.Err() == nil {
			wakeup()
			_ = busapi.Subscribe(ctx, conn, params, func(w busapi.Window) error {
				if w.Resync || len(w.Events)+len(w.Telemetry) > 0 {
					wakeup()
				}
				return nil
			})
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
		}
	}()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-tick.C:
		case <-a.rescan:
		}
		a.sampling.Lock()
		rpc, cancel := context.WithTimeout(ctx, 6*time.Second)
		devices, err := a.printers(rpc, "")
		if err == nil {
			for _, d := range devices {
				if e := a.sample(rpc, d); e != nil {
					err = e
				}
			}
		}
		cancel()
		a.sampling.Unlock()
		if err != nil && ctx.Err() == nil {
			log.Print("Printer sample unavailable, retrying")
		}
	}
}

func (a *service) sync(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		inv, err := a.remote.list(ctx)
		a.mu.Lock()
		statusChanged := a.offline != (err != nil)
		a.offline = err != nil
		if err == nil {
			a.inventory = inv
		}
		a.mu.Unlock()
		if statusChanged || err == nil {
			a.signal()
		}
		if err == nil {
			select {
			case a.rescan <- struct{}{}:
			default:
			}
		}
		timer.Reset(30 * time.Second)
	}
}

func (a *service) send(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-a.flushNow:
		}
		if _, offline := a.stock(); offline {
			continue
		}
		for n := 0; n < 64; n++ {
			more, err := a.ledger.flush(ctx, a.remote, a.signal)
			if more {
				a.signal()
			}
			if err != nil {
				// Check connectivity before attempting another cell. During
				// an outage keep new measurements queued, never replay the
				// single request whose outcome is unknown.
				a.mu.Lock()
				a.offline = true
				a.mu.Unlock()
				a.signal()
				log.Print("Spool update needs review")
				break
			}
			if !more {
				break
			}
		}
	}
}
