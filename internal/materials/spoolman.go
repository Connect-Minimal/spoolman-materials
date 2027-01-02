package materials

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

type spool struct {
	ID        int      `json:"id"`
	Name      string   `json:"name"`
	Vendor    string   `json:"vendor"`
	Material  string   `json:"material"`
	Color     string   `json:"color"`
	Location  string   `json:"location"`
	Remaining *float64 `json:"remaining"`
	Initial   *float64 `json:"initial,omitempty"`
	Density   float64  `json:"density"`
	Diameter  float64  `json:"diameter"`
	Archived  bool     `json:"archived"`
}

type record struct {
	ID        int      `json:"id"`
	Location  string   `json:"location"`
	Remaining *float64 `json:"remaining_weight"`
	Initial   *float64 `json:"initial_weight"`
	Archived  bool     `json:"archived"`
	Tags      []struct {
		UID string `json:"uid"`
	} `json:"tags"`
	Filament struct {
		Name     string `json:"name"`
		Material string `json:"material"`
		Vendor   struct {
			Name string `json:"name"`
		} `json:"vendor"`
		Weight   *float64 `json:"weight"`
		Color    string   `json:"color_hex"`
		Diameter float64  `json:"diameter"`
		Density  float64  `json:"density"`
	} `json:"filament"`
}

// The OPT specification derives a missing instance UUID from the raw
// NFC-V UID in MSB-first order. Phones sometimes report transmission order.
var instanceNS = uuid.MustParse("31062f81-b5bd-4f86-a5f8-46367e841508")

func derive(uid string) string {
	b, err := hex.DecodeString(strings.NewReplacer(":", "", "-", "", " ", "").Replace(uid))
	if err != nil || len(b) != 8 {
		return ""
	}
	if b[0] != 0xe0 {
		slices.Reverse(b)
	}
	if b[0] != 0xe0 {
		return ""
	}
	return uuid.NewSHA1(instanceNS, b).String()
}

func canonical(raw string) string {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil || id == uuid.Nil {
		return ""
	}
	return id.String()
}

type inventory struct {
	Spools  map[int]spool
	derived map[string]int
}

func (i inventory) available(id int) bool {
	sp, found := i.Spools[id]
	return found && !sp.Archived
}

func claim(index map[string]int, tag string, id int) {
	if tag == "" {
		return
	}
	if old, ok := index[tag]; ok && old != id {
		id = 0
	} // ambiguous, never guess
	index[tag] = id
}

func newInventory() inventory {
	return inventory{Spools: map[int]spool{}, derived: map[string]int{}}
}

func (i inventory) add(r record) {
	if r.ID <= 0 {
		return
	}
	f := r.Filament
	initial := r.Initial
	if initial == nil {
		initial = f.Weight
	}
	i.Spools[r.ID] = spool{
		ID: r.ID, Name: f.Name, Vendor: f.Vendor.Name, Material: f.Material, Color: f.Color,
		Location: r.Location, Remaining: r.Remaining, Initial: initial, Density: f.Density,
		Diameter: f.Diameter, Archived: r.Archived,
	}
	if r.Archived {
		return
	}
	for _, t := range r.Tags {
		claim(i.derived, derive(t.UID), r.ID)
	}
}

func (i inventory) resolve(tag string) (int, string) {
	if tag == "" {
		return 0, ""
	}
	if id, ok := i.derived[tag]; ok {
		if id == 0 {
			return 0, "conflict"
		}
		return id, "uid"
	}
	return 0, "unknown"
}

type spoolman struct {
	base, account string
	client        *http.Client
}

func connect(address string) (*spoolman, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return nil, nil
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("invalid Spoolman URL")
	}
	switch u.Port() {
	case "", "7912", "80", "443", "8000":
	default:
		return nil, errors.New("unsupported Spoolman port")
	}
	base := strings.TrimSuffix(strings.TrimRight(u.String(), "/"), "/api/v1")
	return &spoolman{base: base + "/api/v1", account: fmt.Sprintf("%x", sha256.Sum256([]byte(base))), client: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

var errInventory = errors.New("cannot read spool inventory")

func (s *spoolman) list(ctx context.Context) (inventory, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", s.base+"/spool?allow_archived=true", nil)
	if err != nil {
		return inventory{}, err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return inventory{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return inventory{}, errInventory
	}

	// Build the next snapshot one spool at a time. Only a complete array
	// can replace the inventory used for tag matching and reconciliation.
	d := json.NewDecoder(io.LimitReader(res.Body, 32<<20))
	if tok, err := d.Token(); err != nil || tok != json.Delim('[') {
		return inventory{}, errInventory
	}
	next := newInventory()
	for d.More() {
		var r record
		if err := d.Decode(&r); err != nil {
			return inventory{}, errInventory
		}
		next.add(r)
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim(']') {
		return inventory{}, errInventory
	}
	return next, nil
}

// Spoolman's /use adds a signed length. A timeout or lost reply may
// mean the update committed, so no failed write is silently replayed.
func (s *spoolman) use(ctx context.Context, id int, um int64) error {
	data, _ := json.Marshal(map[string]float64{"use_length": float64(um) / 1000})
	req, err := http.NewRequestWithContext(ctx, "PUT", fmt.Sprintf("%s/spool/%d/use", s.base, id), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var item struct {
		ID int `json:"id"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&item) != nil || item.ID != id {
		return errors.New("Spoolman did not confirm the update")
	}
	return nil
}
