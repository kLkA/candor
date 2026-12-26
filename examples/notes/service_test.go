package notes_test

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/klka/candor"
	"github.com/klka/candor/examples/notes"
	"github.com/klka/candor/httpapi"
)

// applier is a small service that holds the token, the ledger and Apply. An agent can only send it the
// input of a plan, and later the plan with the approval of a person. A real one keeps the notes about
// plans in a candor.Store and asks who calls it.
func applier(cfg notes.Config, people candor.Verifier) http.Handler {
	cfg.Ledger = &candor.MemoryLedger{}
	answer := func(w http.ResponseWriter, v any, err error) {
		if r, ok := candor.AsRefusal(err); ok {
			w.WriteHeader(http.StatusConflict)
			v = r
		} else if err != nil {
			http.Error(w, "the service failed", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /plan", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID, Text string }
		client, err := notes.New(cfg)
		if err != nil || json.NewDecoder(r.Body).Decode(&in) != nil {
			http.Error(w, "send an id and a text", http.StatusBadRequest)
			return
		}
		p, err := client.PlanSet(r.Context(), in.ID, in.Text)
		answer(w, p, err)
	})
	mux.HandleFunc("POST /apply", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Plan     *candor.Plan
			Approval *candor.Approval
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Plan == nil {
			http.Error(w, "send a plan and an approval", http.StatusBadRequest)
			return
		}
		mine := cfg
		mine.Confirm = candor.ConfirmApproval{Approval: in.Approval, Verifier: people}
		client, err := notes.New(mine)
		if err != nil {
			answer(w, nil, err)
			return
		}
		n, err := client.Apply(r.Context(), in.Plan)
		answer(w, n, err)
	})
	return mux
}

func Example_ownService() {
	public, private, _ := ed25519.GenerateKey(nil)
	service := applier(notes.Config{URL: "http://localhost", Token: candor.StaticToken("demo-token-full"),
		HTTP: &http.Client{Transport: httpapi.Handler{Handler: notes.Fake()}}}, candor.Approvers{"ana": public})
	post := func(path string, body any) []byte {
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		service.ServeHTTP(w, httptest.NewRequest("POST", path, bytes.NewReader(raw)))
		return w.Body.Bytes()
	}
	var plan candor.Plan // the agent asks for a plan
	_ = json.Unmarshal(post("/plan", map[string]string{"ID": "1", "Text": "buy bread"}), &plan)
	approval, _ := candor.NewApproval(candor.PlanOptions{}, &plan, "ana", private) // the person signs it elsewhere

	for _, a := range []*candor.Approval{nil, approval, approval} {
		var got struct{ Code, Text string }
		_ = json.Unmarshal(post("/apply", map[string]any{"Plan": plan, "Approval": a}), &got)
		fmt.Println(strings.TrimSpace(got.Code + " " + got.Text))
	}
	// Output:
	// not_confirmed
	// buy bread
	// already_applied
}
