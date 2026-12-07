package config

import "testing"

func TestDemoSwitch(t *testing.T) {
	for _, c := range []struct {
		value string
		demo  bool
		fails bool
	}{
		{value: "", demo: false},
		{value: "1", demo: true},
		{value: "true", demo: true},
		{value: "TRUE", demo: true},
		{value: "0", demo: false},
		{value: "false", demo: false},
		{value: "yes", fails: true},
		{value: "on", fails: true},
		{value: "2", fails: true},
	} {
		t.Setenv("IS_DEMO", c.value)
		cfg, err := Load()
		if c.fails {
			if err == nil {
				t.Errorf("IS_DEMO=%q: started with demo %v, want an error", c.value, cfg.Demo)
			}
			continue
		}
		if err != nil {
			t.Errorf("IS_DEMO=%q: %v", c.value, err)
			continue
		}
		if cfg.Demo != c.demo {
			t.Errorf("IS_DEMO=%q: demo %v, want %v", c.value, cfg.Demo, c.demo)
		}
	}
}

func TestDefaults(t *testing.T) {
	t.Setenv("MONGODB_URI", "")
	t.Setenv("PORT", "")
	t.Setenv("IS_DEMO", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MongoURI != "mongodb://localhost:27017" || cfg.Port != "8080" || cfg.Demo {
		t.Errorf("defaults: %+v", cfg)
	}
}
