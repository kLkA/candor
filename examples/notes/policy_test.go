package notes_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/klka/candor"
	"github.com/klka/candor/examples/notes"
	"github.com/klka/candor/httpapi"
)

func Example_policy() {
	ctx := context.Background()
	shopping := candor.ConfirmFunc(func(_ context.Context, p *candor.Plan) (candor.Answer, error) {
		for _, c := range p.Changes {
			if !strings.HasPrefix(c.To, "buy ") {
				return candor.Answer{Reason: "this program writes only the shopping list"}, nil
			}
		}
		return candor.Answer{Yes: true}, nil
	})
	client, err := notes.New(notes.Config{URL: "http://localhost", Token: candor.StaticToken("demo-token-full"), Confirm: shopping,
		HTTP: &http.Client{Transport: httpapi.Handler{Handler: notes.Fake()}}})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, text := range []string{"buy bread", "call the bank"} {
		plan, err := client.PlanSet(ctx, "1", text)
		if err != nil {
			fmt.Println(err)
			return
		}
		note, err := client.Apply(ctx, plan)
		if r, ok := candor.AsRefusal(err); ok {
			fmt.Println(r.Code, "-", r.Cause)
			continue
		}
		fmt.Println(note.Body)
	}
	// Output:
	// buy bread
	// not_confirmed - the answer was no: this program writes only the shopping list
}
