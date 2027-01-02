package materials

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
)

// OpenPrintTag specification, tests/encode_decode/01_info.yaml.
const galaxy = "bf63e92d-9ca5-53d7-9fab-ffdd0240c585"

func index(records []record) inventory {
	i := newInventory()
	for _, r := range records {
		i.add(r)
	}
	return i
}

func TestIdentity(t *testing.T) {
	for _, uid := range []string{"E0040108662F6FBC", "bc:6f:2f:66:08:01:04:e0"} {
		if derive(uid) != galaxy {
			t.Fatal(uid)
		}
	}
	var records []record
	check(t, json.Unmarshal([]byte(`[
 {"id":1,"extra":{"opentag_instance_uuid":"bf63e92d-9ca5-53d7-9fab-ffdd0240c585"}},
 {"id":2,"archived":true,"tags":[{"uid":"E0040108662F6FBC"}]},
 {"id":3,"tags":[{"uid":"E0-04-01-08-66-2F-6F-BC"},{"uid":"BC6F2F66080104E0"}],"extra":{"opentag_instance_uuid":"b11a4087-7399-440f-8b06-202cf33eb6f4"}},
 {"id":4,"tags":[{"uid":"E0040108662F6FBC"}]}
 ]`), &records))
	for n, want := range []struct {
		id     int
		source string
	}{
		{0, "unknown"}, {0, "unknown"}, {0, "unknown"}, {3, "uid"}, {0, "conflict"},
	} {
		inv := index(records[:n])
		if got, source := inv.resolve(galaxy); got != want.id || source != want.source {
			t.Fatalf("%d got %d %q", n, got, source)
		}
		if got, source := inv.resolve("b11a4087-7399-440f-8b06-202cf33eb6f4"); got != 0 || source != "unknown" {
			t.Fatal(got, source)
		}
	}
	if derive("0400010203040506") != "" {
		t.Fatal("not NFC-V")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSpoolman(t *testing.T) {
	for _, bad := range []string{"ftp://host", "http://user:pass@host", "https://host?x", "http://host:9999"} {
		if _, err := connect(bad); err == nil {
			t.Fatal(bad)
		}
	}
	s, err := connect("http://spoolman:7912/api/v1/")
	check(t, err)
	s.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		text := `[{"id":12,"filament":{"name":"Jet","material":"PLA","vendor":{"name":"Fill"}}}]`
		if r.Method == "PUT" {
			data, err := io.ReadAll(r.Body)
			check(t, err)
			if r.URL.Path != "/api/v1/spool/12/use" || string(data) != `{"use_length":-5.125}` {
				t.Fatal(r.URL, string(data))
			}
			text = `{"id":12}`
		} else if r.URL.Path != "/api/v1/spool" {
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(text))}, nil
	})
	i, err := s.list(t.Context())
	check(t, err)
	if i.Spools[12].Vendor != "Fill" {
		t.Fatal(i)
	}
	check(t, s.use(t.Context(), 12, -5125))
}

func readSpools(t *testing.T, body io.Reader) (inventory, error) {
	t.Helper()
	s, err := connect("http://spoolman:7912")
	check(t, err)
	s.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("allow_archived") != "true" {
			t.Fatal("missing archived spools")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
	})
	return s.list(t.Context())
}

func TestStreamInventory(t *testing.T) {
	const body = `[
		{"id":1,"archived":true,"tags":[{"uid":"E0040108662F6FBC"}]},
		{"id":2,"filament":{"weight":750},"tags":[{"uid":"E0040108662F6FBC"}]},
		{"id":3}
	]`
	inv, err := readSpools(t, iotest.OneByteReader(strings.NewReader(body)))
	check(t, err)
	if len(inv.Spools) != 3 || inv.available(1) || !inv.available(2) {
		t.Fatal(inv.Spools)
	}
	if weight := inv.Spools[2].Initial; weight == nil || *weight != 750 || inv.Spools[3].Initial != nil {
		t.Fatal(inv.Spools)
	}
	if id, source := inv.resolve(galaxy); id != 2 || source != "uid" {
		t.Fatal(id, source)
	}
	empty, err := readSpools(t, strings.NewReader("[]"))
	check(t, err)
	if empty.Spools == nil || len(empty.Spools) != 0 {
		t.Fatal(empty.Spools)
	}
}

func TestRejectIncompleteInventory(t *testing.T) {
	for _, body := range []string{"", "null", "{}", `[{"id":1}`, `[{"id":1},]`, `[{"id":1},{"id":"bad"}]`} {
		inv, err := readSpools(t, strings.NewReader(body))
		if err == nil || len(inv.Spools) != 0 {
			t.Errorf("accepted %q: %+v, %v", body, inv, err)
		}
	}
}

func TestStopReadingAtInvalidSpool(t *testing.T) {
	tail := strings.NewReader(`{"id":2}]`)
	_, err := readSpools(t, io.MultiReader(strings.NewReader(`[{"id":"bad"},`), tail))
	if err == nil || int64(tail.Len()) != tail.Size() {
		t.Fatal("expected to reject the first spool without reading the next one")
	}
}

func TestPhysicalSpoolCapacity(t *testing.T) {
	var records []record
	check(t, json.Unmarshal([]byte(`[
 {"id":1,"initial_weight":1073,"filament":{"weight":1000}},
 {"id":2,"filament":{"weight":750}},
 {"id":3,"filament":{}}
 ]`), &records))
	stock := index(records).Spools
	if *stock[1].Initial != 1073 || *stock[2].Initial != 750 || stock[3].Initial != nil {
		t.Fatal(stock)
	}
}

func TestSlowWriteIndicator(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := start(t)
		h.record(0, 0)
		h.choose(1)
		h.record(10, 0)
		remote, err := connect("http://spoolman:7912")
		check(t, err)
		a := service{notify: make(chan struct{}, 1)}
		usage := func() cell { return h.view("").Runs[0].Cells[0] }
		time.Sleep(5 * time.Second)
		if c := usage(); c.Sending || c.SlowWrite {
			t.Fatalf("queued usage shown as a write: %+v", c)
		}
		slow := true
		remote.client.Transport = transport(func(*http.Request) (*http.Response, error) {
			time.Sleep(1500 * time.Millisecond)
			if c := usage(); !c.Sending || c.SlowWrite || len(a.notify) != 0 {
				t.Fatalf("early update: %+v", c)
			}
			if slow {
				time.Sleep(500 * time.Millisecond)
				synctest.Wait()
				if c := usage(); !c.Sending || !c.SlowWrite || len(a.notify) != 1 {
					t.Fatalf("missing slow write update: %+v", c)
				}
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":1}`))}, nil
		})
		_, err = h.flush(t.Context(), remote, a.signal)
		check(t, err)
		if c := usage(); c.Sending || c.SlowWrite || c.Applied != c.Measured {
			t.Fatalf("completed write still visible: %+v", c)
		}
		<-a.notify
		slow = false
		h.record(20, 0)
		_, err = h.flush(t.Context(), remote, a.signal)
		check(t, err)
		time.Sleep(time.Second)
		if len(a.notify) != 0 {
			t.Fatal("quick write triggered a delayed update")
		}
	})
}

func TestMidPrintToolChangeReconcilesCurrentSection(t *testing.T) {
	h := start(t)
	h.s.printing, h.s.job = true, "job"
	h.record(0, 0)
	h.choose(1)
	other := h.view("").Tools[1]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: other.Tool, Revision: other.Revision, Spool: new(3)}, h.inv))
	h.record(30, 10)
	h.take(1, 30)
	h.take(3, 10)

	tool := h.view("").Tools[0]
	check(t, h.selectSpool(t.Context(), "core", selection{Tool: tool.Tool, Revision: tool.Revision, Spool: new(2), Next: true}, h.inv))
	h.record(50, 15)
	h.take(2, 20)
	h.take(3, 5)
	h.record(57, 15) // Seven more millimeters measured since the last debit.
	before := h.view("job").Runs[0]
	h.choose(1)
	after := h.view("job").Runs[0]
	if after.Section != 2 || len(after.Cells) != 4 || after.Cells[2].Spool != 1 ||
		after.Cells[2].Measured != 27000 || after.Cells[2].ID != before.Cells[2].ID {
		t.Fatalf("wrong job section after change: %+v", after)
	}
	for _, i := range []int{0, 1, 3} {
		if after.Cells[i] != before.Cells[i] {
			t.Fatalf("unrelated usage changed: %+v", after.Cells[i])
		}
	}

	remote, err := connect("http://spoolman:7912")
	check(t, err)
	for _, want := range []struct{ spool, length int }{{2, -20}, {1, 27}} {
		remote.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
			body, err := io.ReadAll(r.Body)
			check(t, err)
			if r.Method != "PUT" || r.URL.Path != fmt.Sprintf("/api/v1/spool/%d/use", want.spool) ||
				string(body) != fmt.Sprintf(`{"use_length":%d}`, want.length) {
				t.Fatal(r.Method, r.URL, string(body))
			}
			reply := fmt.Sprintf(`{"id":%d}`, want.spool)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
		})
		sent, err := h.flush(t.Context(), remote, func() {})
		check(t, err)
		if !sent {
			t.Fatalf("missing transfer %+v", want)
		}
	}
	h.take(0, 0)
	h.record(60, 15)
	h.take(1, 3)
	h.take(0, 0)
	if c := h.view("job").Runs[0].Cells[2]; c.Charged != 1 || c.Applied != 30000 || c.Measured != c.Applied {
		t.Fatalf("wrong final job usage: %+v", c)
	}
}
