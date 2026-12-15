// Package parcel defines the shared contract used by all carrier clients.
package parcel

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Carrier uses Parcel.ID for label and deletion, and TrackingNumber for tracking.
// Track returns the most recent event first.
type Carrier interface {
	CreateParcel(context.Context, ParcelRequest) (Parcel, error)
	GetLabel(ctx context.Context, id string) ([]byte, error)
	DeleteParcel(ctx context.Context, id string) error
	Track(ctx context.Context, trackingNumber string) ([]Event, error)
	PickupPoints(context.Context) ([]PickupPoint, error)
}

type Status string

const (
	Pending        Status = "pending"
	LabelCreated   Status = "label_created"
	InTransit      Status = "in_transit"
	OutForDelivery Status = "out_for_delivery"
	ReadyForPickup Status = "ready_for_pickup"
	Delivered      Status = "delivered"
	Returned       Status = "returned"
	Cancelled      Status = "cancelled"
	Exception      Status = "exception"
	Unknown        Status = "unknown"
)

type Event struct {
	Status                      Status
	Code, Description, Location string
	At                          time.Time
}

type Parcel struct {
	ID, TrackingNumber string
	Label              []byte // Populated when the carrier prints during registration.
}

type Address struct {
	Name, Email, Phone                           string
	Street, HouseNumber, City, Postcode, Country string
	// Set these explicitly for Packeta to avoid guessing family name order.
	FirstName, LastName string
}

func (a Address) Line() string { return strings.TrimSpace(a.Street + " " + a.HouseNumber) }
func (a Address) CountryCode() string {
	if a.Country == "" {
		return "HU"
	}
	return strings.ToUpper(a.Country)
}

type PickupPoint struct {
	ID, Name, Street, City, Postcode string
	Locker                           bool
}

// ParcelRequest describes one parcel. Currency amounts are whole Hungarian forints.
type ParcelRequest struct {
	Reference                     string
	Sender, Recipient             Address
	Point                         PickupPoint
	WeightGrams, CODHUF, ValueHUF int
	Content                       string
	Size                          string    // Foxpost locker size
	PickupDate                    time.Time // GLS, defaults to now
}

func NewParcel(reference string) ParcelRequest             { return ParcelRequest{Reference: reference} }
func (p ParcelRequest) From(a Address) ParcelRequest       { p.Sender = a; return p }
func (p ParcelRequest) To(a Address) ParcelRequest         { p.Recipient = a; return p }
func (p ParcelRequest) At(point PickupPoint) ParcelRequest { p.Point = point; return p }
func (p ParcelRequest) Weighing(grams int) ParcelRequest   { p.WeightGrams = grams; return p }
func (p ParcelRequest) WithCOD(huf int) ParcelRequest      { p.CODHUF = huf; return p }
func (p ParcelRequest) WithValue(huf int) ParcelRequest    { p.ValueHUF = huf; return p }
func (p ParcelRequest) WithSize(size string) ParcelRequest { p.Size = size; return p }

var (
	ErrInvalidRequest  = errors.New("invalid parcel request")
	ErrConfiguration   = errors.New("invalid carrier configuration")
	ErrInvalidResponse = errors.New("invalid carrier response")
	ErrRejected        = errors.New("carrier rejected request")
	ErrTransport       = errors.New("carrier transport failure")
)

// Error retains machine-readable details without embedding URLs, credentials or response bodies.
type Error struct {
	Carrier, Operation string
	HTTPStatus         int
	Code               string
	Err                error
}

func (e *Error) Error() string {
	detail := ""
	if e.HTTPStatus != 0 {
		detail = fmt.Sprintf(" (HTTP %d)", e.HTTPStatus)
	}
	return fmt.Sprintf("%s %s%s: %v", e.Carrier, e.Operation, detail, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

func (p ParcelRequest) Validate() error {
	switch {
	case strings.TrimSpace(p.Reference) == "":
		return fmt.Errorf("%w: reference required", ErrInvalidRequest)
	case strings.TrimSpace(p.Recipient.Name) == "" && (strings.TrimSpace(p.Recipient.FirstName) == "" || strings.TrimSpace(p.Recipient.LastName) == ""):
		return fmt.Errorf("%w: recipient name required", ErrInvalidRequest)
	case p.WeightGrams <= 0 || p.CODHUF < 0 || p.ValueHUF < 0:
		return fmt.Errorf("%w: check weight and amounts", ErrInvalidRequest)
	case p.Point != (PickupPoint{}) && strings.TrimSpace(p.Point.ID) == "":
		return fmt.Errorf("%w: missing pickup point ID", ErrInvalidRequest)
	}
	return nil
}

func (a Address) FullName() string {
	if a.Name != "" {
		return a.Name
	}
	return strings.TrimSpace(a.FirstName + " " + a.LastName)
}

func (a Address) HasStreet() bool {
	return strings.TrimSpace(a.Street) != "" && strings.TrimSpace(a.City) != "" && strings.TrimSpace(a.Postcode) != ""
}
