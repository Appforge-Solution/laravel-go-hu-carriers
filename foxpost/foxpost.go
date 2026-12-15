// Package foxpost supports Hungarian parcel lockers and home delivery.
package foxpost

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Appforge-Solution/laravel-go-hu-carriers/internal/wire"
	"github.com/Appforge-Solution/laravel-go-hu-carriers/parcel"
)

// Config sets Foxpost credentials, sandbox mode and endpoint overrides.
type Config struct {
	Username, Password, APIKey string
	Sandbox                    bool
	BaseURL, FeedURL           string
	HTTPClient                 *http.Client
}

// Client handles locker and home delivery requests for one Foxpost account.
type Client struct {
	cfg Config
	api wire.API
}

var _ parcel.Carrier = (*Client)(nil)

// New creates a Foxpost client using the configured service and locker feed.
func New(cfg Config) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://webapi.foxpost.hu"
		if cfg.Sandbox {
			cfg.BaseURL = "https://webapi-test.foxpost.hu"
		}
	}
	cfg.FeedURL = cmp.Or(cfg.FeedURL, "https://cdn.foxpost.hu/foxplus.json")
	return &Client{cfg, wire.New("foxpost", cfg.HTTPClient)}
}

var mobile = regexp.MustCompile(`^(?:\+36|0036|36|06)?((?:20|30|31|50|51|70)[0-9]{7})$`)
var separators = regexp.MustCompile(`[\s()./-]`)

// NormalizePhone returns the international form of a supported Hungarian mobile number.
func NormalizePhone(phone string) (string, error) {
	parts := mobile.FindStringSubmatch(separators.ReplaceAllString(phone, ""))
	if parts == nil {
		return "", parcel.ErrInvalidRequest
	}
	return "+36" + parts[1], nil
}

func (c *Client) call(ctx context.Context, op, method, path string, payload any) ([]byte, error) {
	if c.cfg.Username == "" || c.cfg.Password == "" || c.cfg.APIKey == "" {
		return nil, parcel.ErrConfiguration
	}
	headers := http.Header{
		"Authorization": {"Basic " + base64.StdEncoding.EncodeToString([]byte(c.cfg.Username+":"+c.cfg.Password))},
		"Api-Key":       {c.cfg.APIKey},
		"Accept":        {"application/json"},
	}
	if op == "GetLabel" {
		headers.Set("Accept", "application/pdf")
	}
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return nil, parcel.ErrInvalidRequest
		}
		headers.Set("Content-Type", "application/json")
	}
	return c.api.Do(ctx, op, method, strings.TrimRight(c.cfg.BaseURL, "/")+"/api"+path, body, headers)
}

type created struct {
	ClFoxID string
	Errors  []struct{ Code wire.Text }
}

// CreateParcel registers a shipment and uses its clFoxId for both ID and tracking.
func (c *Client) CreateParcel(ctx context.Context, p parcel.ParcelRequest) (parcel.Parcel, error) {
	if err := p.Validate(); err != nil {
		return parcel.Parcel{}, err
	}
	r := p.Recipient
	phone, err := NormalizePhone(r.Phone)
	if err != nil || r.Email == "" || r.CountryCode() != "HU" || p.WeightGrams > 25000 {
		return parcel.Parcel{}, parcel.ErrInvalidRequest
	}
	size := strings.ToUpper(p.Size)
	if size == "" {
		size = "S"
		if p.WeightGrams > 15000 {
			size = "M"
		}
	}
	switch size {
	case "XS", "S", "M", "L", "XL":
	default:
		return parcel.Parcel{}, parcel.ErrInvalidRequest
	}
	if (size == "XS" && p.WeightGrams > 5000) || (size == "S" && p.WeightGrams > 15000) {
		return parcel.Parcel{}, parcel.ErrInvalidRequest
	}
	item := map[string]any{
		"refCode":        p.Reference,
		"recipientName":  r.FullName(),
		"recipientPhone": phone,
		"recipientEmail": r.Email,
		"cod":            p.CODHUF,
		"size":           size,
		"comment":        p.Content,
	}
	if p.Point.ID != "" {
		item["destination"] = p.Point.ID
	} else {
		if !r.HasStreet() {
			return parcel.Parcel{}, parcel.ErrInvalidRequest
		}
		item["recipientAddress"] = r.Line()
		item["recipientCity"] = r.City
		item["recipientZip"] = r.Postcode
		item["recipientCountry"] = r.CountryCode()
	}
	path := "/parcel"
	if c.cfg.Sandbox {
		path = "/parcel?isWeb=false"
	}
	data, err := c.call(ctx, "CreateParcel", http.MethodPost, path, []any{item})
	if err != nil {
		return parcel.Parcel{}, err
	}
	var result struct {
		Valid   *bool
		Parcels []created
	}
	if strings.HasPrefix(strings.TrimSpace(string(data)), "[") {
		err = json.Unmarshal(data, &result.Parcels)
	} else {
		err = json.Unmarshal(data, &result)
	}
	rows := result.Parcels
	if err != nil || len(rows) != 1 {
		return parcel.Parcel{}, c.api.Invalid("CreateParcel")
	}
	if len(rows[0].Errors) > 0 {
		return parcel.Parcel{}, c.api.Rejected("CreateParcel", string(rows[0].Errors[0].Code))
	}
	if result.Valid != nil && !*result.Valid {
		return parcel.Parcel{}, c.api.Rejected("CreateParcel", "")
	}
	id := rows[0].ClFoxID
	if id == "" {
		return parcel.Parcel{}, c.api.Invalid("CreateParcel")
	}
	return parcel.Parcel{ID: id, TrackingNumber: id}, nil
}

// GetLabel fetches the A6 PDF label for a Foxpost parcel ID.
func (c *Client) GetLabel(ctx context.Context, id string) ([]byte, error) {
	if strings.TrimSpace(id) == "" {
		return nil, parcel.ErrInvalidRequest
	}
	data, err := c.call(ctx, "GetLabel", http.MethodPost, "/label/A6", []string{id})
	if err != nil {
		return nil, err
	}
	return c.api.PDF("GetLabel", data)
}

// DeleteParcel requests cancellation by Foxpost parcel ID.
func (c *Client) DeleteParcel(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" || id == "." || id == ".." {
		return parcel.ErrInvalidRequest
	}
	_, err := c.call(ctx, "DeleteParcel", http.MethodDelete, "/parcel/"+url.PathEscape(id), nil)
	return err
}

type trace struct {
	Status, StatusDate, CreatedAt, Date                        string
	ShortName, LongName, Description, Location, ApmName, Place string
}

// Track returns scans for a Foxpost tracking ID, newest first.
func (c *Client) Track(ctx context.Context, id string) ([]parcel.Event, error) {
	if strings.TrimSpace(id) == "" || id == "." || id == ".." {
		return nil, parcel.ErrInvalidRequest
	}
	data, err := c.call(ctx, "Track", http.MethodGet, "/tracking/tracks/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	rows, err := wire.Rows[trace](data, "traces")
	if err != nil {
		return nil, c.api.Invalid("Track")
	}
	var events []parcel.Event
	for _, row := range rows {
		at, err := wire.LocalTime("Europe/Budapest", cmp.Or(row.StatusDate, row.CreatedAt, row.Date), time.RFC3339, "2006-01-02T15:04:05", time.DateTime)
		if err != nil || row.Status == "" {
			return nil, c.api.Invalid("Track")
		}
		events = append(events, parcel.Event{
			Code:        row.Status,
			Status:      MapStatus(row.Status),
			At:          at,
			Description: cmp.Or(row.Description, row.LongName, row.ShortName),
			Location:    cmp.Or(row.ApmName, row.Place, row.Location),
		})
	}
	return wire.NewestFirst(events), nil
}

// MapStatus converts a Foxpost tracking code to a shared parcel status.
func MapStatus(code string) parcel.Status {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "CREATE":
		return parcel.LabelCreated
	case "SORTIN", "SORTOUT", "HDDEPO", "HDSENT", "HDINTRANSIT", "HDHUBIN", "HDHUBOUT", "OPEROUT", "COLLECTED", "REDIRECT", "OVERTIMEOUT", "RETURN", "HDRETURN", "INWAREHOUSE", "RESENT":
		return parcel.InTransit
	case "HDCOURIER":
		return parcel.OutForDelivery
	case "OPERIN", "SLOTCHANGE":
		return parcel.ReadyForPickup
	case "RECEIVE", "HDRECEIVE":
		return parcel.Delivered
	case "BACKTOSENDER", "RETURNED":
		return parcel.Returned
	case "HDUNDELIVERABLE", "MISSORT", "EMPTYSLOT", "OVERTIMED", "BACKLOGINFAIL", "BACKLOGINFULL":
		return parcel.Exception
	}
	return parcel.Unknown
}

// PickupPoints lists Hungarian lockers, excluding closed and C2C-only locations.
func (c *Client) PickupPoints(ctx context.Context) ([]parcel.PickupPoint, error) {
	data, err := c.api.Feed(ctx, c.cfg.FeedURL)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		OperatorID                                                wire.Text `json:"operator_id"`
		Zip                                                       wire.Text
		Name, Street, Address, City, Country, CloseDate, Allowed2 string
	}
	if json.Unmarshal(data, &rows) != nil || rows == nil {
		return nil, c.api.Invalid("PickupPoints")
	}
	var points []parcel.PickupPoint
	for _, p := range rows {
		if p.OperatorID == "" || p.CloseDate != "" || p.Allowed2 == "C2C" || (p.Country != "" && !strings.EqualFold(p.Country, "HU")) {
			continue
		}
		points = append(points, parcel.PickupPoint{
			ID:       string(p.OperatorID),
			Name:     p.Name,
			Street:   cmp.Or(p.Street, p.Address),
			City:     strings.TrimSpace(p.City),
			Postcode: string(p.Zip),
			Locker:   true,
		})
	}
	return points, nil
}
