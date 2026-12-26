// Package httpapi makes one HTTP call to a service and turns every failure of the transport into a
// refusal. The answer of the service, also a 4xx, goes back to the caller, because only the
// client of that service knows what it means.
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/klka/candor"
)

const (
	// Timeout is the limit of one call when the http.Client of the caller has none.
	Timeout = 30 * time.Second
	maxBody = 16 << 20
	// minToken is the length of the shortest token. A shorter text is in many answers by chance, and to
	// remove it there would destroy them.
	minToken = 8
)

// Client calls one service. It is safe for use by several goroutines.
type Client struct {
	service string
	base    *url.URL
	http    *http.Client
	source  candor.TokenSource
	sign    func(*http.Request, candor.Secret)
	trace   func(Trace)

	mu    sync.Mutex
	token candor.Secret
}

// Config describes a client.
type Config struct {
	Service string
	BaseURL string
	// HTTP is the client of the caller. Nil gives a new one.
	HTTP *http.Client
	// Token is read before the first call and then kept. Nil makes calls without a token. The token and
	// the value of the Authorization header are removed from every error text and from every answer, also
	// from its headers. So a token with fewer than 8 characters is refused.
	Token candor.TokenSource
	// Sign adds the token to a request. Nil sends it as a bearer token.
	Sign func(*http.Request, candor.Secret)
	// Trace is called after each request, for a person who looks for an error. It can be called by several
	// goroutines at the same time.
	Trace func(Trace)
}

// New checks the base URL. Plain http is allowed only for this machine, because the token would
// travel open.
func New(c Config) (*Client, error) {
	refuse := func(tried, cause, next string) error {
		r := candor.Refuse(candor.InvalidInput, tried, cause, next)
		r.Service = c.Service
		return r
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, refuse("use the address of the service", "the address is not a full https address without a user name", "give an address such as https://example.com")
	}
	if ip := net.ParseIP(u.Hostname()); u.Scheme == "http" && u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, refuse("use the address "+u.Redacted(), "plain http would send the token open", "use https")
	}
	hc := http.Client{Timeout: Timeout}
	if c.HTTP != nil {
		hc = *c.HTTP
		if hc.Timeout == 0 {
			hc.Timeout = Timeout
		}
	}
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != via[0].URL.Scheme || req.URL.Host != via[0].URL.Host || via[0].Method != http.MethodGet || len(via) > 5 {
			return errRedirect
		}
		return nil
	}
	if c.Sign == nil {
		c.Sign = func(r *http.Request, token candor.Secret) { r.Header.Set("Authorization", "Bearer "+token.Reveal()) }
	}
	return &Client{service: c.Service, base: u, http: &hc, source: c.Token, sign: c.Sign, trace: c.Trace}, nil
}

var errRedirect = errors.New("redirect refused")

// Request is one call.
type Request struct {
	// Tried is the action in words, for the refusal.
	Tried  string
	Method string
	// Path is added to the base URL. The caller escapes the parts of it.
	Path  string
	Query url.Values
	// Form, JSON or Body is the body. At most one is set. Body needs its Content-Type in Header.
	Form   url.Values
	JSON   any
	Body   []byte
	Header http.Header
	// Write says that the call changes something. When it gets no answer, the refusal is
	// OutcomeUnknown and not Network.
	Write bool
}

// Response is the whole answer of the service, with any status.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// RetryAfter returns the seconds of the Retry-After header, or zero.
func (r *Response) RetryAfter() int {
	v := strings.TrimSpace(r.Header.Get("Retry-After"))
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	if at, err := http.ParseTime(v); err == nil {
		return max(0, int(time.Until(at).Round(time.Second)/time.Second))
	}
	return 0
}

// Do makes the call. The error is always a refusal, and it means that no whole answer came. An answer
// with any status, also 4xx and 5xx, is a [Response] and no error, so read Status first.
func (c *Client) Do(ctx context.Context, r Request) (res *Response, err error) {
	token, err := c.secret(ctx)
	if err != nil {
		return nil, err
	}
	secrets := []candor.Secret{token}
	start := time.Now()
	defer func() { c.report(r, secrets, start, res, err) }()
	body, kind, err := encode(r)
	if err != nil {
		return nil, c.refuse(secrets, candor.InvalidInput, r, "the input cannot be sent: "+err.Error(), "correct the input", err)
	}
	u := *c.base
	target, err := url.Parse(strings.TrimSuffix(u.EscapedPath(), "/") + r.Path)
	if err != nil {
		return nil, c.refuse(secrets, candor.InvalidInput, r, "the input does not make a valid address", "correct the input", err)
	}
	u.Path, u.RawPath, u.RawQuery = target.Path, target.RawPath, r.Query.Encode()
	var sent atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteHeaders: func() { sent.Store(true) }})
	req, err := http.NewRequestWithContext(ctx, r.Method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, c.refuse(secrets, candor.InvalidInput, r, "the request cannot be built", "correct the input", err)
	}
	maps.Copy(req.Header, r.Header)
	req.Header.Set("Accept", "application/json")
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	if !token.Empty() {
		c.sign(req, token)
		// The header can hold the token in another form, for example with a user name in base64.
		_, value, _ := strings.Cut(req.Header.Get("Authorization"), " ")
		if len(value) >= minToken {
			secrets = append(secrets, candor.NewSecret(value))
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, errRedirect) {
			return nil, c.refuse(secrets, candor.ServiceRefused, r, "the service sent the call to another address, and the token does not go there", "check the address of the service", err)
		}
		return nil, c.silent(secrets, r, sent.Load(), err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, c.silent(secrets, r, true, err)
	}
	if len(raw) > maxBody {
		return nil, c.refuse(secrets, tooBig(r), r, fmt.Sprintf("the answer is larger than %d MB", maxBody>>20), "ask for less", nil)
	}
	header := http.Header{}
	for k, values := range resp.Header {
		for _, v := range values {
			header[k] = append(header[k], scrub(v, secrets))
		}
	}
	return &Response{Status: resp.StatusCode, Header: header, Body: []byte(scrub(string(raw), secrets))}, nil
}

// secret reads the token once. A failure is not kept, so the next call tries again.
func (c *Client) secret(ctx context.Context) (candor.Secret, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.source == nil || !c.token.Empty() {
		return c.token, nil
	}
	token, err := c.source(ctx)
	if err != nil {
		r, ok := candor.AsRefusal(err)
		if !ok {
			// The text of an unknown error can hold a secret.
			r = candor.Refuse(candor.TokenMissing, "get the token", "the source of the token failed", "correct the source of the token")
		}
		r.Service = c.service
		return candor.Secret{}, r
	}
	if len(token.Reveal()) < minToken {
		r := candor.Refuse(candor.InvalidInput, "get the token", fmt.Sprintf("the token has fewer than %d characters, so it is not a whole token", minToken), "check what the source of the token gives")
		r.Service = c.service
		return candor.Secret{}, r
	}
	c.token = token
	return token, nil
}

func tooBig(r Request) candor.Code {
	if r.Write {
		return candor.OutcomeUnknown
	}
	return candor.TooLarge
}

// silent is the refusal for a call that got no whole answer.
func (c *Client) silent(secrets []candor.Secret, r Request, sent bool, err error) error {
	why := "the connection failed"
	var ue *url.Error
	if errors.As(err, &ue) {
		why = ue.Err.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) || (ue != nil && ue.Timeout()) {
		why = "no answer in time"
	}
	if r.Write && sent {
		return c.refuse(secrets, candor.OutcomeUnknown, r, "the write was sent, and then the answer did not arrive: "+why, "read the target; send again only if the write is not there", err)
	}
	return c.refuse(secrets, candor.Network, r, why, "check the network and the address "+c.base.Scheme+"://"+c.base.Host, err)
}

func (c *Client) refuse(secrets []candor.Secret, code candor.Code, r Request, cause, next string, err error) error {
	ref := candor.Refuse(code, scrub(r.Tried, secrets), scrub(cause, secrets), next)
	ref.Service = c.service
	// The error itself can hold the token, so only its class stays.
	for _, class := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, class) {
			ref = ref.Because(class)
		}
	}
	return ref
}

func scrub(s string, secrets []candor.Secret) string {
	for _, k := range secrets {
		s = k.Scrub(s)
	}
	return s
}

func encode(r Request) ([]byte, string, error) {
	switch {
	case r.JSON != nil:
		raw, err := json.Marshal(r.JSON)
		return raw, "application/json; charset=utf-8", err
	case r.Form != nil:
		return []byte(r.Form.Encode()), "application/x-www-form-urlencoded", nil
	}
	return r.Body, "", nil
}

// Handler makes an http.Handler the transport of an http.Client, so a fake service needs no port.
type Handler struct{ http.Handler }

func (h Handler) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	if t := httptrace.ContextClientTrace(req.Context()); t != nil && t.WroteHeaders != nil {
		t.WroteHeaders()
	}
	w := &recorder{header: http.Header{}, status: http.StatusOK}
	h.ServeHTTP(w, req)
	return &http.Response{Status: http.StatusText(w.status), StatusCode: w.status, Header: w.header, Body: io.NopCloser(&w.body), Request: req,
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1}, nil
}

type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *recorder) Header() http.Header         { return w.header }
func (w *recorder) WriteHeader(status int)      { w.status = status }
func (w *recorder) Write(p []byte) (int, error) { return w.body.Write(p) }
