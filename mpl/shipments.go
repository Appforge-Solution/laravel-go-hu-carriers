package mpl

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Appforge-Solution/laravel-go-hu-carriers/parcel"
)

const shipments = "/v2/mplapi/shipments"

type response struct {
	TrackingNumber   string
	Label, Manifest  []byte
	TrackingNrPrices []Price
	Errors           json.RawMessage
}

func (c *Client) shipment(ctx context.Context, op, method, path string, payload any) (response, error) {
	var res response
	data, err := c.call(ctx, op, method, shipments+path, payload)
	if err != nil {
		return res, err
	}
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '[' {
		var rows []response
		if json.Unmarshal(data, &rows) != nil || len(rows) != 1 {
			return res, c.api.Invalid(op)
		}
		res = rows[0]
	} else if json.Unmarshal(data, &res) != nil {
		return res, c.api.Invalid(op)
	}
	switch string(res.Errors) {
	case "", "null", "[]", "{}":
	default:
		return res, c.api.Rejected(op, "")
	}
	return res, nil
}

func contact(a parcel.Address) map[string]string {
	return map[string]string{"name": a.FullName(), "email": a.Email, "phone": a.Phone}
}

func address(a parcel.Address) map[string]string {
	return map[string]string{
		"postCode":    a.Postcode,
		"city":        a.City,
		"address":     a.Line(),
		"countryCode": a.CountryCode(),
	}
}

// CreateParcel registers a shipment and uses the tracking number as its parcel ID.
func (c *Client) CreateParcel(ctx context.Context, p parcel.ParcelRequest) (parcel.Parcel, error) {
	if err := p.Validate(); err != nil {
		return parcel.Parcel{}, err
	}
	if !p.Sender.HasStreet() || p.Sender.FullName() == "" || p.Recipient.CountryCode() != "HU" {
		return parcel.Parcel{}, parcel.ErrInvalidRequest
	}
	dest := address(p.Recipient)
	mode, retention := "HA", "10"
	if point := p.Point; point.ID != "" {
		if point.Name == "" || point.City == "" || point.Postcode == "" || point.Street == "" || p.WeightGrams > 20000 {
			return parcel.Parcel{}, parcel.ErrInvalidRequest
		}
		mode, retention = "PP", "5"
		if point.Locker {
			mode = "CS"
		}
		dest = map[string]string{
			"postCode":         point.Postcode,
			"city":             point.City,
			"address":          point.Street,
			"countryCode":      "HU",
			"parcelPickupSite": point.Name,
		}
	} else if !p.Recipient.HasStreet() {
		return parcel.Parcel{}, parcel.ErrInvalidRequest
	}
	sender := map[string]any{
		"agreement": c.cfg.Agreement,
		"contact":   contact(p.Sender),
		"address":   address(p.Sender),
	}
	services := map[string]any{"basic": "A_175_UZL", "deliveryMode": mode, "extra": []string{"K_ORZ"}}
	item := map[string]any{
		"customData1": p.Reference,
		"weight":      map[string]string{"value": strconv.Itoa(p.WeightGrams), "unit": "g"},
		"services":    services,
	}
	payload := map[string]any{
		"sender":           sender,
		"orderId":          p.Reference,
		"developer":        "AppForge",
		"webshopId":        cmp.Or(c.cfg.WebshopID, p.Reference),
		"labelType":        c.cfg.LabelType,
		"item":             []any{item},
		"recipient":        map[string]any{"contact": contact(p.Recipient), "address": dest},
		"packageRetention": retention,
	}
	if p.CODHUF > 0 {
		if c.cfg.AccountNumber == "" {
			return parcel.Parcel{}, parcel.ErrConfiguration
		}
		sender["accountNo"] = c.cfg.AccountNumber
		payload["paymentMode"] = "UV_AT"
		services["extra"] = []string{"K_ORZ", "K_UVT"}
		services["cod"] = strconv.Itoa(p.CODHUF)
		services["value"] = strconv.Itoa(cmp.Or(p.ValueHUF, p.CODHUF))
	}
	res, err := c.shipment(ctx, "CreateParcel", http.MethodPost, "", []any{payload})
	if err != nil {
		return parcel.Parcel{}, err
	}
	if res.TrackingNumber == "" {
		return parcel.Parcel{}, c.api.Invalid("CreateParcel")
	}
	return parcel.Parcel{ID: res.TrackingNumber, TrackingNumber: res.TrackingNumber, Label: res.Label}, nil
}

// GetLabel downloads the PDF label for a tracking number in the configured format.
func (c *Client) GetLabel(ctx context.Context, id string) ([]byte, error) {
	if strings.TrimSpace(id) == "" {
		return nil, parcel.ErrInvalidRequest
	}
	params := url.Values{"trackingNumber": {id}, "labelType": {c.cfg.LabelType}}
	res, err := c.shipment(ctx, "GetLabel", http.MethodGet, "/label?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if res.TrackingNumber != "" && !strings.EqualFold(strings.TrimSpace(res.TrackingNumber), strings.TrimSpace(id)) {
		return nil, c.api.Invalid("GetLabel")
	}
	return c.api.PDF("GetLabel", res.Label)
}

// DeleteParcel requests cancellation of a shipment by tracking number.
func (c *Client) DeleteParcel(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" || id == "." || id == ".." {
		return parcel.ErrInvalidRequest
	}
	_, err := c.call(ctx, "DeleteParcel", http.MethodDelete, shipments+"/"+url.PathEscape(id), nil)
	return err
}

// Price pairs a tracking number with the price reported at shipment closure.
type Price struct {
	TrackingNumber string
	Price          json.Number
}

// Manifest contains the handover PDF and prices returned by [Client.CloseShipments].
type Manifest struct {
	PDF    []byte
	Prices []Price
}

// CloseShipments closes the account's open shipments and returns the handover manifest.
func (c *Client) CloseShipments(ctx context.Context) (Manifest, error) {
	res, err := c.shipment(ctx, "CloseShipments", http.MethodPost, "/close", map[string]bool{"checkList": true, "checkListWithPrice": true})
	if err != nil {
		return Manifest{}, err
	}
	if _, err := c.api.PDF("CloseShipments", res.Manifest); err != nil {
		return Manifest{}, err
	}
	return Manifest{PDF: res.Manifest, Prices: res.TrackingNrPrices}, nil
}
