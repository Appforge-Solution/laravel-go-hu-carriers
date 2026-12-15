package hucarriers_test

import (
	"errors"
	"testing"

	hu "github.com/Appforge-Solution/laravel-go-hu-carriers"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/foxpost"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/gls"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/mpl"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/packeta"
)

func TestAccountIsolation(t *testing.T) {
	cfg := hu.Config{
		GLSAccounts:     map[string]gls.Config{"secondary": {}},
		MPLAccounts:     map[string]mpl.Config{"secondary": {}},
		FoxpostAccounts: map[string]foxpost.Config{"secondary": {}},
		PacketaAccounts: map[string]packeta.Config{"secondary": {}},
	}
	mgr := hu.NewManager(cfg)
	delete(cfg.GLSAccounts, "secondary")
	g, e1 := mgr.GLSAccount("secondary")
	m, e2 := mgr.MPLAccount("secondary")
	f, e3 := mgr.FoxpostAccount("secondary")
	p, e4 := mgr.PacketaAccount("secondary")
	if err := errors.Join(e1, e2, e3, e4); err != nil {
		t.Fatal(err)
	}
	if g == mgr.GLS() || m == mgr.MPL() || f == mgr.Foxpost() || p == mgr.Packeta() {
		t.Fatal("named account reused default client")
	}
	if other, err := mgr.MPLAccount("secondary"); other != m || err != nil {
		t.Fatal("client was not reused")
	}
	for _, c := range []hu.Carrier{g, m, f, p} {
		if _, err := c.GetLabel(t.Context(), "123"); !errors.Is(err, hu.ErrConfiguration) {
			t.Fatal(err)
		}
	}
	if _, err := mgr.GLSAccount("typo"); !errors.Is(err, hu.ErrConfiguration) {
		t.Fatal(err)
	}
}
