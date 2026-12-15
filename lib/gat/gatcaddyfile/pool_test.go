package gatcaddyfile

import (
	"encoding/json"
	"testing"

	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"

	"gfx.cafe/gfx/pggat/lib/gat/handlers/pool"
)

func TestPoolClassify(t *testing.T) {
	for _, tt := range []struct {
		name      string
		directive string
		want      string
		wantErr   bool
	}{
		{name: "default omitted", directive: "pool hybrid"},
		{name: "opt in", directive: "pool hybrid {\nclassify\nidle_timeout 1m\n}", want: "true"},
		{name: "boolean argument", directive: "pool hybrid {\nclassify false\n}", wantErr: true},
		{name: "trailing directive", directive: "pool hybrid {\nclassify track timezone\n}", wantErr: true},
		{name: "extra argument", directive: "pool hybrid {\nidle_timeout 1m classify\n}", wantErr: true},
		{name: "inline", directive: "pool hybrid classify", wantErr: true},
		{name: "basic", directive: "pool basic {\nclassify\n}", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := caddyfile.NewTestDispenser("pool {\n" + tt.directive + "\n}")
			d.Next()
			module, err := UnmarshalModule(d, Handler, nil)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("accepted %q", tt.directive)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			config := make(map[string]json.RawMessage)
			if err := json.Unmarshal(module.(*pool.Module).Pool, &config); err != nil {
				t.Fatal(err)
			}
			if string(config["pool"]) != `"hybrid"` {
				t.Fatalf("expected hybrid pool, got %s", config["pool"])
			}
			if got := string(config["classify"]); got != tt.want {
				t.Fatalf("classify = %q, want %q", got, tt.want)
			}
		})
	}
}
