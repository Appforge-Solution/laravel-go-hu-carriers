// Package packeta implements the Packeta XML REST API and branch and box feeds.
package packeta

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Appforge-Solution/laravel-go-hu-carriers/internal/wire"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/parcel"
)

// Config sets the API password, pickup feed key, sender and endpoint overrides.
type Config struct {
	APIPassword, APIKey, Sender string
	BaseURL, FeedURL            string
	HTTPClient                  *http.Client
}

// Client handles Packeta shipments and pickup point feeds for one account.
type Client struct {
	cfg Config
	api wire.API
}

var _ parcel.Carrier = (*Client)(nil)

// New creates a Packeta client with default API and feed URLs unless overridden.
func New(cfg Config) *Client {
	cfg.BaseURL = cmp.Or(cfg.BaseURL, "https://www.zasilkovna.cz")
	cfg.FeedURL = cmp.Or(cfg.FeedURL, "https://pickup-point.api.packeta.com")
	return &Client{cfg, wire.New("packeta", cfg.HTTPClient)}
}

type attributes struct {
	Number    string `xml:"number"`
	Name      string `xml:"name"`
	Surname   string `xml:"surname"`
	Email     string `xml:"email,omitempty"`
	Phone     string `xml:"phone,omitempty"`
	AddressID string `xml:"addressId"`
	Value     int    `xml:"value"`
	Currency  string `xml:"currency"`
	COD       int    `xml:"cod"`
	Weight    string `xml:"weight"`
	Eshop     string `xml:"eshop"`
}

type request struct {
	XMLName    xml.Name
	Password   string      `xml:"apiPassword"`
	PacketID   string      `xml:"packetId,omitempty"`
	Attributes *attributes `xml:"packetAttributes,omitempty"`
	Format     string      `xml:"format,omitempty"`
	Offset     string      `xml:"offset,omitempty"`
}

type result struct {
	ID      string `xml:"id"`
	Barcode string `xml:"barcode"`
	Text    string `xml:",chardata"`
	Records []struct {
		Code       string `xml:"statusCode"`
		Date       string `xml:"dateTime"`
		StatusText string `xml:"statusText"`
		CodeText   string `xml:"codeText"`
		BranchID   string `xml:"branchId"`
	} `xml:"record"`
}

func (c *Client) call(ctx context.Context, op string, req request) (*result, error) {
	if c.cfg.APIPassword == "" {
		return nil, parcel.ErrConfiguration
	}
	if op != "createPacket" {
		req.PacketID = strings.TrimPrefix(req.PacketID, "Z")
		if _, err := wire.PositiveID(req.PacketID); err != nil {
			return nil, err
		}
	}
	req.XMLName.Local = op
	req.Password = c.cfg.APIPassword
	body, err := xml.Marshal(req)
	if err != nil {
		return nil, parcel.ErrInvalidRequest
	}
	data, err := c.api.Do(ctx, op, http.MethodPost, strings.TrimRight(c.cfg.BaseURL, "/")+"/api/rest", body, http.Header{"Content-Type": {"application/xml"}})
	if err != nil {
		return nil, err
	}
	var res struct {
		XMLName xml.Name `xml:"response"`
		Status  string   `xml:"status"`
		Fault   string   `xml:"fault"`
		Result  *result  `xml:"result"`
	}
	if bytes.Contains(data, []byte("<!DOCTYPE")) || xml.Unmarshal(data, &res) != nil {
		return nil, c.api.Invalid(op)
	}
	if res.Status == "fault" {
		return nil, c.api.Rejected(op, res.Fault)
	}
	if res.Status != "ok" || (res.Result == nil && op != "cancelPacket") {
		return nil, c.api.Invalid(op)
	}
	return res.Result, nil
}

// CreateParcel registers a packet and returns its numeric ID and Z-prefixed barcode.
func (c *Client) CreateParcel(ctx context.Context, p parcel.ParcelRequest) (parcel.Parcel, error) {
	if err := p.Validate(); err != nil {
		return parcel.Parcel{}, err
	}
	if c.cfg.Sender == "" || utf8.RuneCountInString(c.cfg.Sender) > 64 {
		return parcel.Parcel{}, parcel.ErrConfiguration
	}
	if _, err := wire.PositiveID(p.Point.ID); err != nil {
		return parcel.Parcel{}, err
	}
	r := p.Recipient
	first, last := strings.TrimSpace(r.FirstName), strings.TrimSpace(r.LastName)
	if first == "" && last == "" {
		first, last, _ = strings.Cut(strings.Join(strings.Fields(r.Name), " "), " ")
	}
	if first == "" ||
		last == "" ||
		utf8.RuneCountInString(first) > 32 ||
		utf8.RuneCountInString(last) > 32 ||
		(r.Phone == "" && r.Email == "") ||
		r.CountryCode() != "HU" {
		return parcel.Parcel{}, fmt.Errorf("%w: check recipient name, contact and country", parcel.ErrInvalidRequest)
	}
	if p.ValueHUF <= 0 || p.CODHUF%5 != 0 {
		return parcel.Parcel{}, fmt.Errorf("%w: positive value and COD divisible by 5 HUF required", parcel.ErrInvalidRequest)
	}
	attrs := attributes{
		Number:    p.Reference,
		Name:      first,
		Surname:   last,
		Email:     r.Email,
		Phone:     r.Phone,
		AddressID: p.Point.ID,
		Value:     p.ValueHUF,
		Currency:  "HUF",
		COD:       p.CODHUF,
		Weight:    fmt.Sprintf("%d.%03d", p.WeightGrams/1000, p.WeightGrams%1000),
		Eshop:     c.cfg.Sender}
	res, err := c.call(ctx, "createPacket", request{Attributes: &attrs})
	if err != nil {
		return parcel.Parcel{}, err
	}
	if _, err := wire.PositiveID(res.ID); err != nil || res.Barcode != "Z"+res.ID {
		return parcel.Parcel{}, c.api.Invalid("createPacket")
	}
	return parcel.Parcel{ID: res.ID, TrackingNumber: res.Barcode}, nil
}

// GetLabel downloads the A6 PDF label for a Packeta packet ID.
func (c *Client) GetLabel(ctx context.Context, id string) ([]byte, error) {
	res, err := c.call(ctx, "packetLabelPdf", request{PacketID: id, Format: "A6 on A6", Offset: "0"})
	if err != nil {
		return nil, err
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(res.Text))
	if err != nil {
		return nil, c.api.Invalid("packetLabelPdf")
	}
	return c.api.PDF("packetLabelPdf", data)
}

// DeleteParcel requests cancellation of a packet by ID.
func (c *Client) DeleteParcel(ctx context.Context, id string) error {
	_, err := c.call(ctx, "cancelPacket", request{PacketID: id})
	return err
}

// Track returns Packeta tracking events, newest first.
func (c *Client) Track(ctx context.Context, number string) ([]parcel.Event, error) {
	res, err := c.call(ctx, "packetTracking", request{PacketID: number})
	if err != nil {
		return nil, err
	}
	var events []parcel.Event
	for _, row := range res.Records {
		at, err := wire.LocalTime("Europe/Prague", row.Date, time.RFC3339, "2006-01-02T15:04:05", time.DateTime)
		if err != nil || row.Code == "" {
			return nil, c.api.Invalid("packetTracking")
		}
		events = append(events, parcel.Event{
			Code:        row.Code,
			Status:      MapStatus(row.Code),
			At:          at,
			Description: cmp.Or(row.StatusText, row.CodeText),
			Location:    row.BranchID,
		})
	}
	return wire.NewestFirst(events), nil
}

// MapStatus converts a numeric Packeta event code to a shared parcel status.
func MapStatus(code string) parcel.Status {
	n, _ := strconv.Atoi(strings.TrimSpace(code))
	switch n {
	case 1:
		return parcel.LabelCreated
	case 2, 3, 4, 6, 9, 12, 20, 21, 22:
		return parcel.InTransit
	case 5:
		return parcel.ReadyForPickup
	case 7:
		return parcel.Delivered
	case 10:
		return parcel.Returned
	case 11:
		return parcel.Cancelled
	case 16, 17, 18, 19, 23, 24:
		return parcel.Exception
	}
	return parcel.Unknown
}

type point struct {
	ID, Zip                     wire.Text
	Country, Name, City, Street string
	Status                      struct{ StatusID wire.Text }
}

// PickupPoints lists Hungarian branches and boxes using the configured API key.
func (c *Client) PickupPoints(ctx context.Context) ([]parcel.PickupPoint, error) {
	if c.cfg.APIKey == "" {
		return nil, parcel.ErrConfiguration
	}
	var points []parcel.PickupPoint
	for _, kind := range []string{"branch", "box"} {
		endpoint := strings.TrimRight(c.cfg.FeedURL, "/") + "/v5/" + url.PathEscape(c.cfg.APIKey) + "/" + kind + "/json?country=hu&lang=en"
		data, err := c.api.Feed(ctx, endpoint)
		if err != nil {
			return nil, err
		}
		rows, err := wire.Rows[point](data, "data")
		if err != nil {
			return nil, c.api.Invalid("PickupPoints")
		}
		for _, p := range rows {
			if p.ID == "" || !strings.EqualFold(p.Country, "HU") || (p.Status.StatusID != "" && p.Status.StatusID != "1") {
				continue
			}
			points = append(points, parcel.PickupPoint{
				ID:       string(p.ID),
				Name:     p.Name,
				Street:   p.Street,
				Postcode: strings.ReplaceAll(string(p.Zip), " ", ""),
				City:     p.City,
				Locker:   kind == "box",
			})
		}
	}
	return points, nil
}
