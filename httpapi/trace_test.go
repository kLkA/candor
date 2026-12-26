package httpapi_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/klka/candor"
	"github.com/klka/candor/httpapi"
)

type broken struct{}

func (broken) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no route for " + token)
}

func TestTrace(t *testing.T) {
	fake := httpapi.Handler{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "12")
		w.Header().Set("X-Private", "header text")
		w.WriteHeader(map[string]int{"/ok": 200, "/busy": 429, "/down": 503, "/wrong": 400, "/tok-abcdef": 200}[strings.TrimPrefix(r.URL.Path, "/base")])
		_, _ = w.Write([]byte("body text"))
	})}
	for _, c := range []struct {
		path  string
		write bool
		via   http.RoundTripper
		want  string
	}{
		{"/ok", false, fake, "GET /ok?a,b 200"},
		{"/busy", false, fake, "GET /busy?a,b 429 retry=after_wait wait=12s"},
		{"/down", false, fake, "GET /down?a,b 503 retry=after_wait wait=12s"},
		{"/down", true, fake, "POST /down?a,b 503 retry=check_first"},
		{"/wrong", true, fake, "POST /wrong?a,b 400 retry=after_change"},
		{"/tok-abcdef", false, fake, "GET /[secret]?a,b 200"},
		{"/ok", false, broken{}, "GET /ok?a,b no answer (network) retry=after_wait"},
	} {
		var got []httpapi.Trace
		api, err := httpapi.New(httpapi.Config{Service: "s", BaseURL: "https://demo.example/base", HTTP: &http.Client{Transport: c.via}, Token: candor.StaticToken(token),
			Trace: func(x httpapi.Trace) { got = append(got, x) }})
		if err != nil {
			t.Fatal(err)
		}
		method := http.MethodGet
		if c.write {
			method = http.MethodPost
		}
		_, _ = api.Do(t.Context(), httpapi.Request{Tried: "secret plan", Method: method, Path: c.path, Write: c.write,
			Query: url.Values{"b": {"private value"}, "a": {token}}, Body: []byte("sent text")})
		if len(got) != 1 {
			t.Fatalf("%s: %d traces", c.path, len(got))
		}
		got[0].Took = 0
		if s := strings.Replace(got[0].String(), " 0s", "", 1); s != c.want {
			t.Errorf("got  %q\nwant %q", s, c.want)
		}
		raw, _ := json.Marshal(got[0])
		for _, private := range []string{token, "private value", "text", "secret plan"} {
			if strings.Contains(string(raw)+got[0].String(), private) {
				t.Errorf("the trace shows %q: %s", private, raw)
			}
		}
	}
}

func TestTraceShowsTheTime(t *testing.T) {
	if s := (httpapi.Trace{Method: "GET", Path: "/a", Status: 200, Took: 1234567 * time.Nanosecond}).String(); s != "GET /a 200 1ms" {
		t.Error(s)
	}
}
