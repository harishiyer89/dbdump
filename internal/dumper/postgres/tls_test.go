package postgres

import (
	"testing"

	"github.com/harishiyer89/dbdump/internal/config"
)

// Bug 0007: no silent plain-text fallback, and verification by default.

func TestConnConfigTLS(t *testing.T) {
	base := func(mode config.TLSMode) *Dumper {
		return &Dumper{hostname: "db.example", port: 5432, username: "u", password: "p@ss/word", tls: config.TLS{Mode: mode}}
	}

	cc, err := base(config.TLSDisable).connConfig("shop")
	if err != nil {
		t.Fatal(err)
	}
	if cc.TLSConfig != nil {
		t.Error("disable must not use TLS")
	}
	if cc.Database != "shop" || cc.User != "u" || cc.Password != "p@ss/word" || cc.Host != "db.example" || cc.Port != 5432 {
		t.Errorf("connection fields = %s@%s:%d/%s pw=%q", cc.User, cc.Host, cc.Port, cc.Database, cc.Password)
	}

	for _, mode := range []config.TLSMode{config.TLSRequire, config.TLSVerifyFull} {
		cc, err := base(mode).connConfig("shop")
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if cc.TLSConfig == nil {
			t.Fatalf("%s: TLSConfig is nil", mode)
		}
		if got := cc.TLSConfig.InsecureSkipVerify; got != (mode == config.TLSRequire) {
			t.Errorf("%s: InsecureSkipVerify = %v", mode, got)
		}
		for i, fb := range cc.Fallbacks {
			if fb.TLSConfig == nil {
				t.Errorf("%s: fallback %d is plain text -- the silent downgrade of bug 0007", mode, i)
			}
		}
	}
}
