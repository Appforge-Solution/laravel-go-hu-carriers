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
	// Carrier defines parcel registration, labels, cancellation, tracking and pickup points.
	Carrier = parcel.Carrier
	// ParcelRequest describes one shipment with amounts in whole Hungarian forints.
	ParcelRequest = parcel.ParcelRequest
	// Parcel contains the carrier ID, tracking number and any label issued at registration.
	Parcel = parcel.Parcel
	// Address holds contact and postal details for a sender or recipient.
	Address = parcel.Address
	// Event describes a tracking scan with both normalized and carrier-specific details.
	Event = parcel.Event
	// Status is a shipment state shared across carriers.
	Status = parcel.Status
	// PickupPoint identifies a collection location or parcel locker.
	PickupPoint = parcel.PickupPoint
	// Error describes a failed operation with carrier and protocol details.
	Error = parcel.Error
)

const (
	// Pending means the parcel is awaiting processing.
	Pending = parcel.Pending
	// LabelCreated means a shipping label has been issued.
	LabelCreated = parcel.LabelCreated
	// InTransit means the parcel is moving through the carrier's network.
	InTransit = parcel.InTransit
	// OutForDelivery means the parcel is on its final delivery route.
	OutForDelivery = parcel.OutForDelivery
	// ReadyForPickup means the recipient can collect the parcel.
	ReadyForPickup = parcel.ReadyForPickup
	// Delivered means the parcel has reached the recipient.
	Delivered = parcel.Delivered
	// Returned means the parcel has been sent back to the sender.
	Returned = parcel.Returned
	// Cancelled means the shipment was cancelled.
	Cancelled = parcel.Cancelled
	// Exception marks a delivery problem reported by the carrier.
	Exception = parcel.Exception
	// Unknown marks a carrier code without a recognized status.
	Unknown = parcel.Unknown
)

var (
	// ErrConfiguration indicates missing or invalid account or endpoint settings.
	ErrConfiguration = parcel.ErrConfiguration
	// ErrInvalidRequest indicates invalid parcel data or an invalid identifier.
	ErrInvalidRequest = parcel.ErrInvalidRequest
	// ErrInvalidResponse indicates an unusable or inconsistent carrier response.
	ErrInvalidResponse = parcel.ErrInvalidResponse
	// ErrRejected indicates an HTTP or API rejection by the carrier.
	ErrRejected = parcel.ErrRejected
	// ErrTransport indicates a failure sending the request or reading the response.
	ErrTransport = parcel.ErrTransport
)

// NewParcel starts a shipment request with the given merchant reference.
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

// NewManager builds reusable clients for the default and named carrier accounts.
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

// GLS returns the default MyGLS client.
func (m *Manager) GLS() *gls.Client { return m.gls }

// MPL returns the default Magyar Posta client.
func (m *Manager) MPL() *mpl.Client { return m.mpl }

// Foxpost returns the default Foxpost client.
func (m *Manager) Foxpost() *foxpost.Client { return m.foxpost }

// Packeta returns the default Packeta client.
func (m *Manager) Packeta() *packeta.Client { return m.packeta }

// GLSAccount returns the named MyGLS client or an error wrapping [ErrConfiguration].
func (m *Manager) GLSAccount(name string) (*gls.Client, error) { return lookup(m.glsAccounts, name) }

// MPLAccount returns the named MPL client or an error wrapping [ErrConfiguration].
func (m *Manager) MPLAccount(name string) (*mpl.Client, error) { return lookup(m.mplAccounts, name) }

// FoxpostAccount returns the named Foxpost client or an error wrapping [ErrConfiguration].
func (m *Manager) FoxpostAccount(name string) (*foxpost.Client, error) {
	return lookup(m.foxpostAccounts, name)
}

// PacketaAccount returns the named Packeta client or an error wrapping [ErrConfiguration].
func (m *Manager) PacketaAccount(name string) (*packeta.Client, error) {
	return lookup(m.packetaAccounts, name)
}
