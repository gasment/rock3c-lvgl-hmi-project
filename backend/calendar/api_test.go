package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"
)

func sampleAPI() API {
	return API{URL: "https://example.org/calendar/{date}?month={month}&day={day}&year={year}", Method: "GET", TimeoutMS: 2000, Retries: 1, RetryIntervalMS: 1000}
}

var sampleDate = time.Date(2026, 3, 1, 0, 2, 0, 0, time.FixedZone("UTC+8", 8*3600))

func TestAPIConfig(t *testing.T) {
	for _, raw := range []string{"http://[::1]", "http://LOCALHOST./", "http://localhost", "http://127.0.0.1", "http://169.254.169.254", "http://[::ffff:127.0.0.1]", "http://0.0.0.0", "http://100.100.100.200", "http://[fd00:ec2::254]", "http://[64:ff9b::a9fe:a9fe]", "http://[fe80::2%25eth1]", "https://user:pass@example.org", "file:///x", "http://example.org/{bad}", "http://example.org:99999"} {
		a := sampleAPI()
		a.URL = raw
		if a.Validate() == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, ip := range []string{"192.168.10.5", "10.1.1.1", "fd00::abcd", "2606:4700:4700::1111"} {
		if !remoteAddress(netip.MustParseAddr(ip)) {
			t.Errorf("rejected %s", ip)
		}
	}
	for _, mutate := range []func(*API){
		func(a *API) { a.TimeoutMS = 199 }, func(a *API) { a.Retries = 6 }, func(a *API) { a.RetryIntervalMS = 999 },
		func(a *API) { a.Body = "bad" }, func(a *API) { a.Method = "PUT" },
		func(a *API) { a.Headers = map[string]string{"foo": "ok\r\nbar:foo"} },
		func(a *API) { a.Headers = map[string]string{"HOST": "example.org"} },
		func(a *API) { a.Headers = map[string]string{"A": "one", "a": "two"} },
		func(a *API) { a.Mapping = map[string]string{"source": "name"} },
		func(a *API) { a.Mapping = map[string]string{"festival": "data[-1]"} },
		func(a *API) { a.Mapping = map[string]string{"festival": "data..name"} },
	} {
		a := sampleAPI()
		mutate(&a)
		if a.Validate() == nil {
			t.Errorf("accepted %+v", a)
		}
	}
}

func TestCalendarDialBlocksLocal(t *testing.T) {
	entries, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		p, err := netip.ParsePrefix(entry.String())
		if err != nil {
			continue
		}
		conn, e := calendarDial(t.Context(), "tcp", net.JoinHostPort(p.Addr().String(), "0"))
		if conn != nil {
			conn.Close()
		}
		if !errors.Is(e, errAddress) {
			t.Errorf("local address %s: %v", p, e)
		}
	}
}

func TestCalendarPOST(t *testing.T) {
	a := sampleAPI()
	a.Method = "POST"
	a.Body = `{"target":"{date}","token":"MY_TOKEN_ABC"}`
	a.Headers = map[string]string{"Authorization": "Bearer MY_HEADER_ABC"}
	a.Mapping = map[string]string{"solar_term": "data.days[0].name", "is_workday": "data.open", "is_holiday": "data.closed"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != a.Headers["Authorization"] || r.URL.String() != "/calendar/2026-03-01?month=03&day=01&year=2026" || string(body) != `{"target":"2026-03-01","token":"MY_TOKEN_ABC"}` {
			t.Errorf("bad request %s %s %s", r.Method, r.URL, body)
		}
		fmt.Fprint(w, `{"data":{"days":[{"name":"惊蛰"}],"open":1,"closed":"false"},"festival":"other","echo":"MY_HEADER_ABC MY_TOKEN_ABC"}`)
	}))
	defer srv.Close()
	tr := &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}}
	defer tr.CloseIdleConnections()
	a.URL = strings.Replace(a.URL, "https://", "http://", 1)
	fields, p, err := a.fetch(t.Context(), sampleDate, tr)
	if err != nil || !reflect.DeepEqual(fields, map[string]any{"solar_term": "惊蛰", "is_holiday": false, "is_workday": true}) {
		t.Fatal(fields, err)
	}
	if b, _ := json.Marshal(p); strings.Contains(string(b), "MY_") {
		t.Fatal(string(b))
	}
}

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(body string, status int) fakeTransport {
	return func(r *http.Request) (*http.Response, error) {
		h := make(http.Header)
		if status == 302 {
			h.Set("Location", "https://redirect.example.org")
		}
		return &http.Response{Body: io.NopCloser(strings.NewReader(body)), StatusCode: status, Header: h, Request: r}, nil
	}
}

func TestCalendarAPIResponse(t *testing.T) {
	a := sampleAPI()
	a.URL = "http://192.168.1.2/holiday?target={date}"
	fields, _, err := a.fetch(t.Context(), sampleDate, reply(`{"is_workday":null,"festival":"  元旦 ","solar_term":null,"is_holiday":true,"other":1}`, 200))
	if err != nil || !reflect.DeepEqual(fields, map[string]any{"is_workday": nil, "festival": "元旦", "solar_term": "", "is_holiday": true}) {
		t.Fatal(fields, err)
	}
	for _, bad := range []string{`{"is_holiday":2}`, `{"is_workday":[]}`, `{"lunar_day":""}`, `{"is_workday":true,"zodiac":{}}`, `{"lunar_month":null}`, `{}`, `[`, `{"festival":"ok"}{}`, strings.Repeat(" ", responseLimit+1), strings.Repeat("[", 80) + strings.Repeat("]", 80)} {
		if fields, _, err := a.fetch(t.Context(), sampleDate, reply(bad, 200)); err == nil || fields != nil {
			t.Fatal(len(bad), fields)
		}
	}
	a.Mapping = map[string]string{"festival": "[0].name"}
	if f, _, e := a.fetch(t.Context(), sampleDate, reply(`[{"name":"中秋"}]`, 200)); e != nil || f["festival"] != "中秋" {
		t.Fatal(f, e)
	}
	if f, preview, e := a.fetch(t.Context(), sampleDate, reply(`[{"unknown":"x"}]`, 200)); e == nil || f != nil || preview == nil {
		t.Fatal(f, preview, e)
	}
}

func TestCalendarNoSecrets(t *testing.T) {
	a := sampleAPI()
	a.Method = "POST"
	a.URL = "https://example.org/MY_PATH?key=MY_QUERY"
	a.Headers = map[string]string{"Authorization": "Bearer MY_HEADER", "Cookie": "name=MY_COOKIE"}
	a.Body = `{"apiKey":"MY_BODY"}`
	for _, name := range []string{"MY_PATH", "MY_QUERY", "MY_HEADER", "MY_BODY", "MY_COOKIE"} {
		body := fmt.Sprintf(`{"festival":"echo %s","nested":[{"access_token":"MY_OTHER","plain":"MY_QUERY"}]}`, name)
		fields, preview, err := a.fetch(t.Context(), sampleDate, reply(body, 200))
		b, e := json.Marshal(preview)
		if err == nil || fields != nil || preview == nil || e != nil || strings.Contains(string(b)+err.Error(), "MY_") {
			t.Fatal(fields, string(b), err, e)
		}
	}
	for _, status := range []int{302, 403, 500} {
		calls := 0
		f, p, err := a.fetch(t.Context(), sampleDate, fakeTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls > 1 {
				t.Fatal("followed redirect")
			}
			return reply("MY_RAW", status)(r)
		}))
		if err == nil || strings.Contains(err.Error(), "MY_") || f != nil || p != nil || calls != 1 {
			t.Fatal(f, p, err, calls)
		}
	}
	a.TimeoutMS = 200
	if _, _, err := a.fetch(t.Context(), sampleDate, fakeTransport(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})); err == nil || !strings.Contains(err.Error(), "超时") || strings.Contains(err.Error(), "MY_") {
		t.Fatal(err)
	}
}
