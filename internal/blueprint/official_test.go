package blueprint

import (
	"sort"
	"strings"
	"testing"

	"github.com/hostdeck/hostdeck/blueprints"
)

var officialIDs = []string{
	"7-days-to-die", "ark-asa", "cs2", "enshrouded", "fivem", "garrys-mod", "minecraft-bedrock",
	"minecraft-fabric", "minecraft-forge", "minecraft-paper", "minecraft-vanilla", "palworld",
	"project-zomboid", "redm", "rust", "satisfactory", "steamcmd-generic", "terraria-tmodloader",
	"valheim", "velocity",
}

func TestOfficialBlueprintsLoad(t *testing.T) {
	bps, err := Load(blueprints.FS)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var ids []string
	for _, b := range bps {
		ids = append(ids, b.ID)
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != strings.Join(officialIDs, ",") {
		t.Fatalf("ids = %v\nwant %v", ids, officialIDs)
	}
	for _, b := range bps {
		b := b
		t.Run(b.ID, func(t *testing.T) {
			if b.Description == "" || b.Icon == "" {
				t.Error("description and icon are required for the UI")
			}
			if len(b.Ports) == 0 {
				t.Error("no ports")
			}
			if b.Start.ReadyPattern == "" && b.ID != "ark-asa" && b.ID != "steamcmd-generic" {
				t.Error("no readyPattern")
			}
			for _, k := range b.Keys {
				if !strings.HasPrefix(k.URL, "https://") {
					t.Errorf("key %s: url must be https", k.ID)
				}
			}
			for _, a := range b.Agreements {
				if !strings.HasPrefix(a.URL, "https://") {
					t.Errorf("agreement %s: url must be https", a.ID)
				}
			}
			// Render the start command for every supported OS with default values.
			data := b.dryData()
			for _, osName := range b.OS {
				data["os"] = osName
				c := b.Start.command(osName)
				exe, err := render(c.Exe, data, nil)
				if err != nil || (strings.TrimSpace(exe) == "" && b.ID != "steamcmd-generic") {
					t.Errorf("%s exe: %q %v", osName, exe, err)
				}
				for i, a := range c.Args {
					if _, err := render(strings.TrimPrefix(a, "..."), data, nil); err != nil {
						t.Errorf("%s arg %d: %v", osName, i, err)
					}
				}
			}
			// Defaults must pass input validation once required secrets are given.
			vars := map[string]string{}
			for _, v := range b.Variables {
				if v.Required && v.Default == "" {
					vars[v.Key] = "secret123"
				}
			}
			if b.ID == "steamcmd-generic" {
				vars["app_id"], vars["exe"] = "896660", "valheim_server.exe"
			}
			agr := map[string]bool{}
			for _, a := range b.Agreements {
				agr[a.ID] = true
			}
			keys := map[string]string{}
			for _, k := range b.Keys {
				if k.Required {
					keys[k.ID] = "cfxk_abcdefghijklmnop_ABC123"
				}
			}
			if err := b.ValidateInput(vars, agr, keys); err != nil {
				t.Errorf("defaults do not validate: %v", err)
			}
		})
	}
}
