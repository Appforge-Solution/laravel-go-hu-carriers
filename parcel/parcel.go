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
	// CreateParcel registers a shipment and returns its carrier identifiers.
	CreateParcel(context.Context, ParcelRequest) (Parcel, error)
	// GetLabel returns the label bytes for a parcel ID.
	GetLabel(ctx context.Context, id string) ([]byte, error)
	// DeleteParcel requests cancellation by parcel ID.
	DeleteParcel(ctx context.Context, id string) error
	// Track lists scans for a tracking number, newest first.
	Track(ctx context.Context, trackingNumber string) ([]Event, error)
	// PickupPoints lists the carrier’s collection points and lockers.
	PickupPoints(context.Context) ([]PickupPoint, error)
}

// Status is the carrier-independent state of a parcel.
type Status string

const (
	// Pending means the parcel is awaiting processing.
	Pending Status = "pending"
	// LabelCreated means a shipping label has been issued.
	LabelCreated Status = "label_created"
	// InTransit means the parcel is moving through the carrier's network.
	InTransit Status = "in_transit"
	// OutForDelivery means the parcel is on its final delivery route.
	OutForDelivery Status = "out_for_delivery"
	// ReadyForPickup means the recipient can collect the parcel.
	ReadyForPickup Status = "ready_for_pickup"
	// Delivered means the parcel has reached the recipient.
	Delivered Status = "delivered"
	// Returned means the parcel has been sent back to the sender.
	Returned Status = "returned"
	// Cancelled means the shipment was cancelled.
	Cancelled Status = "cancelled"
	// Exception marks a delivery problem reported by the carrier.
	Exception Status = "exception"
	// Unknown marks a carrier code without a recognized status.
	Unknown Status = "unknown"
)

// Event records a tracking scan with its original code and normalized status.
type Event struct {
	Status                      Status
	Code, Description, Location string
	At                          time.Time
}

// Parcel holds the ID for label and deletion requests, tracking number and optional label.
type Parcel struct {
	ID, TrackingNumber string
	Label              []byte // Populated when the carrier prints during registration.
}

// Address contains contact and postal details for a sender or recipient.
type Address struct {
	Name, Email, Phone                           string
	Street, HouseNumber, City, Postcode, Country string
	// Set these explicitly for Packeta to avoid guessing family name order.
	FirstName, LastName string
}

// Line joins the street and house number and trims surrounding whitespace.
func (a Address) Line() string { return strings.TrimSpace(a.Street + " " + a.HouseNumber) }

// CountryCode returns the uppercase country code, defaulting to HU.
func (a Address) CountryCode() string {
	if a.Country == "" {
		return "HU"
	}
	return strings.ToUpper(a.Country)
}

// PickupPoint identifies a carrier collection point and whether it is a locker.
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

// NewParcel starts a request with the merchant's shipment reference.
func NewParcel(reference string) ParcelRequest { return ParcelRequest{Reference: reference} }

// From returns a copy with the sender address set.
func (p ParcelRequest) From(a Address) ParcelRequest { p.Sender = a; return p }

// To returns a copy with the recipient address set.
func (p ParcelRequest) To(a Address) ParcelRequest { p.Recipient = a; return p }

// At returns a copy addressed to the given pickup point or locker.
func (p ParcelRequest) At(point PickupPoint) ParcelRequest { p.Point = point; return p }

// Weighing returns a copy with the parcel weight set in grams.
func (p ParcelRequest) Weighing(grams int) ParcelRequest { p.WeightGrams = grams; return p }

// WithCOD returns a copy with a cash-on-delivery amount in whole forints.
func (p ParcelRequest) WithCOD(huf int) ParcelRequest { p.CODHUF = huf; return p }

// WithValue returns a copy with the declared parcel value in whole forints.
func (p ParcelRequest) WithValue(huf int) ParcelRequest { p.ValueHUF = huf; return p }

// WithSize returns a copy with the Foxpost locker size set.
func (p ParcelRequest) WithSize(size string) ParcelRequest { p.Size = size; return p }

var (
	// ErrInvalidRequest indicates invalid parcel data or an invalid identifier.
	ErrInvalidRequest = errors.New("invalid parcel request")
	// ErrConfiguration indicates missing or invalid account or endpoint settings.
	ErrConfiguration = errors.New("invalid carrier configuration")
	// ErrInvalidResponse indicates an unusable or inconsistent carrier response.
	ErrInvalidResponse = errors.New("invalid carrier response")
	// ErrRejected indicates an HTTP or API rejection by the carrier.
	ErrRejected = errors.New("carrier rejected request")
	// ErrTransport indicates a failure sending the request or reading the response.
	ErrTransport = errors.New("carrier transport failure")
)

// Error retains machine-readable details without embedding URLs, credentials or response bodies.
type Error struct {
	Carrier, Operation string
	HTTPStatus         int
	Code               string
	Err                error
}

// Error summarizes the carrier, operation, HTTP status when available and underlying error.
func (e *Error) Error() string {
	detail := ""
	if e.HTTPStatus != 0 {
		detail = fmt.Sprintf(" (HTTP %d)", e.HTTPStatus)
	}
	return fmt.Sprintf("%s %s%s: %v", e.Carrier, e.Operation, detail, e.Err)
}

// Unwrap returns the underlying error for use with errors.Is and errors.As.
func (e *Error) Unwrap() error { return e.Err }

// Validate checks the reference, recipient name, weight, amounts and optional pickup point ID.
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

// FullName returns Name when supplied, otherwise the joined first and last names.
func (a Address) FullName() string {
	if a.Name != "" {
		return a.Name
	}
	return strings.TrimSpace(a.FirstName + " " + a.LastName)
}

// HasStreet reports whether the street, city and postcode are all present.
func (a Address) HasStreet() bool {
	return strings.TrimSpace(a.Street) != "" && strings.TrimSpace(a.City) != "" && strings.TrimSpace(a.Postcode) != ""
}
