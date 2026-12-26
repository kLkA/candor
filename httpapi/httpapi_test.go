package httpapi_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/klka/candor"
	"github.com/klka/candor/httpapi"
)

const token = "tok-abcdef"

func client(t *testing.T, base string, hc *http.Client) *httpapi.Client {
	t.Helper()
	c, err := httpapi.New(httpapi.Config{Service: "s", BaseURL: base, HTTP: hc, Token: candor.StaticToken(token)})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNoAnswer(t *testing.T) {
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/cut" {
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
			return
		}
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer hang.Close()
	dead := httptest.NewServer(nil)
	dead.Close()
	hc := &http.Client{Timeout: 100 * time.Millisecond}
	for _, c := range []struct {
		base, path string
		write      bool
		code       candor.Code
	}{
		{hang.URL, "/", false, candor.Network},
		{hang.URL, "/", true, candor.OutcomeUnknown},
		{hang.URL, "/cut", true, candor.OutcomeUnknown},
		{dead.URL, "/", false, candor.Network},
		{dead.URL, "/", true, candor.Network},
	} {
		method := http.MethodGet
		if c.write {
			method = http.MethodPost
		}
		_, err := client(t, c.base, hc).Do(t.Context(), httpapi.Request{Tried: "x", Method: method, Path: c.path, Write: c.write})
		if candor.CodeOf(err) != c.code {
			t.Errorf("%s write=%v: got %v, want %s", c.path, c.write, err, c.code)
		}
	}
}

func TestTokenDoesNotFollowARedirect(t *testing.T) {
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { leaked = true }))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer srv.Close()
	_, err := client(t, srv.URL, nil).Do(t.Context(), httpapi.Request{Tried: "x", Method: http.MethodGet, Path: "/"})
	if candor.CodeOf(err) != candor.ServiceRefused || leaked {
		t.Error(err, leaked)
	}
}

func TestTokenIsNotInErrorsOrAnswers(t *testing.T) {
	echo := &http.Client{Transport: httpapi.Handler{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Echo", "you sent "+r.Header.Get("Authorization"))
		fmt.Fprint(w, r.Header.Get("Authorization"))
	})}}
	resp, err := client(t, "https://example.com", echo).Do(t.Context(), httpapi.Request{Method: http.MethodGet, Path: "/"})
	if err != nil || strings.Contains(string(resp.Body)+fmt.Sprint(resp.Header), token) || resp.Header.Get("X-Echo") != "you sent Bearer [secret]" {
		t.Errorf("%s %v %v", resp.Body, resp.Header, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = client(t, "https://example.com", echo).Do(ctx, httpapi.Request{Tried: "send " + token, Method: http.MethodGet, Path: "/"})
	if err == nil || strings.Contains(fmt.Sprintf("%+v", err), token) {
		t.Error(err)
	}
}

func TestBaseURL(t *testing.T) {
	for base, ok := range map[string]bool{"https://example.com": true, "http://127.0.0.1:80": true, "http://localhost": true,
		"http://example.com": false, "http://localhost.example.com": false, "example.com": false, "": false, "ftp://example.com": false, "https://u:p@example.com": false} {
		if _, err := httpapi.New(httpapi.Config{BaseURL: base}); (err == nil) != ok {
			t.Errorf("%q: %v", base, err)
		}
	}
}

func TestPathStaysEscaped(t *testing.T) {
	var got string
	hc := &http.Client{Transport: httpapi.Handler{Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.URL.EscapedPath() })}}
	if _, err := client(t, "https://example.com/base/", hc).Do(t.Context(), httpapi.Request{Method: http.MethodGet, Path: "/a%2Fb/c"}); err != nil || got != "/base/a%2Fb/c" {
		t.Error(got, err)
	}
}

// The basic form holds the token in base64, so a search for the token itself does not find it.
func TestTheHeaderIsNotInAnswersEither(t *testing.T) {
	echo := &http.Client{Transport: httpapi.Handler{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, r.Header.Get("Authorization"))
	})}}
	c, err := httpapi.New(httpapi.Config{Service: "s", BaseURL: "https://example.com", HTTP: echo, Token: candor.StaticToken(token),
		Sign: func(r *http.Request, s candor.Secret) { r.SetBasicAuth("ana", s.Reveal()) }})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(t.Context(), httpapi.Request{Method: http.MethodGet, Path: "/"})
	if err != nil || string(resp.Body) != "Basic [secret]" {
		t.Errorf("%s %v", resp.Body, err)
	}
}

func TestTheTokenIsReadOnceAndLate(t *testing.T) {
	reads, fail := 0, true
	hc := &http.Client{Transport: httpapi.Handler{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})}}
	c, err := httpapi.New(httpapi.Config{Service: "s", BaseURL: "https://example.com", HTTP: hc, Token: func(context.Context) (candor.Secret, error) {
		if reads++; fail {
			return candor.Secret{}, errors.New("no key for " + token)
		}
		return candor.NewSecret(token), nil
	}})
	if err != nil || reads != 0 {
		t.Fatal(err, reads)
	}
	call := func() error {
		_, err := c.Do(t.Context(), httpapi.Request{Tried: "x", Method: http.MethodGet, Path: "/"})
		return err
	}
	r, ok := candor.AsRefusal(call())
	if !ok || r.Code != candor.TokenMissing || r.Service != "s" || strings.Contains(r.Text(), token) {
		t.Error(r)
	}
	fail = false
	if err := errors.Join(call(), call()); err != nil || reads != 2 {
		t.Error(err, reads)
	}
}

func TestAnAnswerThatIsTooLarge(t *testing.T) {
	hc := &http.Client{Transport: httpapi.Handler{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 16<<20+1)) })}}
	for write, code := range map[bool]candor.Code{false: candor.TooLarge, true: candor.OutcomeUnknown} {
		_, err := client(t, "https://example.com", hc).Do(t.Context(), httpapi.Request{Tried: "x", Method: http.MethodPost, Path: "/", Write: write})
		if candor.CodeOf(err) != code {
			t.Error(write, err)
		}
	}
}

func TestBodyAndHeader(t *testing.T) {
	var got string
	hc := &http.Client{Transport: httpapi.Handler{Handler: http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got = r.Header.Get("Content-Type") + " " + string(raw)
	})}}
	_, err := client(t, "https://example.com", hc).Do(t.Context(), httpapi.Request{Method: http.MethodPost, Path: "/", Body: []byte("abc"), Header: http.Header{"Content-Type": {"text/plain"}}})
	if err != nil || got != "text/plain abc" {
		t.Error(got, err)
	}
}

// Each occurrence of the token is removed from an answer, so a token such as "a" would destroy it.
func TestATokenThatIsTooShort(t *testing.T) {
	calls := 0
	hc := &http.Client{Transport: httpapi.Handler{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		fmt.Fprint(w, `{"name": "ok"}`)
	})}}
	for token, code := range map[string]candor.Code{"a": candor.InvalidInput, "name123": candor.InvalidInput, "12345678": ""} {
		c, err := httpapi.New(httpapi.Config{Service: "s", BaseURL: "https://example.com", HTTP: hc, Token: func(context.Context) (candor.Secret, error) { return candor.NewSecret(token), nil }})
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Do(t.Context(), httpapi.Request{Tried: "x", Method: http.MethodGet, Path: "/"})
		if candor.CodeOf(err) != code || (code == "" && string(resp.Body) != `{"name": "ok"}`) || (token == "name123" && strings.Contains(fmt.Sprintf("%+v", err), token)) {
			t.Errorf("%q: %v %v", token, resp, err)
		}
	}
	if calls != 1 {
		t.Errorf("%d calls", calls)
	}
}
