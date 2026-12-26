package dialog

import (
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/klka/candor/describe"
)

// The schema for the authors of other programs has the fields of the Go types.
func TestTheSchemaHasTheFieldsOfTheTypes(t *testing.T) {
	raw, err := os.ReadFile("../docs/host.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Defs map[string]struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{"tool": describe.Tool{}, "icon": describe.Icon{}, "kind": describe.Kind{}, "ability": describe.Ability{}, "dialog": describe.Dialog{},
		"profile": describe.Profile{}, "question": Question{}, "suggestion": Suggestion{}, "option": Option{}, "link": Link{}, "report": Report{}, "can": Can{},
		"step": stepMessage{}, "end": endMessage{}, "fault": fault{}} {
		var all, needed []string
		for f := range reflect.TypeOf(v).Fields() {
			tag, rest, _ := strings.Cut(f.Tag.Get("json"), ",")
			all = append(all, tag)
			if !strings.Contains(rest, "omitempty") {
				needed = append(needed, tag)
			}
		}
		slices.Sort(all)
		slices.Sort(needed)
		d := schema.Defs[name]
		if got := slices.Sorted(maps.Keys(d.Properties)); !slices.Equal(got, all) {
			t.Errorf("%s: the schema has %v, and the type %v", name, got, all)
		}
		if got := slices.Sorted(slices.Values(d.Required)); !slices.Equal(got, needed) {
			t.Errorf("%s: the schema needs %v, and the type always has %v", name, got, needed)
		}
	}
}
