// Package hucarriers provides a unified Go shipping API for Hungary's four major
// parcel carriers: GLS Hungary (MyGLS), MPL (Magyar Posta API v2), Foxpost, and Packeta.
// The optional Laravel Go integration lives in the laravelcarriers subpackage.
package hucarriers

import (
	"fmt"

	"github.com/Appforge-Solution/laravel-go-hu-carriers/foxpost"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/gls"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/mpl"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/packeta"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/parcel"
)

type (
	Carrier       = parcel.Carrier
	ParcelRequest = parcel.ParcelRequest
	Parcel        = parcel.Parcel
	Address       = parcel.Address
	Event         = parcel.Event
	Status        = parcel.Status
	PickupPoint   = parcel.PickupPoint
	Error         = parcel.Error
)

const (
	Pending        = parcel.Pending
	LabelCreated   = parcel.LabelCreated
	InTransit      = parcel.InTransit
	OutForDelivery = parcel.OutForDelivery
	ReadyForPickup = parcel.ReadyForPickup
	Delivered      = parcel.Delivered
	Returned       = parcel.Returned
	Cancelled      = parcel.Cancelled
	Exception      = parcel.Exception
	Unknown        = parcel.Unknown
)

var (
	ErrConfiguration   = parcel.ErrConfiguration
	ErrInvalidRequest  = parcel.ErrInvalidRequest
	ErrInvalidResponse = parcel.ErrInvalidResponse
	ErrRejected        = parcel.ErrRejected
	ErrTransport       = parcel.ErrTransport
)

func NewParcel(reference string) ParcelRequest { return parcel.NewParcel(reference) }

// Config contains default accounts and optional named accounts, keyed by local name.
type Config struct {
	GLS             gls.Config
	MPL             mpl.Config
	Foxpost         foxpost.Config
	Packeta         packeta.Config
	GLSAccounts     map[string]gls.Config
	MPLAccounts     map[string]mpl.Config
	FoxpostAccounts map[string]foxpost.Config
	PacketaAccounts map[string]packeta.Config
}

// Manager owns reusable clients. It never falls back to another account.
type Manager struct {
	gls             *gls.Client
	mpl             *mpl.Client
	foxpost         *foxpost.Client
	packeta         *packeta.Client
	glsAccounts     map[string]*gls.Client
	mplAccounts     map[string]*mpl.Client
	foxpostAccounts map[string]*foxpost.Client
	packetaAccounts map[string]*packeta.Client
}

func accounts[C, T any](configs map[string]C, newClient func(C) *T) map[string]*T {
	clients := make(map[string]*T, len(configs))
	for name, cfg := range configs {
		clients[name] = newClient(cfg)
	}
	return clients
}

func lookup[T any](clients map[string]*T, name string) (*T, error) {
	if client, ok := clients[name]; ok {
		return client, nil
	}
	return nil, fmt.Errorf("%w: unknown account", ErrConfiguration)
}

func NewManager(cfg Config) *Manager {
	return &Manager{
		gls:             gls.New(cfg.GLS),
		mpl:             mpl.New(cfg.MPL),
		foxpost:         foxpost.New(cfg.Foxpost),
		packeta:         packeta.New(cfg.Packeta),
		glsAccounts:     accounts(cfg.GLSAccounts, gls.New),
		mplAccounts:     accounts(cfg.MPLAccounts, mpl.New),
		foxpostAccounts: accounts(cfg.FoxpostAccounts, foxpost.New),
		packetaAccounts: accounts(cfg.PacketaAccounts, packeta.New),
	}
}

func (m *Manager) GLS() *gls.Client                            { return m.gls }
func (m *Manager) MPL() *mpl.Client                            { return m.mpl }
func (m *Manager) Foxpost() *foxpost.Client                    { return m.foxpost }
func (m *Manager) Packeta() *packeta.Client                    { return m.packeta }
func (m *Manager) GLSAccount(name string) (*gls.Client, error) { return lookup(m.glsAccounts, name) }
func (m *Manager) MPLAccount(name string) (*mpl.Client, error) { return lookup(m.mplAccounts, name) }
func (m *Manager) FoxpostAccount(name string) (*foxpost.Client, error) {
	return lookup(m.foxpostAccounts, name)
}

func (m *Manager) PacketaAccount(name string) (*packeta.Client, error) {
	return lookup(m.packetaAccounts, name)
}
