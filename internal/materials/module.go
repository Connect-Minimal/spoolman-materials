// Package materials tracks filament use for Prusa Connect Local.
package materials

import (
	"context"
	_ "embed"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
	"github.com/prusa3d/prusa-connect/sdk/wire"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

const (
	moduleVersion = "0.1.0"
	moduleName    = "minimal-spoolman-materials"
)

//go:embed openapi.json
var spec []byte

type options struct {
	URL         string `json:"spoolman_url"`
	Live        bool   `json:"update_inventory"`
	Millimeters bool   `json:"use_millimeters"`
}

func Serve(channel io.ReadWriter) error {
	line, err := (wire.Handshake{Protocol: wire.ProtocolMajor, MinMinor: wire.MinMinor, MaxMinor: wire.MaxMinor, Address: wire.StdioAddress}).Line()
	if err != nil {
		return err
	}
	if _, err = io.WriteString(channel, line); err != nil {
		return err
	}
	methods := wirerpc.Methods{}
	conn, err := wirerpc.NewConn(channel, wirerpc.Options{Role: wirerpc.RoleChild, Methods: methods})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	a := &service{devices: deviceapi.NewClient(conn), access: accessapi.NewClient(conn), offline: true,
		notify: make(chan struct{}, 1), rescan: make(chan struct{}, 1), flushNow: make(chan struct{}, 1)}
	defer func() {
		cancel()
		wg.Wait()
		if a.ledger != nil {
			a.ledger.db.Close()
		}
	}()
	methods[wirerpc.MethodInfo] = func(context.Context, wirerpc.Call) (any, error) {
		return routesapi.Describe(wirerpc.Info{Name: moduleName, Version: moduleVersion, Contract: wirerpc.Contract, Serves: []wirerpc.Method{wirerpc.MethodConfigure}}, spec)
	}
	methods[wirerpc.MethodConfigure] = wirerpc.ConfigureReporting(func(rpc context.Context, cfg options, g wirerpc.Grants) (wirerpc.Configured, error) {
		var result wirerpc.Configured
		if g.Database == nil {
			return result, errors.New("a database is required")
		}
		remote, err := connect(cfg.URL)
		if err != nil {
			return result, err
		}
		var account string
		if remote != nil {
			account = remote.account
		}
		a.ledger, result.Database, err = open(rpc, *g.Database, account, cfg.Live)
		if err != nil || remote == nil {
			return result, err
		}
		a.remote = remote
		a.millimeters = cfg.Millimeters
		wg.Go(func() { a.follow(ctx, conn) })
		wg.Go(func() { a.sync(ctx) })
		if cfg.Live {
			wg.Go(func() { a.send(ctx) })
		}
		wg.Go(func() {
			bus := busapi.NewClient(conn)
			for {
				select {
				case <-ctx.Done():
					return
				case <-a.notify:
					call, stop := context.WithTimeout(ctx, time.Second)
					_ = bus.Emit(call, "materials", "", struct{}{})
					stop()
				}
			}
		})
		return result, nil
	})
	methods[wirerpc.MethodShutdown] = func(context.Context, wirerpc.Call) (any, error) { cancel(); return nil, nil }
	methods[routesapi.MethodServe] = routesapi.Serve(a.routes())
	return conn.Serve(context.Background())
}
