package notes

import (
	"context"
	"net/http"

	"github.com/klka/candor"
	"github.com/klka/candor/cli"
	"github.com/klka/candor/httpapi"
)

func client(c *cli.Call) (*Client, error) {
	s, err := c.Store()
	if err != nil {
		return nil, err
	}
	cfg := Config{URL: c.Getenv("NOTES_URL"), Token: c.Token(), Confirm: c.Confirmer(), Ledger: s, Plans: c.Plans, Trace: c.Trace()}
	if c.Demo != "" {
		cfg.URL, cfg.Token = "http://localhost", candor.StaticToken("demo-token-"+c.Demo)
		cfg.HTTP = &http.Client{Transport: httpapi.Handler{Handler: Fake()}}
	}
	return New(cfg)
}

// Program is the command line program over the client.
var Program = cli.Program{
	Name: "notes", About: "an example client of an invented service", Version: candor.Version, Demos: []string{"full", "reader", "expired", "busy"},
	Variables: []cli.Variable{{Name: "NOTES_URL", Help: "address of the service"}},
	Commands: append([]cli.Command{
		{Name: "check", Help: "who am I, and what works", Run: cli.With(client, func(ctx context.Context, _ *cli.Call, n *Client) (cli.Result, error) {
			return cli.Return(n.Check(ctx))
		})},
		{Name: "get", Args: "<id>", Help: "read a note", Example: "1", MinArgs: 1, MaxArgs: 1, Run: cli.With(client, func(ctx context.Context, c *cli.Call, n *Client) (cli.Result, error) {
			return cli.Return(n.Get(ctx, c.Args[0]))
		})},
		{Name: "plan set", Args: "<id> <text>", Help: "plan a new text of a note", Example: `1 "buy bread"`, MinArgs: 2, MaxArgs: 2, Run: cli.With(client, func(ctx context.Context, c *cli.Call, n *Client) (cli.Result, error) {
			return c.Keep(n.PlanSet(ctx, c.Args[0], c.Args[1]))
		})},
	}, cli.PlanCommands("run a plan, after a confirmation", client, (*Client).Apply)...),
}
