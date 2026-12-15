// Package gls implements Hungary's MyGLS ParcelService JSON API.
package gls

import (
	"cmp"
	"context"
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Appforge-Solution/laravel-go-hu-carriers/internal/wire"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/parcel"
)

// Printer selects the MyGLS label layout and output format.
type Printer string

const (
	// A4_2x2 requests a two-by-two label layout on A4 paper.
	A4_2x2 Printer = "A4_2x2"
	// Connect selects the default GLS Connect label format.
	Connect Printer = "Connect"
	// Thermo requests the MyGLS thermal printer layout.
	Thermo Printer = "Thermo"
	// ShipItThermoPdf requests a ShipIt thermal label in PDF format.
	ShipItThermoPdf Printer = "ShipItThermoPdf"
	// ThermoZPL requests thermal printer commands in ZPL format.
	ThermoZPL Printer = "ThermoZPL"
)

// Config sets MyGLS credentials, client number, printer and endpoint overrides.
type Config struct {
	Username, Password string
	ClientNumber       int
	Printer            Printer
	Sandbox            bool
	BaseURL, FeedURL   string
	HTTPClient         *http.Client
}

// Client handles MyGLS requests for one customer account.
type Client struct {
	cfg Config
	api wire.API
}

var _ parcel.Carrier = (*Client)(nil)

// New creates a MyGLS client, defaulting to the Connect printer format.
func New(cfg Config) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.mygls.hu"
		if cfg.Sandbox {
			cfg.BaseURL = "https://api.test.mygls.hu"
		}
	}
	cfg.Printer = cmp.Or(cfg.Printer, Connect)
	cfg.FeedURL = cmp.Or(cfg.FeedURL, "https://map.gls-hungary.com/data/deliveryPoints/hu.json")
	return &Client{cfg, wire.New("gls", cfg.HTTPClient)}
}

type failure struct{ ErrorCode wire.Text }
type response struct {
	PrintLabelsErrorList      []failure
	GetPrintedLabelsErrorList []failure
	GetParcelStatusErrors     []failure
	DeleteLabelsErrorList     []failure
	ErrorList                 []failure
	PrintLabelsInfoList       []struct{ ParcelId, ParcelNumber wire.Text }
	Labels                    []byte
	SuccessfullyDeletedList   []struct {
		ParcelId        int64
		SubParcelIdList []int64
	}
	ParcelStatusList []struct {
		StatusCode                                           wire.Text
		StatusDate, StatusDescription, StatusInfo, DepotCity string
	}
}

func (c *Client) call(ctx context.Context, op string, payload map[string]any) (response, error) {
	var out response
	if c.cfg.Username == "" || c.cfg.Password == "" || c.cfg.ClientNumber <= 0 {
		return out, parcel.ErrConfiguration
	}
	payload["Username"] = c.cfg.Username
	// A fixed array encodes as JSON numbers. A []byte would encode as base64.
	payload["Password"] = sha512.Sum512([]byte(c.cfg.Password))
	payload["ClientNumberList"] = []int{c.cfg.ClientNumber}
	body, err := json.Marshal(payload)
	if err != nil {
		return out, parcel.ErrInvalidRequest
	}
	data, err := c.api.Do(ctx, op, http.MethodPost, strings.TrimRight(c.cfg.BaseURL, "/")+"/ParcelService.svc/json/"+op, body, http.Header{"Content-Type": {"application/json"}})
	if err != nil {
		return out, err
	}
	if json.Unmarshal(data, &out) != nil {
		return out, c.api.Invalid(op)
	}
	for _, list := range [][]failure{out.PrintLabelsErrorList, out.GetPrintedLabelsErrorList, out.GetParcelStatusErrors, out.DeleteLabelsErrorList, out.ErrorList} {
		if len(list) > 0 {
			return out, c.api.Rejected(op, string(list[0].ErrorCode))
		}
	}
	return out, nil
}

var streetWithType = regexp.MustCompile(`(?i)^(.+?\s+(?:utca|út|útja|tér|tere|körút|krt\.?|köz|sétány|sor|park|dűlő|u\.?))\s+([0-9]+(?:\s*[-–/]\s*[0-9A-Za-z]+)?[A-Za-z]?)\.?(?:\s+(.+))?$`)
var streetSuffix = regexp.MustCompile(`^(.+?)\s+([0-9]+(?:\s*[-–/]\s*[0-9A-Za-z]+)*[A-Za-z]?)\.?$`)
var phoneSeparators = regexp.MustCompile(`[\s()./-]`)

// SplitStreetFull splits a Hungarian street line into street, house number, and optional floor/door info.
func SplitStreetFull(line string) (street, number, info string) {
	line = strings.TrimSpace(line)
	if parts := streetWithType.FindStringSubmatch(line); parts != nil {
		return strings.TrimSpace(parts[1]), strings.ReplaceAll(strings.TrimSuffix(parts[2], "."), " ", ""), strings.TrimSpace(parts[3])
	}
	if parts := streetSuffix.FindStringSubmatch(line); parts != nil {
		return strings.TrimSpace(parts[1]), strings.ReplaceAll(strings.TrimSuffix(parts[2], "."), " ", ""), ""
	}
	return line, "", ""
}

// SplitStreet recognizes a Hungarian house number, including ranges, suffixes, and trailing floor/door details.
func SplitStreet(line string) (street, number string) {
	street, number, _ = SplitStreetFull(line)
	return street, number
}

func address(a parcel.Address) map[string]string {
	street, number, info := a.Street, a.HouseNumber, ""
	if number == "" {
		street, number, info = SplitStreetFull(street)
	}
	out := map[string]string{
		"Name":           a.FullName(),
		"ContactName":    a.FullName(),
		"Street":         street,
		"HouseNumber":    number,
		"City":           a.City,
		"ZipCode":        a.Postcode,
		"CountryIsoCode": a.CountryCode(),
		"ContactEmail":   a.Email,
		"ContactPhone":   phoneSeparators.ReplaceAllString(a.Phone, ""),
	}
	if info != "" {
		out["HouseNumberInfo"] = info
	}
	return out
}

func (c *Client) printOptions() map[string]any {
	return map[string]any{"TypeOfPrinter": c.cfg.Printer, "PrintPosition": 1, "ShowPrintDialog": false}
}

// CreateParcel registers a shipment and returns its parcel ID, tracking number and label.
func (c *Client) CreateParcel(ctx context.Context, p parcel.ParcelRequest) (parcel.Parcel, error) {
	if err := p.Validate(); err != nil {
		return parcel.Parcel{}, err
	}
	recipient := p.Recipient
	services := []map[string]any{}
	if p.Point.ID != "" {
		services = append(services, map[string]any{"Code": "PSD", "PSDParameter": map[string]string{"StringValue": p.Point.ID}})
		if p.Point.Street != "" {
			recipient.Street, recipient.HouseNumber, recipient.City, recipient.Postcode = p.Point.Street, "", p.Point.City, p.Point.Postcode
		}
	}
	if !p.Sender.HasStreet() || p.Sender.FullName() == "" || !recipient.HasStreet() {
		return parcel.Parcel{}, parcel.ErrInvalidRequest
	}
	if p.PickupDate.IsZero() {
		p.PickupDate = time.Now()
	}
	item := map[string]any{
		"ClientNumber": c.cfg.ClientNumber, "ClientReference": p.Reference, "Count": 1, "Content": p.Content,
		"PickupDate": FormatWCFDate(p.PickupDate), "PickupAddress": address(p.Sender), "DeliveryAddress": address(recipient),
		"ParcelPropertyList": []map[string]any{{"Content": p.Content, "PackageType": 2, "Weight": float64(p.WeightGrams) / 1000}},
	}
	if p.CODHUF > 0 {
		// MyGLS derives cash-on-delivery strictly from CODAmount/CODReference/CODCurrency (no "COD" service code).
		item["CODAmount"], item["CODReference"], item["CODCurrency"] = p.CODHUF, p.Reference, "HUF"
	}
	item["ServiceList"] = services
	payload := c.printOptions()
	payload["WebshopEngine"] = "laravel-go-hu-carriers"
	payload["ParcelList"] = []any{item}
	out, err := c.call(ctx, "PrintLabels", payload)
	if err != nil {
		return parcel.Parcel{}, err
	}
	if len(out.PrintLabelsInfoList) != 1 {
		return parcel.Parcel{}, c.api.Invalid("PrintLabels")
	}
	info := out.PrintLabelsInfoList[0]
	result := parcel.Parcel{ID: string(info.ParcelId), TrackingNumber: string(info.ParcelNumber), Label: out.Labels}
	if _, err := wire.PositiveID(result.ID); err != nil {
		return parcel.Parcel{}, c.api.Invalid("PrintLabels")
	}
	if _, err := wire.PositiveID(result.TrackingNumber); err != nil {
		return parcel.Parcel{}, c.api.Invalid("PrintLabels")
	}
	return result, nil
}

// GetLabel retrieves a previously printed label by numeric parcel ID.
func (c *Client) GetLabel(ctx context.Context, id string) ([]byte, error) {
	n, err := wire.PositiveID(id)
	if err != nil {
		return nil, err
	}
	payload := c.printOptions()
	payload["ParcelIdList"] = []int64{n}
	out, err := c.call(ctx, "GetPrintedLabels", payload)
	if err != nil {
		return nil, err
	}
	if len(out.Labels) == 0 {
		return nil, c.api.Invalid("GetPrintedLabels")
	}
	return out.Labels, nil
}

// DeleteParcel requests label cancellation by parcel ID and checks the deletion result.
func (c *Client) DeleteParcel(ctx context.Context, id string) error {
	n, err := wire.PositiveID(id)
	if err != nil {
		return err
	}
	out, err := c.call(ctx, "DeleteLabels", map[string]any{"ParcelIdList": []int64{n}})
	if err != nil {
		return err
	}
	for _, row := range out.SuccessfullyDeletedList {
		if row.ParcelId == n || slices.Contains(row.SubParcelIdList, n) {
			return nil
		}
	}
	return c.api.Invalid("DeleteLabels")
}

var wcfDate = regexp.MustCompile(`^/Date\((-?\d+)(?:[+-]\d{4})?\)/$`)

// ParseWCFDate reads epoch milliseconds. The optional WCF offset is display metadata.
func ParseWCFDate(value string) (time.Time, error) {
	parts := wcfDate.FindStringSubmatch(strings.ReplaceAll(value, `\/`, "/"))
	if parts == nil {
		return time.Time{}, parcel.ErrInvalidResponse
	}
	ms, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return time.Time{}, parcel.ErrInvalidResponse
	}
	return time.UnixMilli(ms).UTC(), nil
}

// FormatWCFDate encodes t as Unix milliseconds in the MyGLS /Date(...)/ format.
func FormatWCFDate(t time.Time) string { return fmt.Sprintf("/Date(%d)/", t.UnixMilli()) }

// Track returns scans for a numeric parcel number, newest first.
func (c *Client) Track(ctx context.Context, number string) ([]parcel.Event, error) {
	n, err := wire.PositiveID(number)
	if err != nil {
		return nil, err
	}
	out, err := c.call(ctx, "GetParcelStatuses", map[string]any{"ParcelNumber": n, "ReturnPOD": false, "LanguageIsoCode": "HU"})
	if err != nil {
		return nil, err
	}
	if len(out.ParcelStatusList) == 0 {
		return nil, nil
	}
	var events []parcel.Event
	for _, row := range out.ParcelStatusList {
		at, err := ParseWCFDate(row.StatusDate)
		if err != nil || row.StatusCode == "" {
			return nil, c.api.Invalid("GetParcelStatuses")
		}
		code := string(row.StatusCode)
		events = append(events, parcel.Event{
			Code:        code,
			Status:      MapStatus(code),
			At:          at,
			Location:    row.DepotCity,
			Description: strings.TrimSpace(row.StatusDescription + " " + row.StatusInfo),
		})
	}
	return wire.NewestFirst(events), nil
}

// MapStatus converts a MyGLS status code to a shared parcel status.
func MapStatus(code string) parcel.Status {
	n, _ := strconv.Atoi(strings.TrimSpace(code))
	switch n {
	case 51:
		return parcel.LabelCreated
	case 1, 2, 3, 9, 22, 26, 27, 41, 47, 53, 57:
		return parcel.InTransit
	case 4, 32:
		return parcel.OutForDelivery
	case 54, 55, 56, 97:
		return parcel.ReadyForPickup
	case 5, 58, 92:
		return parcel.Delivered
	case 23, 40:
		return parcel.Returned
	case 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 31, 33, 34, 35, 36, 38, 39, 43, 68, 75, 401, 402, 403, 404, 420:
		return parcel.Exception
	}
	return parcel.Unknown
}

// PickupPoints lists Hungarian GLS ParcelShops and lockers from the delivery point feed.
func (c *Client) PickupPoints(ctx context.Context) ([]parcel.PickupPoint, error) {
	data, err := c.api.Feed(ctx, c.cfg.FeedURL)
	if err != nil {
		return nil, err
	}
	var feed struct {
		Items []struct {
			ID         wire.Text
			Name, Type string
			IsActive   *bool
			Contact    struct {
				CountryCode, City, Address string
				PostalCode                 wire.Text
			}
		}
	}
	if json.Unmarshal(data, &feed) != nil || feed.Items == nil {
		return nil, c.api.Invalid("PickupPoints")
	}
	var points []parcel.PickupPoint
	for _, p := range feed.Items {
		if p.ID == "" || (p.IsActive != nil && !*p.IsActive) || (p.Contact.CountryCode != "" && !strings.EqualFold(p.Contact.CountryCode, "HU")) {
			continue
		}
		points = append(points, parcel.PickupPoint{
			ID:       string(p.ID),
			Name:     p.Name,
			Locker:   p.Type == "parcel-locker",
			Postcode: string(p.Contact.PostalCode),
			City:     p.Contact.City,
			Street:   p.Contact.Address,
		})
	}
	return points, nil
}
